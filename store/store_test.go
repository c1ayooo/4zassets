package store

import (
	"path/filepath"
	"testing"

	"github.com/c1ayooo/4zassets/model"
)

// openStore opens a fresh file library in the test's temp dir.
func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "assets.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// mustClassify turns a raw string into a constructed entity.
func mustClassify(t *testing.T, raw string) model.Entity {
	t.Helper()
	e, err := ClassifyRaw(raw, "")
	if err != nil {
		t.Fatalf("ClassifyRaw(%q): %v", raw, err)
	}
	return e
}

// mustMirror classifies raw and mirrors it as a constructed entity, returning
// the primary asset id.
func mustMirror(t *testing.T, s *Store, raw string, projectID string, factID string) int64 {
	t.Helper()
	id, err := s.Mirror(MirrorInput{Entity: mustClassify(t, raw), Source: SourceRef{ProjectID: projectID, FactID: factID, AssertVer: 1}, Evidence: []string{"ev:" + factID}})
	if err != nil {
		t.Fatalf("Mirror(%q): %v", raw, err)
	}
	return id
}

// mustCandidate drives a candidate from add to evaluated, returning its id.
func mustCandidate(t *testing.T, s *Store, projectID string, origin, raw string) int64 {
	t.Helper()
	id, err := s.AddCandidate(projectID, origin, raw)
	if err != nil {
		t.Fatalf("AddCandidate(%q): %v", raw, err)
	}
	if err := s.RecordEvaluation(projectID, id, 5, "worth a look", true, "reviewer-1"); err != nil {
		t.Fatalf("RecordEvaluation(%d): %v", id, err)
	}
	return id
}

// searchKeys runs a query and returns the result keys in order.
func searchKeys(t *testing.T, s *Store, projectID string, expr string) []string {
	t.Helper()
	res, err := s.Search(projectID, expr, SearchOptions{})
	if err != nil {
		t.Fatalf("Search(%q): %v", expr, err)
	}
	keys := make([]string, 0, len(res.Items))
	for _, a := range res.Items {
		keys = append(keys, string(a.Type)+"/"+a.Key)
	}
	return keys
}

func containsKey(keys []string, want string) bool {
	for _, k := range keys {
		if k == want {
			return true
		}
	}
	return false
}
