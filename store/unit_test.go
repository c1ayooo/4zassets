package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// TestSchemaVersion2RejectsVersion1File pins the version bump: a library on
// the previous on-disk version (1) is refused outright and stays untouched —
// no migration, no cleanup. Reproduction: before the bump the code opened
// version-1 files happily, so a library written by the previous build would
// gain units columns it has no knowledge of and reads would silently diverge.
func TestSchemaVersion2RejectsVersion1File(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	mustMirror(t, s, "unitsversion.example.com", "p1", "f1")
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// restamp the file as the previous schema version
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatalf("stamp version: %v", err)
	}
	_ = raw.Close()

	s2, err := Open(path)
	if err == nil {
		_ = s2.Close()
		t.Fatalf("Open(version 1): want error")
	}
	if !strings.Contains(err.Error(), "1") || !strings.Contains(err.Error(), "版本") {
		t.Errorf("error %q does not name the version conflict", err)
	}
	// the file is untouched: still stamped 1, still holding the rows
	check, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("verify open: %v", err)
	}
	defer check.Close()
	var version int
	if err := check.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Errorf("file version = %d (%v), want 1 untouched", version, err)
	}
	var n int
	if err := check.QueryRow("SELECT count(*) FROM assets").Scan(&n); err != nil || n != 2 {
		t.Errorf("asset rows = %d (%v), want 2 untouched", n, err)
	}
}

// TestCreateUnitAndDuplicate pins unit identity: the normalized name is the
// key, so whitespace variants collapse onto one unit and a genuine second
// naming conflicts with ErrUnitExists.
func TestCreateUnitAndDuplicate(t *testing.T) {
	s := openStore(t)
	u, err := s.CreateUnit("  星澜   科技 ")
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	if u.Name != "星澜 科技" {
		t.Errorf("normalized name = %q, want 星澜 科技", u.Name)
	}
	if _, err := s.CreateUnit("星澜 科技"); !errors.Is(err, ErrUnitExists) {
		t.Errorf("duplicate CreateUnit err = %v, want ErrUnitExists", err)
	}
	if _, err := s.CreateUnit("   "); err == nil {
		t.Errorf("blank CreateUnit: want error")
	}
	units, err := s.Units()
	if err != nil {
		t.Fatalf("Units: %v", err)
	}
	if len(units) != 1 || units[0].ID != u.ID {
		t.Errorf("Units = %+v, want exactly unit %d", units, u.ID)
	}
}

// TestUnitLifecycle walks assign → count → clear → delete, and pins that a
// unit still referenced by assets cannot be deleted: detaching is the
// operator's explicit act, never a side effect of deletion.
func TestUnitLifecycle(t *testing.T) {
	s := openStore(t)
	idA := mustMirror(t, s, "10.0.0.1", "p1", "f1")
	idB := mustMirror(t, s, "10.0.0.2", "p1", "f2")
	u, err := s.CreateUnit("事业部 A")
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	if err := s.SetAssetUnit(idA, u.ID); err != nil {
		t.Fatalf("SetAssetUnit: %v", err)
	}
	if err := s.SetAssetUnit(idB, u.ID); err != nil {
		t.Fatalf("SetAssetUnit(second): %v", err)
	}
	if err := s.DeleteUnit(u.ID); !errors.Is(err, ErrUnitInUse) {
		t.Errorf("DeleteUnit(in use) err = %v, want ErrUnitInUse", err)
	}
	units, err := s.Units()
	if err != nil {
		t.Fatalf("Units: %v", err)
	}
	if len(units) != 1 || units[0].Assets != 2 {
		t.Errorf("Units = %+v, want one unit with 2 assets", units)
	}
	a, err := s.Asset(idA)
	if err != nil {
		t.Fatalf("Asset: %v", err)
	}
	if a.UnitID != u.ID {
		t.Errorf("asset unit = %d, want %d", a.UnitID, u.ID)
	}
	if err := s.SetAssetUnit(idA, 0); err != nil {
		t.Fatalf("clear SetAssetUnit: %v", err)
	}
	if err := s.DeleteUnit(u.ID); !errors.Is(err, ErrUnitInUse) {
		t.Errorf("DeleteUnit(one asset left) err = %v, want ErrUnitInUse", err)
	}
	if err := s.SetAssetUnit(idB, 0); err != nil {
		t.Fatalf("clear second SetAssetUnit: %v", err)
	}
	if err := s.DeleteUnit(u.ID); err != nil {
		t.Fatalf("DeleteUnit: %v", err)
	}
	if err := s.DeleteUnit(u.ID); !errors.Is(err, ErrUnitNotFound) {
		t.Errorf("DeleteUnit(missing) err = %v, want ErrUnitNotFound", err)
	}
	if err := s.SetAssetUnit(idA, 999); !errors.Is(err, ErrUnitNotFound) {
		t.Errorf("SetAssetUnit(missing unit) err = %v, want ErrUnitNotFound", err)
	}
	if _, err := s.Asset(999); !errors.Is(err, ErrAssetNotFound) {
		t.Errorf("Asset(missing) err = %v, want ErrAssetNotFound", err)
	}
}

// TestSearchByUnit pins the query field: unit matches the unit name
// (fuzzy, exact, exclude). Assets without a unit never match unit!=X —
// the NULL three-valued logic the rest of the language already follows.
func TestSearchByUnit(t *testing.T) {
	s := openStore(t)
	idA := mustMirror(t, s, "10.1.0.1", "p1", "f1")
	idB := mustMirror(t, s, "10.1.0.2", "p1", "f2")
	mustMirror(t, s, "10.1.0.3", "p1", "f3")
	u, err := s.CreateUnit("星澜科技")
	if err != nil {
		t.Fatalf("CreateUnit: %v", err)
	}
	for _, id := range []int64{idA, idB} {
		if err := s.SetAssetUnit(id, u.ID); err != nil {
			t.Fatalf("SetAssetUnit(%d): %v", id, err)
		}
	}
	got := searchKeys(t, s, "", `unit=="星澜科技"`)
	if len(got) != 2 {
		t.Errorf("unit==exact = %v, want both assigned assets", got)
	}
	got = searchKeys(t, s, "", "unit=澜")
	if len(got) != 2 {
		t.Errorf("unit fuzzy = %v, want both assigned assets", got)
	}
	got = searchKeys(t, s, "", `unit=="星澜科技X"`)
	if len(got) != 0 {
		t.Errorf("unit==miss = %v, want none", got)
	}
	got = searchKeys(t, s, "", `unit!="星澜科技"`)
	if len(got) != 0 {
		// NULL three-valued logic: unassigned rows are not "a different unit",
		// they are outside the predicate entirely.
		t.Errorf("unit!= on unassigned = %v, want none (NULL logic)", got)
	}
}
