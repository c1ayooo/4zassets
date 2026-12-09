package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// TestOpenCreatesAndReopens pins the open contract: a fresh path gets the
// schema and the version stamp, and reopening the same file succeeds.
func TestOpenCreatesAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open(fresh): %v", err)
	}
	mustMirror(t, s, "example.com", "p1", "f1")
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("Open(existing): %v", err)
	}
	defer s2.Close()
	keys := searchKeys(t, s2, "", "type==root_domain")
	if len(keys) != 1 || keys[0] != "root_domain/example.com" {
		t.Errorf("reopened library lost data: %v", keys)
	}
}

// TestOpenRejectsVersionMismatch pins the version policy: a file stamped
// with another schema version is refused, the file itself stays untouched —
// no migration, no cleanup. After the failed open the file still carries the
// foreign version and the original rows.
func TestOpenRejectsVersionMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	mustMirror(t, s, "versiontest.example.com", "p1", "f1")
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatalf("stamp version: %v", err)
	}
	_ = raw.Close()
	_ = s.Close()

	s2, err := Open(path)
	if err == nil {
		_ = s2.Close()
		t.Fatalf("Open(version 999): want error")
	}
	if !strings.Contains(err.Error(), "999") || !strings.Contains(err.Error(), "版本") {
		t.Errorf("error %q does not name the version conflict", err)
	}
	// the file is untouched: still stamped 999, still holding the row
	check, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("verify open: %v", err)
	}
	defer check.Close()
	var version int
	if err := check.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 999 {
		t.Errorf("file version = %d (%v), want 999 untouched", version, err)
	}
	var n int
	if err := check.QueryRow("SELECT count(*) FROM assets").Scan(&n); err != nil || n != 2 {
		t.Errorf("asset rows = %d (%v), want 2 untouched", n, err)
	}
}

// TestOpenRefusesTruncatedSchema pins that a version-matching file with
// missing tables is refused instead of patched up.
func TestOpenRefusesTruncatedSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	_ = s.Close()
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	if _, err := raw.Exec("DROP TABLE candidates"); err != nil {
		t.Fatalf("drop table: %v", err)
	}
	_ = raw.Close()

	s2, err := Open(path)
	if err == nil {
		_ = s2.Close()
		t.Fatalf("Open(truncated): want error")
	}
	if !strings.Contains(err.Error(), "不完整") {
		t.Errorf("error %q does not name the incompleteness", err)
	}
}

// TestOpenPathWithSpecialCharacters pins the DSN rule: the file path is part
// of a file: URI built with net/url, so spaces, '?' and '#' survive as path
// bytes instead of terminating the path or starting a query.
func TestOpenPathWithSpecialCharacters(t *testing.T) {
	dir := t.TempDir()
	names := []string{
		"space dir/assets.db",
		"q?mark/assets.db",
		"hash#tag/assets.db",
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		s, err := Open(path)
		if err != nil {
			t.Fatalf("Open(%q): %v", name, err)
		}
		mustMirror(t, s, "special.example.com", "p1", "f1")
		if err := s.Close(); err != nil {
			t.Fatalf("Close(%q): %v", name, err)
		}
		// reopening must find the same library, not create a new file
		s2, err := Open(path)
		if err != nil {
			t.Fatalf("reopen %q: %v", name, err)
		}
		keys := searchKeys(t, s2, "", "type==root_domain")
		if len(keys) != 1 {
			t.Errorf("reopened %q lost data: %v", name, keys)
		}
		_ = s2.Close()
	}
}

// TestSchemaStoresProjectIDsAsText pins the protocol fix: the three project
// columns are TEXT, so no caller can smuggle a numeric project id through
// the storage layer.
func TestSchemaStoresProjectIDsAsText(t *testing.T) {
	s := openStore(t)
	for _, table := range []string{"sources", "members", "candidates"} {
		var typ string
		if err := s.db.QueryRow(`SELECT type FROM pragma_table_info(?) WHERE name='project_id'`, table).Scan(&typ); err != nil {
			t.Fatalf("pragma_table_info(%s): %v", table, err)
		}
		if typ != "TEXT" {
			t.Errorf("%s.project_id is %q, want TEXT", table, typ)
		}
	}
	// and a string id round-trips through the write path unchanged
	mustMirror(t, s, "textid.example.com", "p1", "f1")
	var stored string
	if err := s.db.QueryRow("SELECT project_id FROM sources WHERE fact_id='f1'").Scan(&stored); err != nil || stored != "p1" {
		t.Errorf("stored project_id = %q (%v), want p1 verbatim", stored, err)
	}
}
