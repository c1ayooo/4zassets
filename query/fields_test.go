package query

import "testing"

// TestFieldKindOfResolvesCatalog pins the field catalog: exactly the fields
// the store executor can answer, with their kinds.
func TestFieldKindOfResolvesCatalog(t *testing.T) {
	tests := []struct {
		name string
		want FieldKind
	}{
		{"type", FieldEnum},
		{"coverage", FieldEnum},
		{"domain", FieldString},
		{"root_domain", FieldString},
		{"ip", FieldString},
		{"port", FieldNumeric},
		{"url", FieldString},
		{"service_type", FieldString},
		{"method", FieldString},
		{"path", FieldString},
		{"app_name", FieldString},
		{"bundle_id", FieldString},
		{"record_type", FieldString},
		{"project", FieldString},
		{"TYPE", FieldEnum},
	}
	for _, tc := range tests {
		kind, ok := FieldKindOf(tc.name)
		if !ok || kind != tc.want {
			t.Errorf("FieldKindOf(%q) = %q,%v; want %q,true", tc.name, kind, ok, tc.want)
		}
	}
}

// TestFieldCatalogDropsReferenceOnlyFields pins why the removed names are
// gone: the store has no attribute behind them, so accepting them would
// parse queries that match nothing. They fall back to bare-text tokens now.
func TestFieldCatalogDropsReferenceOnlyFields(t *testing.T) {
	removed := []string{
		"page_title", "title", "icp", "app_icp", "category",
		"technology", "technologies", "tech",
		"status_code", "status", "task_id", "company_id",
	}
	for _, name := range removed {
		if _, ok := FieldKindOf(name); ok {
			t.Errorf("FieldKindOf(%q) = accepted, want removed", name)
		}
	}
}

// TestFieldKindOfRejectsUnknownNames pins the closed catalog: names outside
// the table report false.
func TestFieldKindOfRejectsUnknownNames(t *testing.T) {
	for _, name := range []string{"foo", "domains", ""} {
		if _, ok := FieldKindOf(name); ok {
			t.Errorf("FieldKindOf(%q) = accepted, want false", name)
		}
	}
}

// TestFieldValuesPinsEnumSets pins the closed value sets: entity types come
// from the model constants, coverage has exactly the three Coverage states.
func TestFieldValuesPinsEnumSets(t *testing.T) {
	types, ok := FieldValues("type")
	if !ok || len(types) != 6 {
		t.Fatalf("FieldValues(type) = %v,%v; want the six entity types", types, ok)
	}
	wantTypes := []string{"root_domain", "subdomain", "ip", "service", "app", "endpoint"}
	for i, want := range wantTypes {
		if types[i] != want {
			t.Errorf("type value %d = %q, want %q", i, types[i], want)
		}
	}
	coverage, ok := FieldValues("coverage")
	if !ok || len(coverage) != 3 {
		t.Fatalf("FieldValues(coverage) = %v,%v", coverage, ok)
	}
	wantCoverage := []string{"tested", "untested", "outside"}
	for i, want := range wantCoverage {
		if coverage[i] != want {
			t.Errorf("coverage value %d = %q, want %q", i, coverage[i], want)
		}
	}
	if _, ok := FieldValues("domain"); ok {
		t.Errorf("FieldValues(domain) = accepted, want false (not an enum)")
	}
}
