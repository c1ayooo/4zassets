package store

import (
	"testing"

	"github.com/c1ayooo/4zassets/model"
)

// Sources lists every source row of one asset, oldest first; an asset
// without sources returns an empty slice, not an error.
func TestSourcesReturnsTheAssetRows(t *testing.T) {
	s := openStore(t)
	defer s.Close()
	id := mustMirror(t, s, "src.example.com", "p1", "f1")
	mustMirror(t, s, "src.example.com", "p2", "f2")
	if err := s.WithdrawSource("p2", "f2"); err != nil {
		t.Fatalf("WithdrawSource: %v", err)
	}
	sources, err := s.Sources(id)
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("Sources = %d rows, want 2", len(sources))
	}
	if sources[0].ProjectID != "p1" || sources[0].FactID != "f1" || sources[0].Status != "active" {
		t.Errorf("source[0] = %+v", sources[0])
	}
	if sources[1].ProjectID != "p2" || sources[1].Status != "withdrawn" {
		t.Errorf("source[1] = %+v", sources[1])
	}
	if sources[1].AssertVer != 1 || sources[1].ObservedAt.IsZero() {
		t.Errorf("source[1] fields = %+v", sources[1])
	}
	empty, err := s.Sources(999999)
	if err != nil || len(empty) != 0 {
		t.Fatalf("Sources(unknown) = %v, %v; want empty, nil", empty, err)
	}
}

// Meta is a small key-value table: set overwrites, missing keys read back as
// absent, and an empty value is a value.
func TestMetaSetAndGet(t *testing.T) {
	s := openStore(t)
	defer s.Close()
	if _, ok, err := s.GetMeta("backfill_done"); err != nil || ok {
		t.Fatalf("GetMeta(missing) = %q, %t, %v", "", ok, err)
	}
	if err := s.SetMeta("backfill_done", "2026-12-09T00:00:00Z"); err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	v, ok, err := s.GetMeta("backfill_done")
	if err != nil || !ok || v != "2026-12-09T00:00:00Z" {
		t.Fatalf("GetMeta = %q, %t, %v", v, ok, err)
	}
	if err := s.SetMeta("backfill_done", "second"); err != nil {
		t.Fatalf("SetMeta(overwrite): %v", err)
	}
	if v, ok, err := s.GetMeta("backfill_done"); err != nil || !ok || v != "second" {
		t.Fatalf("GetMeta after overwrite = %q, %t, %v", v, ok, err)
	}
}

// Reset wipes every table and the meta markers in one transaction: the
// explicit rebuild starts from an empty library.
func TestResetClearsEverything(t *testing.T) {
	s := openStore(t)
	defer s.Close()
	id := mustMirror(t, s, "reset.example.com", "p1", "f1")
	if err := s.SetMeta("backfill_done", "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.Reset(); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if _, err := s.Sources(id); err != nil {
		t.Fatalf("Sources after Reset: %v", err)
	}
	roots, err := s.Roots()
	if err != nil || len(roots) != 0 {
		t.Fatalf("Roots after Reset = %v, %v; want empty", roots, err)
	}
	cands, err := s.ListCandidates("p1", "")
	if err != nil || len(cands) != 0 {
		t.Fatalf("ListCandidates after Reset = %v, %v", cands, err)
	}
	if _, ok, err := s.GetMeta("backfill_done"); err != nil || ok {
		t.Fatal("meta survived Reset")
	}
}

// Review hits ride the candidate as structured rows: set while evaluated,
// surfaced by the list, cleared by a successful registration and by a drop.
func TestReviewHitsRoundTrip(t *testing.T) {
	s := openStore(t)
	defer s.Close()
	id, err := s.AddCandidate("p1", "probe", `{"raw":"review.example.com"}`)
	if err != nil {
		t.Fatalf("AddCandidate: %v", err)
	}
	if err := s.RecordEvaluation("p1", id, 3, "值得看", true, "worker"); err != nil {
		t.Fatalf("RecordEvaluation: %v", err)
	}
	hits := []ReviewHit{{Type: "subdomain", Key: "review.example.com", Rule: "R3", Verdict: "review"}}
	if err := s.SetReviewHits(id, hits); err != nil {
		t.Fatalf("SetReviewHits: %v", err)
	}
	got, err := s.ListCandidates("p1", "")
	if err != nil || len(got) != 1 || len(got[0].ReviewHits) != 1 || got[0].ReviewHits[0].Rule != "R3" {
		t.Fatalf("ListCandidates review hits = %+v, %v", got, err)
	}

	// Registration clears the pending hits: nothing is waiting anymore.
	if err := s.Register("p1", id, nil); err != nil {
		t.Fatalf("Register: %v", err)
	}
	got, err = s.ListCandidates("p1", "")
	if err != nil || len(got[0].ReviewHits) != 0 {
		t.Fatalf("review hits after register = %+v, %v", got, err)
	}

	// Drop clears them too.
	id2, _ := s.AddCandidate("p1", "probe", `{"raw":"drop.example.com"}`)
	_ = s.RecordEvaluation("p1", id2, 1, "", false, "worker")
	_ = s.SetReviewHits(id2, hits)
	if err := s.Drop("p1", id2); err != nil {
		t.Fatalf("Drop: %v", err)
	}
	got, _ = s.ListCandidates("p1", "")
	for _, c := range got {
		if c.ID == id2 && len(c.ReviewHits) != 0 {
			t.Fatalf("review hits survived drop: %+v", c.ReviewHits)
		}
	}
	if err := s.SetReviewHits(id2, hits); err == nil {
		t.Fatal("SetReviewHits accepted a dropped candidate")
	}
}

// An unnamed service's label stays readable: host:port, not "@host:port".
func TestUnnamedServiceLabelIsHostPort(t *testing.T) {
	s := openStore(t)
	defer s.Close()
	svc, err := NewOtherServiceForTest()
	if err != nil {
		t.Fatalf("construct service: %v", err)
	}
	if _, err := s.Mirror(MirrorInput{Entity: svc, Source: SourceRef{ProjectID: "p1", FactID: "f1", AssertVer: 1}}); err != nil {
		t.Fatalf("Mirror: %v", err)
	}
	res, err := s.Search("", `type=="service"`, SearchOptions{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].Label != "10.0.0.5:8022" {
		t.Fatalf("service label = %+v, want 10.0.0.5:8022", res.Items)
	}
}

// NewOtherServiceForTest builds the unnamed service the shell's scan facts
// mirror into.
func NewOtherServiceForTest() (model.Entity, error) {
	return model.NewOtherService("", "10.0.0.5", 8022, "")
}
