package model

import (
	"strings"
	"testing"
)

func mustApp(t *testing.T, name, bundleID string, svc *Service) *App {
	t.Helper()
	a, err := NewApp(name, bundleID, svc)
	if err != nil {
		t.Fatalf("NewApp(%q,%q): %v", name, bundleID, err)
	}
	return a
}

// TestAppDedupKeyPrefersBundle pins the identity rule: with a bundle ID the
// name is descriptive and the key is the bundle; without one the name is the
// key. The prefix keeps the two identities apart — same string, different
// key — mirroring the reference's two partial unique indexes.
func TestAppDedupKeyPrefersBundle(t *testing.T) {
	svc := mustHTTPService(t, "https://apps.example.com/")
	byBundle := mustApp(t, "MyApp", "com.example.myapp", svc)
	renamed := mustApp(t, "MyApp Updated", "com.example.myapp", svc)
	if byBundle.Key() != "bundle:com.example.myapp" || renamed.Key() != byBundle.Key() {
		t.Errorf("bundle keys = %q / %q", byBundle.Key(), renamed.Key())
	}
	byName := mustApp(t, "UniqueAppNoBundle", "", svc)
	if byName.Key() != "name:UniqueAppNoBundle" {
		t.Errorf("name key = %q", byName.Key())
	}
	sameString := mustApp(t, "X", "X", svc)
	nameOnly := mustApp(t, "X", "", svc)
	if sameString.Key() == nameOnly.Key() {
		t.Errorf("bundle-keyed and name-keyed apps share key %q", sameString.Key())
	}
	if byBundle.Type() != TypeApp {
		t.Errorf("Type() = %v", byBundle.Type())
	}
	if byBundle.Name() != "MyApp" || byBundle.BundleID() != "com.example.myapp" {
		t.Errorf("accessors = %q/%q", byBundle.Name(), byBundle.BundleID())
	}
}

// TestAppParentIsTheGivenService pins that the parent is exactly the service
// handed to the constructor — an app always arrives through a service.
func TestAppParentIsTheGivenService(t *testing.T) {
	svc := mustHTTPService(t, "https://apps.example.com/")
	a := mustApp(t, "MyApp", "", svc)
	if a.Parent() != Entity(svc) {
		t.Fatalf("Parent() = %v, want the constructed service", a.Parent())
	}
	if _, ok := a.Parent().(*Service); !ok {
		t.Fatalf("Parent() = %T, want *Service", a.Parent())
	}
}

// TestNewAppRejectsBadInput pins validation: a non-empty name and a parent
// service are both required, failures name the field.
func TestNewAppRejectsBadInput(t *testing.T) {
	svc := mustHTTPService(t, "https://apps.example.com/")
	if a, err := NewApp("", "", svc); err == nil {
		t.Fatalf("empty name: want error, got %q", a.Key())
	} else if !strings.Contains(err.Error(), "name") {
		t.Errorf("empty name: error %q does not name the field", err)
	}
	if a, err := NewApp("MyApp", "", nil); err == nil {
		t.Fatalf("nil service: want error, got %q", a.Key())
	} else if !strings.Contains(err.Error(), "service") {
		t.Errorf("nil service: error %q does not name the field", err)
	}
}
