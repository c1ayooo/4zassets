package model

import (
	"strings"
	"testing"
)

// TestNewRootDomainNormalizes pins the domain normalization contract: spaces
// trimmed, case folded, one trailing dot stripped, IDN labels converted to
// punycode so a unicode name and its xn-- spelling share one key. The key
// equals the normalized domain and a root domain has no parent.
func TestNewRootDomainNormalizes(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"roottest.io", "roottest.io"},
		{"  Roottest.IO. ", "roottest.io"},
		{"例子.COM", "xn--fsqu00a.com"},
		{"münchen.de", "xn--mnchen-3ya.de"},
	}
	for _, tc := range tests {
		r, err := NewRootDomain(tc.raw)
		if err != nil {
			t.Fatalf("NewRootDomain(%q): %v", tc.raw, err)
		}
		if r.Key() != tc.want {
			t.Errorf("NewRootDomain(%q).Key() = %q, want %q", tc.raw, r.Key(), tc.want)
		}
		if r.Parent() != nil {
			t.Errorf("NewRootDomain(%q).Parent() = %v, want nil", tc.raw, r.Parent())
		}
		if r.Type() != TypeRootDomain {
			t.Errorf("NewRootDomain(%q).Type() = %v", tc.raw, r.Type())
		}
	}
	// the unicode and the ACE spelling of one IDN must dedup to one asset
	unicode, err := NewRootDomain("例子.com")
	if err != nil {
		t.Fatalf("NewRootDomain(unicode): %v", err)
	}
	ace, err := NewRootDomain("XN--FSQU00A.com")
	if err != nil {
		t.Fatalf("NewRootDomain(ace): %v", err)
	}
	if unicode.Key() != ace.Key() {
		t.Errorf("IDN spellings split: %q vs %q", unicode.Key(), ace.Key())
	}
}

// TestDomainKeyRejectsBadLabels pins the label checks: empty labels, labels
// over 63 characters and characters outside letters/digits/hyphen/underscore
// are errors naming the field — never silently kept or reshaped.
func TestDomainKeyRejectsBadLabels(t *testing.T) {
	long := strings.Repeat("a", 64)
	tests := []string{"a..b", ".example.com", long + ".com", "a b.com", "*.example.com", "example.com:8080", "中文..com"}
	for _, raw := range tests {
		d, err := NewRootDomain(raw)
		if err == nil {
			t.Fatalf("NewRootDomain(%q): want error, got entity %q", raw, d.Key())
		}
		if !strings.Contains(err.Error(), "domain") {
			t.Errorf("NewRootDomain(%q): error %q does not name the field", raw, err)
		}
	}
}

// TestNewRootDomainRejectsEmptyAndIP pins that failures name the field: an
// empty domain and an IP literal are both rejected so an address can never
// masquerade as a root domain.
func TestNewRootDomainRejectsEmptyAndIP(t *testing.T) {
	for _, raw := range []string{"", "   ", ".", "192.168.1.5", "::1"} {
		r, err := NewRootDomain(raw)
		if err == nil {
			t.Fatalf("NewRootDomain(%q): want error, got entity %q", raw, r.Key())
		}
		if !strings.Contains(err.Error(), "domain") {
			t.Errorf("NewRootDomain(%q): error %q does not name the field", raw, err)
		}
	}
}

// TestNewSubdomainComputesParentFromPublicSuffix pins the parent rule: the
// registrable domain comes from the public suffix list, punycode-encoded for
// IDN; the dedup key is domain plus record type.
func TestNewSubdomainComputesParentFromPublicSuffix(t *testing.T) {
	s, err := NewSubdomain("Sub.Example.COM.", "A", []string{"1.2.3.4"})
	if err != nil {
		t.Fatalf("NewSubdomain: %v", err)
	}
	if s.Key() != "sub.example.com|A" {
		t.Errorf("Key() = %q, want %q", s.Key(), "sub.example.com|A")
	}
	if s.Domain() != "sub.example.com" {
		t.Errorf("Domain() = %q", s.Domain())
	}
	if s.RecordType() != "A" {
		t.Errorf("RecordType() = %q", s.RecordType())
	}
	if len(s.RecordValues()) != 1 || s.RecordValues()[0] != "1.2.3.4" {
		t.Errorf("RecordValues() = %v", s.RecordValues())
	}
	root, ok := s.Parent().(*RootDomain)
	if !ok {
		t.Fatalf("Parent() = %T, want *RootDomain", s.Parent())
	}
	if root.Domain() != "example.com" {
		t.Errorf("parent root = %q, want example.com", root.Domain())
	}
	if s.Type() != TypeSubdomain {
		t.Errorf("Type() = %v", s.Type())
	}

	idn, err := NewSubdomain("sub.例子.com", "", nil)
	if err != nil {
		t.Fatalf("NewSubdomain(idn): %v", err)
	}
	if idn.Domain() != "sub.xn--fsqu00a.com" {
		t.Errorf("IDN subdomain = %q, want ACE form", idn.Domain())
	}
	idnRoot, ok := idn.Parent().(*RootDomain)
	if !ok || idnRoot.Domain() != "xn--fsqu00a.com" {
		t.Errorf("IDN parent = %v, want xn--fsqu00a.com", idn.Parent())
	}
}

// TestNewSubdomainDedupKey pins that case and trailing dot spelling
// differences do not split a subdomain, while the record type as given does
// participate in the key ("A" and "a" are different assets, matching the
// reference storage).
func TestNewSubdomainDedupKey(t *testing.T) {
	a, err := NewSubdomain("SUB.Example.COM", "A", nil)
	if err != nil {
		t.Fatalf("NewSubdomain: %v", err)
	}
	b, err := NewSubdomain("sub.example.com.", "A", nil)
	if err != nil {
		t.Fatalf("NewSubdomain: %v", err)
	}
	if a.Key() != b.Key() {
		t.Errorf("keys differ: %q vs %q", a.Key(), b.Key())
	}
	c, err := NewSubdomain("sub.example.com", "a", nil)
	if err != nil {
		t.Fatalf("NewSubdomain: %v", err)
	}
	if c.Key() == a.Key() {
		t.Errorf("record type must participate in the key: %q", a.Key())
	}
	if c.Key() != "sub.example.com|a" {
		t.Errorf("Key() = %q", c.Key())
	}
	empty, err := NewSubdomain("sub.example.com", "", nil)
	if err != nil {
		t.Fatalf("NewSubdomain: %v", err)
	}
	if empty.Key() != "sub.example.com|" {
		t.Errorf("empty record type key = %q, want %q", empty.Key(), "sub.example.com|")
	}
}

// TestNewSubdomainRejectsNonSubdomainNames pins the classification rule: a
// name that is itself a public suffix and a name that already is its own
// registrable domain are both refused — the caller picks the right
// constructor, the model does not guess.
func TestNewSubdomainRejectsNonSubdomainNames(t *testing.T) {
	tests := []struct {
		raw     string
		wantMsg string
	}{
		{"", "domain"},
		{"   ", "domain"},
		{"1.2.3.4", "IP"},
		{"com", "公共后缀"},
		{"co.uk", "公共后缀"},
		{"localhost", "公共后缀"},
		{"example.com", "根域名"},
		{"myserver.local", "根域名"},
	}
	for _, tc := range tests {
		s, err := NewSubdomain(tc.raw, "", nil)
		if err == nil {
			t.Fatalf("NewSubdomain(%q): want error, got entity %q", tc.raw, s.Key())
		}
		if !strings.Contains(err.Error(), tc.wantMsg) {
			t.Errorf("NewSubdomain(%q): error %q does not mention %q", tc.raw, err, tc.wantMsg)
		}
		if !strings.Contains(err.Error(), "domain") {
			t.Errorf("NewSubdomain(%q): error %q does not name the field", tc.raw, err)
		}
	}
}
