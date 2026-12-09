package model

import (
	"strings"
	"testing"
)

// TestNewIPNormalizes pins address normalization: both IPv4 and IPv6 spell
// through net.IP so the same address always yields the same dedup key — the
// reference relied on PostgreSQL's inet for this, the model must do it
// itself.
func TestNewIPNormalizes(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"192.168.1.5", "192.168.1.5"},
		{" 192.168.1.5 ", "192.168.1.5"},
		{"2001:0DB8:0000:0000:0000:0000:0000:0001", "2001:db8::1"},
		{"2001:db8:0:0:0:0:0:1", "2001:db8::1"},
		{"::ffff:192.168.0.1", "192.168.0.1"},
	}
	for _, tc := range tests {
		ip, err := NewIP(tc.raw)
		if err != nil {
			t.Fatalf("NewIP(%q): %v", tc.raw, err)
		}
		if ip.Key() != tc.want {
			t.Errorf("NewIP(%q).Key() = %q, want %q", tc.raw, ip.Key(), tc.want)
		}
		if ip.Addr() != tc.want {
			t.Errorf("NewIP(%q).Addr() = %q, want %q", tc.raw, ip.Addr(), tc.want)
		}
		if ip.Parent() != nil {
			t.Errorf("NewIP(%q).Parent() = %v, want nil", tc.raw, ip.Parent())
		}
		if ip.Type() != TypeIP {
			t.Errorf("NewIP(%q).Type() = %v", tc.raw, ip.Type())
		}
	}
}

// TestNewIPSameAddressSameKey pins dedup: spellings of one address share a
// key, different addresses do not.
func TestNewIPSameAddressSameKey(t *testing.T) {
	a, err := NewIP("2001:0db8:0000::1")
	if err != nil {
		t.Fatalf("NewIP: %v", err)
	}
	b, err := NewIP("2001:db8::1")
	if err != nil {
		t.Fatalf("NewIP: %v", err)
	}
	if a.Key() != b.Key() {
		t.Errorf("same address produced different keys: %q vs %q", a.Key(), b.Key())
	}
	c, err := NewIP("2001:db8::2")
	if err != nil {
		t.Fatalf("NewIP: %v", err)
	}
	if c.Key() == a.Key() {
		t.Errorf("different address shares key %q", a.Key())
	}
}

// TestNewIPRejectsBadInput pins that failures name the field: a hostname,
// a leading-zero octet and an empty value are all errors, with the remedy
// hint from the reference guard (hostnames belong in subdomains).
func TestNewIPRejectsBadInput(t *testing.T) {
	tests := []string{"", "   ", "notanip", "192.168.01.5", "d63cd476.cdn.ucloud.com.cn"}
	for _, raw := range tests {
		ip, err := NewIP(raw)
		if err == nil {
			t.Fatalf("NewIP(%q): want error, got entity %q", raw, ip.Key())
		}
		if !strings.Contains(err.Error(), "ip ") {
			t.Errorf("NewIP(%q): error %q does not name the field", raw, err)
		}
	}
	if _, err := NewIP("d63cd476.cdn.ucloud.com.cn"); !strings.Contains(err.Error(), "子域名") {
		t.Errorf("hostname error lacks the remedy hint: %v", err)
	}
}
