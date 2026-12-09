package model

import "testing"

// TestTypeConstantsMatchReferenceStorage pins the type strings: they are the
// ARTEX-Pro assets.type values, so the store layer can persist them as-is.
func TestTypeConstantsMatchReferenceStorage(t *testing.T) {
	tests := []struct {
		typ  Type
		want string
	}{
		{TypeRootDomain, "root_domain"},
		{TypeSubdomain, "subdomain"},
		{TypeIP, "ip"},
		{TypeService, "service"},
		{TypeApp, "app"},
		{TypeEndpoint, "endpoint"},
	}
	for _, tc := range tests {
		if string(tc.typ) != tc.want {
			t.Errorf("constant %q != reference value %q", string(tc.typ), tc.want)
		}
	}
}

// TestZeroEntitiesAreInert pins why the closed type is safe even though Go
// allows declaring zero values outside the package: no zero value produces a
// key any constructor could ever return, so a zero entity can neither dedup
// against nor attach under a real asset.
func TestZeroEntitiesAreInert(t *testing.T) {
	var (
		root     RootDomain
		sub      Subdomain
		ip       IP
		svc      Service
		app      App
		endpoint Endpoint
	)
	entityKeys := map[Entity]string{
		&root:     "",
		&sub:      "|",
		&ip:       "",
		&svc:      "||0|",
		&app:      "name:",
		&endpoint: "|",
	}
	for e, want := range entityKeys {
		if e.Key() != want {
			t.Errorf("%T zero Key() = %q, want %q", e, e.Key(), want)
		}
		switch e.(type) {
		case *RootDomain, *IP:
			if e.Parent() != nil {
				t.Errorf("%T zero Parent() = %v, want nil", e, e.Parent())
			}
		}
	}
}

// TestConstructorsReturnClosedTypes walks every constructor and asserts the
// returned entity reports its own Type constant — the interface is the only
// handle callers need for walking the hierarchy.
func TestConstructorsReturnClosedTypes(t *testing.T) {
	cases := []struct {
		build func() (Entity, error)
		want  Type
	}{
		{func() (Entity, error) { return NewRootDomain("example.com") }, TypeRootDomain},
		{func() (Entity, error) { return NewSubdomain("api.example.com", "", nil) }, TypeSubdomain},
		{func() (Entity, error) { return NewIP("203.0.113.7") }, TypeIP},
		{func() (Entity, error) { return NewHTTPService("https://example.com/") }, TypeService},
		{func() (Entity, error) {
			svc, err := NewHTTPService("https://example.com/")
			if err != nil {
				return nil, err
			}
			return NewApp("MyApp", "", svc)
		}, TypeApp},
		{func() (Entity, error) { return NewEndpoint("https://example.com/a", "GET") }, TypeEndpoint},
	}
	for i, tc := range cases {
		e, err := tc.build()
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if e.Type() != tc.want {
			t.Errorf("case %d: Type() = %v, want %v", i, e.Type(), tc.want)
		}
	}
}
