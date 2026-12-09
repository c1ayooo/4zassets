package model

import (
	"strings"
	"testing"
)

// TestTemplatePathFoldsHighCardinalitySegments ports the reference table:
// numeric segments fold to {id}, UUIDs to {uuid}, long hex to {hex}, long
// opaque tokens to {token}; empty collapses to "/".
func TestTemplatePathFoldsHighCardinalitySegments(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"", "/"},
		{"/", "/"},
		{"/user/123", "/user/{id}"},
		{"/user/123/posts/9", "/user/{id}/posts/{id}"},
		{"/file/123e4567-e89b-12d3-a456-426614174000", "/file/{uuid}"},
		{"/blob/deadbeefdeadbeefdeadbeefdeadbeef", "/blob/{hex}"},
		{"/s/gA5cD3x9pQ2vB7nM4kL8jH6f", "/s/{token}"},
		{"/static/logo.png", "/static/logo.png"},
		{"/a//b", "/a//b"},
		{"/2024/06/report", "/{id}/{id}/report"},
	}
	for _, tc := range tests {
		if got := TemplatePath(tc.path); got != tc.want {
			t.Errorf("TemplatePath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// TestNewEndpointKey pins the endpoint dedup key: origin + templated path +
// uppercased method. The query string is excluded so parameterized calls
// collapse onto one endpoint, and a missing path counts as "/".
func TestNewEndpointKey(t *testing.T) {
	tests := []struct {
		raw    string
		method string
		want   string
	}{
		{"https://api.example.com/users/123", "get", "https://api.example.com/users/{id}|GET"},
		{"https://api.example.com/users", "GET", "https://api.example.com/users|GET"},
		{"https://api.example.com", "GET", "https://api.example.com/|GET"},
		{"https://api.example.com/", "GET", "https://api.example.com/|GET"},
		{"https://api.example.com/users?id=1", "GET", "https://api.example.com/users|GET"},
		{"http://198.51.100.9:8080/x/1", "POST", "http://198.51.100.9:8080/x/{id}|POST"},
		{"https://api.example.com:443/users/123", "GET", "https://api.example.com/users/{id}|GET"},
	}
	// an explicit default port must not split an endpoint or its parent service
	withPort, err := NewEndpoint("https://api.example.com:443/users", "GET")
	if err != nil {
		t.Fatalf("NewEndpoint(:443): %v", err)
	}
	withoutPort, err := NewEndpoint("https://api.example.com/users", "GET")
	if err != nil {
		t.Fatalf("NewEndpoint: %v", err)
	}
	if withPort.Key() != withoutPort.Key() {
		t.Errorf("default-port spellings split the endpoint: %q vs %q", withPort.Key(), withoutPort.Key())
	}
	if withPort.Parent() != withoutPort.Parent() && withPort.Origin() != withoutPort.Origin() {
		t.Errorf("default-port spellings split the origin: %q vs %q", withPort.Origin(), withoutPort.Origin())
	}
	for _, tc := range tests {
		e, err := NewEndpoint(tc.raw, tc.method)
		if err != nil {
			t.Fatalf("NewEndpoint(%q,%q): %v", tc.raw, tc.method, err)
		}
		if e.Key() != tc.want {
			t.Errorf("NewEndpoint(%q,%q).Key() = %q, want %q", tc.raw, tc.method, e.Key(), tc.want)
		}
		if e.Type() != TypeEndpoint {
			t.Errorf("NewEndpoint(%q,%q).Type() = %v", tc.raw, tc.method, e.Type())
		}
	}
}

// TestNewEndpointKeepsRawPathAndFoldsTemplate pins that the raw escaped path
// and the folded template stay distinguishable on the entity.
func TestNewEndpointKeepsRawPathAndFoldsTemplate(t *testing.T) {
	e, err := NewEndpoint("https://api.example.com/a%20b/123", "GET")
	if err != nil {
		t.Fatalf("NewEndpoint: %v", err)
	}
	if e.Path() != "/a%20b/123" {
		t.Errorf("Path() = %q", e.Path())
	}
	if e.Template() != "/a%20b/{id}" {
		t.Errorf("Template() = %q", e.Template())
	}
	if e.Origin() != "https://api.example.com" {
		t.Errorf("Origin() = %q", e.Origin())
	}
	if e.Method() != "GET" {
		t.Errorf("Method() = %q", e.Method())
	}
}

// TestNewEndpointParentIsOriginService pins the parent rule: the parent is
// the HTTP service of the URL origin, computed from the raw input; for an IP
// host the hierarchy walks endpoint -> service -> IP.
func TestNewEndpointParentIsOriginService(t *testing.T) {
	e, err := NewEndpoint("https://api.example.com/users?id=1", "GET")
	if err != nil {
		t.Fatalf("NewEndpoint: %v", err)
	}
	svc, ok := e.Parent().(*Service)
	if !ok {
		t.Fatalf("Parent() = %T, want *Service", e.Parent())
	}
	if svc.Key() != mustHTTPService(t, "https://api.example.com/").Key() {
		t.Errorf("parent key = %q, want the origin service key", svc.Key())
	}

	ipEndpoint, err := NewEndpoint("http://198.51.100.9:8080/x", "GET")
	if err != nil {
		t.Fatalf("NewEndpoint: %v", err)
	}
	ipSvc, ok := ipEndpoint.Parent().(*Service)
	if !ok || ipSvc.Key() != mustHTTPService(t, "http://198.51.100.9:8080").Key() {
		t.Fatalf("ip endpoint parent = %v", ipEndpoint.Parent())
	}
	ip, ok := ipSvc.Parent().(*IP)
	if !ok || ip.Addr() != "198.51.100.9" {
		t.Errorf("service grandparent = %v, want IP 198.51.100.9", ipSvc.Parent())
	}
}

// TestNewEndpointRejectsBadInput pins validation: non-empty URL and method,
// URL with scheme and host; every failure names its field.
func TestNewEndpointRejectsBadInput(t *testing.T) {
	tests := []struct {
		raw, method, wantField string
	}{
		{"", "GET", "url"},
		{"   ", "GET", "url"},
		{"example.com/x", "GET", "url"},
		{"https:///path", "GET", "url"},
		{"https://api.example.com/users", "", "method"},
		{"https://api.example.com/users", "   ", "method"},
	}
	for _, tc := range tests {
		e, err := NewEndpoint(tc.raw, tc.method)
		if err == nil {
			t.Fatalf("NewEndpoint(%q,%q): want error, got %q", tc.raw, tc.method, e.Key())
		}
		if !strings.Contains(err.Error(), tc.wantField) {
			t.Errorf("NewEndpoint(%q,%q): error %q does not mention %q", tc.raw, tc.method, err, tc.wantField)
		}
	}
}
