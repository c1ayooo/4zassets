package model

import (
	"strings"
	"testing"
)

// TestNewHTTPServiceKeyPinsSchemeHostPort pins the HTTP service dedup key
// "scheme|host|effective port": the scheme default is filled in, so an
// explicit ":80" and an omitted port are the same service; path and query
// string never participate in the identity.
func TestNewHTTPServiceKeyPinsSchemeHostPort(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"https://example.com/", "https|example.com|443"},
		{"https://example.com:443/", "https|example.com|443"},
		{"HTTPS://Example.COM", "https|example.com|443"},
		{"http://a.com:80/", "http|a.com|80"},
		{"http://a.com", "http|a.com|80"},
		{"http://198.51.100.9:8080/", "http|198.51.100.9|8080"},
		{"https://example.com/users/123?id=1", "https|example.com|443"},
		{"ftp://files.example.com/", "ftp|files.example.com|0"},
		{"ftp://files.example.com:21/", "ftp|files.example.com|21"},
	}
	for _, tc := range tests {
		s, err := NewHTTPService(tc.raw)
		if err != nil {
			t.Fatalf("NewHTTPService(%q): %v", tc.raw, err)
		}
		if s.Key() != tc.want {
			t.Errorf("NewHTTPService(%q).Key() = %q, want %q", tc.raw, s.Key(), tc.want)
		}
		if s.Kind() != ServiceHTTP || s.Type() != TypeService {
			t.Errorf("NewHTTPService(%q) kind/type = %v/%v", tc.raw, s.Kind(), s.Type())
		}
	}
	// default-port spellings merge; different ports do not
	withDefault := mustHTTPService(t, "http://a.com:80/")
	without := mustHTTPService(t, "http://a.com")
	if withDefault.Key() != without.Key() {
		t.Errorf("explicit default port split the service: %q vs %q", withDefault.Key(), without.Key())
	}
	other := mustHTTPService(t, "http://a.com:8080")
	if other.Key() == without.Key() {
		t.Errorf("different ports share key %q", without.Key())
	}
}

// TestNewHTTPServiceURLIsBase pins URL(): the normalized base without path
// or query, and the explicit default port normalized away so both spellings
// render identically.
func TestNewHTTPServiceURLIsBase(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"https://example.com/", "https://example.com"},
		{"https://example.com:443/", "https://example.com"},
		{"https://example.com/users?id=1", "https://example.com"},
		{"http://a.com:8080/x", "http://a.com:8080"},
		{"ftp://files.example.com/", "ftp://files.example.com"},
		{"ftp://files.example.com:21/", "ftp://files.example.com:21"},
	}
	for _, tc := range tests {
		s := mustHTTPService(t, tc.raw)
		if s.URL() != tc.want {
			t.Errorf("NewHTTPService(%q).URL() = %q, want %q", tc.raw, s.URL(), tc.want)
		}
	}
}

// TestNewHTTPServiceExtractsFields pins the scheme-derived fields: service
// name is HTTPS/HTTP or the uppercased scheme, and the port falls back to
// the scheme default when the URL omits it (0 when there is none).
func TestNewHTTPServiceExtractsFields(t *testing.T) {
	tests := []struct {
		raw    string
		scheme string
		host   string
		port   int
		name   string
	}{
		{"https://api.example.com/", "https", "api.example.com", 443, "HTTPS"},
		{"http://api.example.com:8080/x", "http", "api.example.com", 8080, "HTTP"},
		{"ftp://files.example.com/", "ftp", "files.example.com", 0, "FTP"},
	}
	for _, tc := range tests {
		s := mustHTTPService(t, tc.raw)
		if s.Scheme() != tc.scheme || s.Host() != tc.host || s.Port() != tc.port || s.ServiceName() != tc.name {
			t.Errorf("NewHTTPService(%q) = scheme %q host %q port %d name %q, want %+v",
				tc.raw, s.Scheme(), s.Host(), s.Port(), s.ServiceName(), tc)
		}
	}
}

// TestNewHTTPServiceParentPinsHierarchy pins the parent rule: a subdomain
// host hangs under its Subdomain entity, the apex hangs under the root
// domain, and an IP literal host hangs under the IP entity.
func TestNewHTTPServiceParentPinsHierarchy(t *testing.T) {
	sub := mustHTTPService(t, "https://api.example.com/")
	if s, ok := sub.Parent().(*Subdomain); ok {
		if s.Domain() != "api.example.com" {
			t.Errorf("subdomain parent = %q", s.Domain())
		}
	} else {
		t.Errorf("api.example.com parent = %T, want *Subdomain", sub.Parent())
	}

	apex := mustHTTPService(t, "https://example.com/")
	if r, ok := apex.Parent().(*RootDomain); ok {
		if r.Domain() != "example.com" {
			t.Errorf("apex parent = %q", r.Domain())
		}
	} else {
		t.Errorf("example.com parent = %T, want *RootDomain", apex.Parent())
	}

	ipHost := mustHTTPService(t, "http://198.51.100.9:8080/")
	if ip, ok := ipHost.Parent().(*IP); ok {
		if ip.Addr() != "198.51.100.9" {
			t.Errorf("ip parent = %q", ip.Addr())
		}
	} else {
		t.Errorf("198.51.100.9 parent = %T, want *IP", ipHost.Parent())
	}
}

// TestNewOtherServiceDedupKey pins the non-HTTP service key format
// "domain|ip|port|service_name": the service name is lowercased so "SSH" and
// "ssh" share a key, the domain is normalized (IDN to punycode), and the
// address is canonicalized like the IP entity.
func TestNewOtherServiceDedupKey(t *testing.T) {
	a, err := NewOtherService("Example.COM.", "", 22, "SSH")
	if err != nil {
		t.Fatalf("NewOtherService: %v", err)
	}
	b, err := NewOtherService("example.com", "", 22, "ssh")
	if err != nil {
		t.Fatalf("NewOtherService: %v", err)
	}
	if a.Key() != "example.com||22|ssh" || b.Key() != a.Key() {
		t.Errorf("keys = %q / %q, want example.com||22|ssh", a.Key(), b.Key())
	}
	if a.Kind() != ServiceOther || a.Type() != TypeService {
		t.Errorf("kind/type = %v/%v", a.Kind(), a.Type())
	}

	c, err := NewOtherService("", "2001:0DB8::0001", 8080, "http")
	if err != nil {
		t.Fatalf("NewOtherService: %v", err)
	}
	if c.Key() != "|2001:db8::1|8080|http" {
		t.Errorf("ip-side key = %q", c.Key())
	}
	if c.IPAddr() != "2001:db8::1" {
		t.Errorf("IPAddr() = %q", c.IPAddr())
	}
}

// TestNewOtherServiceParentPinsHierarchy pins the parent rule: a domain host
// decides the parent (subdomain, or root domain at the apex) even when an IP
// is also given; an address-only service hangs under the IP entity.
func TestNewOtherServiceParentPinsHierarchy(t *testing.T) {
	if s, err := NewOtherService("api.example.com", "", 22, "ssh"); err != nil {
		t.Fatalf("NewOtherService: %v", err)
	} else if p, ok := s.Parent().(*Subdomain); !ok || p.Domain() != "api.example.com" {
		t.Errorf("subdomain parent = %v, want api.example.com", s.Parent())
	}
	if s, err := NewOtherService("example.com", "", 22, "ssh"); err != nil {
		t.Fatalf("NewOtherService: %v", err)
	} else if p, ok := s.Parent().(*RootDomain); !ok || p.Domain() != "example.com" {
		t.Errorf("apex parent = %v, want example.com", s.Parent())
	}
	if s, err := NewOtherService("api.example.com", "203.0.113.7", 22, "ssh"); err != nil {
		t.Fatalf("NewOtherService: %v", err)
	} else if _, ok := s.Parent().(*Subdomain); !ok {
		t.Errorf("both-hosts parent = %T, want *Subdomain (domain side wins)", s.Parent())
	}
	if s, err := NewOtherService("", "203.0.113.7", 22, "ssh"); err != nil {
		t.Fatalf("NewOtherService: %v", err)
	} else if p, ok := s.Parent().(*IP); !ok || p.Addr() != "203.0.113.7" {
		t.Errorf("ip-only parent = %v, want 203.0.113.7", s.Parent())
	}
}

// TestNewOtherServiceRejectsBadInput pins validation: at least one host
// form, a real address, a port in range, a non-empty service name — every
// failure names its field.
func TestNewOtherServiceRejectsBadInput(t *testing.T) {
	tests := []struct {
		domain, ip string
		port       int
		name       string
		wantField  string
	}{
		{"", "", 22, "ssh", "domain"},
		// {"cdn.example.com", "", 22, "", "service_name"} — an empty name is a
		// real state since the shell's scan facts carry only host:port; see
		// TestNewOtherServiceAllowsEmptyServiceName.
		{"cdn.example.com", "", 0, "ssh", "port"},
		{"cdn.example.com", "", 70000, "ssh", "port"},
		{"", "notanip", 22, "ssh", "ip "},
		{"", "d63cd476.cdn.ucloud.com.cn", 22, "ssh", "domain"},
		{"a..b.com", "", 22, "ssh", "domain"},
	}
	for _, tc := range tests {
		s, err := NewOtherService(tc.domain, tc.ip, tc.port, tc.name)
		if err == nil {
			t.Fatalf("NewOtherService(%q,%q,%d,%q): want error, got %q", tc.domain, tc.ip, tc.port, tc.name, s.Key())
		}
		if !strings.Contains(err.Error(), tc.wantField) {
			t.Errorf("NewOtherService(%q,%q,%d,%q): error %q does not mention %q", tc.domain, tc.ip, tc.port, tc.name, err, tc.wantField)
		}
	}
}

// TestNewHTTPServiceRejectsBadInput pins that a URL without scheme or host
// is an error naming the field, not a silent empty-host service.
func TestNewHTTPServiceRejectsBadInput(t *testing.T) {
	for _, raw := range []string{"", "   ", "example.com/x", "https:///path", "https://x.com:abc/"} {
		s, err := NewHTTPService(raw)
		if err == nil {
			t.Fatalf("NewHTTPService(%q): want error, got %q", raw, s.Key())
		}
		if !strings.Contains(err.Error(), "url") {
			t.Errorf("NewHTTPService(%q): error %q does not name the field", raw, err)
		}
	}
}

func mustHTTPService(t *testing.T, raw string) *Service {
	t.Helper()
	s, err := NewHTTPService(raw)
	if err != nil {
		t.Fatalf("NewHTTPService(%q): %v", raw, err)
	}
	return s
}

// An open port with no identified service is a real state: the constructor
// accepts an empty service name, the dedup key keeps its empty last segment,
// and the label the store computes stays readable as host:port.
func TestNewOtherServiceAllowsEmptyServiceName(t *testing.T) {
	svc, err := NewOtherService("", "10.0.0.5", 8022, "")
	if err != nil {
		t.Fatalf("NewOtherService(empty name): %v", err)
	}
	if svc.Key() != "|10.0.0.5|8022|" {
		t.Fatalf("key = %q, want empty last segment", svc.Key())
	}
	named, err := NewOtherService("", "10.0.0.5", 8022, "SSH")
	if err != nil {
		t.Fatalf("NewOtherService(named): %v", err)
	}
	if named.Key() == svc.Key() {
		t.Fatal("empty and named services share a key; they are two assets by design")
	}
}
