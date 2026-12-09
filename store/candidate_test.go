package store

import (
	"fmt"
	"strings"
	"testing"

	"github.com/c1ayooo/4zassets/model"
)

// TestCandidateLifecycle pins the four states: add lands pending, evaluation
// records the result and moves to evaluated, registration moves to
// registered, and the list endpoint filters by both project and state.
func TestCandidateLifecycle(t *testing.T) {
	s := openStore(t)
	id, err := s.AddCandidate("p1", "cyberspace-discovery", `{"raw":"cand.example.com"}`)
	if err != nil {
		t.Fatalf("AddCandidate: %v", err)
	}
	pending, err := s.ListCandidates("p1", CandidatePending)
	if err != nil || len(pending) != 1 || pending[0].ID != id || pending[0].Origin != "cyberspace-discovery" {
		t.Fatalf("pending list = %+v (%v)", pending, err)
	}
	if err := s.RecordEvaluation("p1", id, 8, "in scope, promising", true, "reviewer-1"); err != nil {
		t.Fatalf("RecordEvaluation: %v", err)
	}
	evaluated, err := s.ListCandidates("p1", CandidateEvaluated)
	if err != nil || len(evaluated) != 1 {
		t.Fatalf("evaluated list = %+v (%v)", evaluated, err)
	}
	c := evaluated[0]
	if c.Priority != 8 || c.Reason != "in scope, promising" || !c.Enqueued || c.Evaluator != "reviewer-1" || c.EvaluatedAt.IsZero() {
		t.Errorf("evaluation result = %+v", c)
	}
	if pending, _ := s.ListCandidates("p1", CandidatePending); len(pending) != 0 {
		t.Errorf("pending list after evaluation = %+v", pending)
	}
	if err := s.Register("p1", id, func(model.Entity) error { return nil }); err != nil {
		t.Fatalf("Register: %v", err)
	}
	registered, err := s.ListCandidates("p1", CandidateRegistered)
	if err != nil || len(registered) != 1 || registered[0].Status != CandidateRegistered {
		t.Fatalf("registered list = %+v (%v)", registered, err)
	}
	if got := searchKeys(t, s, "p1", "type==subdomain"); len(got) != 1 || !containsKey(got, "subdomain/cand.example.com|") {
		t.Errorf("registered chain = %v", got)
	}
	if got := searchKeys(t, s, "p1", "type==root_domain"); len(got) != 1 {
		t.Errorf("registered root = %v", got)
	}
	// evaluated and registered candidates cannot be re-evaluated
	if err := s.RecordEvaluation("p1", id, 1, "again", false, "x"); err == nil {
		t.Errorf("re-evaluating a registered candidate: want error")
	}
	if err := s.Register("p1", id, nil); err == nil {
		t.Errorf("re-registering a registered candidate: want error")
	}
}

// TestRegisterAdmitRejectsRollsBackEverything pins the review gate: one
// rejection anywhere in the chain aborts the whole registration — no assets,
// no membership, and the candidate stays evaluated.
func TestRegisterAdmitRejectsRollsBackEverything(t *testing.T) {
	s := openStore(t)
	mustMirror(t, s, "existing.example.com", "p1", "f0")
	before := searchKeys(t, s, "", "")

	id, err := s.AddCandidate("p1", "probe", `{"raw":"rejected.example.com"}`)
	if err != nil {
		t.Fatalf("AddCandidate: %v", err)
	}
	if err := s.RecordEvaluation("p1", id, 3, "unsure", true, "rev"); err != nil {
		t.Fatalf("RecordEvaluation: %v", err)
	}
	// the review inspects every chain entity (root first, then the leaf) and
	// rejects the leaf
	var seen []string
	err = s.Register("p1", id, func(e model.Entity) error {
		seen = append(seen, string(e.Type())+"/"+e.Key())
		if e.Type() == model.TypeSubdomain {
			return fmt.Errorf("out of scope")
		}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "范围复核拒绝") {
		t.Fatalf("Register with rejecting admit: err = %v, want 范围复核拒绝", err)
	}
	after := searchKeys(t, s, "", "")
	if len(after) != len(before) {
		t.Errorf("rejected registration changed the library: before %v after %v", before, after)
	}
	if evaluated, _ := s.ListCandidates("p1", CandidateEvaluated); len(evaluated) != 1 {
		t.Errorf("candidate moved out of evaluated: %+v", evaluated)
	}
	want := []string{"root_domain/example.com", "subdomain/rejected.example.com|"}
	if len(seen) != 2 || seen[0] != want[0] || seen[1] != want[1] {
		t.Errorf("admit visit order = %v, want %v (parents first)", seen, want)
	}
}

// TestRegisterNilAdmitSkipsReview pins that a nil admit registers without a
// review — the no-scoping-configured path.
func TestRegisterNilAdmitSkipsReview(t *testing.T) {
	s := openStore(t)
	id := mustCandidate(t, s, "p1", "probe", `{"raw":"noreview.example.com"}`)
	if err := s.Register("p1", id, nil); err != nil {
		t.Fatalf("Register(nil): %v", err)
	}
	if got := searchKeys(t, s, "p1", "type==subdomain"); len(got) != 1 || !containsKey(got, "subdomain/noreview.example.com|") {
		t.Errorf("chain = %v", got)
	}
}

// TestRegisterRequiresEvaluated pins the state machine: a pending candidate
// cannot register, and an unknown id is an error.
func TestRegisterRequiresEvaluated(t *testing.T) {
	s := openStore(t)
	id, err := s.AddCandidate("p1", "probe", `{"raw":"pending.example.com"}`)
	if err != nil {
		t.Fatalf("AddCandidate: %v", err)
	}
	if err := s.Register("p1", id, nil); err == nil || !strings.Contains(err.Error(), "尚未评估") {
		t.Errorf("Register(pending): err = %v, want 尚未评估", err)
	}
	if err := s.Register("p1", 4242, nil); err == nil {
		t.Errorf("Register(unknown): want error")
	}
}

// TestCandidateShapesAndValidation pins the accepted raw shapes: endpoint
// with method, non-HTTP service, app under a service — and the rejections at
// add time (bad JSON, unknown kind, missing fields).
func TestCandidateShapesAndValidation(t *testing.T) {
	s := openStore(t)

	ep := mustCandidate(t, s, "p1", "probe", `{"kind":"endpoint","raw":"https://api.shapes.com/users/42","method":"post"}`)
	if err := s.Register("p1", ep, nil); err != nil {
		t.Fatalf("Register(endpoint): %v", err)
	}
	keys := searchKeys(t, s, "p1", `path=="/users/{id}"`)
	if len(keys) != 1 || !containsKey(keys, "endpoint/https://api.shapes.com/users/{id}|POST") {
		t.Errorf("endpoint candidate = %v", keys)
	}

	svc := mustCandidate(t, s, "p1", "probe", `{"kind":"service","ip":"203.0.113.9","port":22,"service_name":"SSH"}`)
	if err := s.Register("p1", svc, nil); err != nil {
		t.Fatalf("Register(service): %v", err)
	}
	keys = searchKeys(t, s, "p1", `service_type=="other"`)
	if len(keys) != 1 || !containsKey(keys, "service/|203.0.113.9|22|ssh") {
		t.Errorf("service candidate = %v", keys)
	}

	app := mustCandidate(t, s, "p1", "probe", `{"kind":"app","name":"MyApp","bundle_id":"com.example.myapp","service":"https://apps.shapes.com/"}`)
	if err := s.Register("p1", app, nil); err != nil {
		t.Fatalf("Register(app): %v", err)
	}
	keys = searchKeys(t, s, "p1", `bundle_id=="com.example.myapp"`)
	if len(keys) != 1 || !containsKey(keys, "app/bundle:com.example.myapp") {
		t.Errorf("app candidate = %v", keys)
	}
	if got := searchKeys(t, s, "p1", `app_name=="MyApp"`); len(got) != 1 {
		t.Errorf("app_name search = %v", got)
	}
	// the app's parent service chain landed too
	if got := searchKeys(t, s, "p1", `url=="https://apps.shapes.com"`); len(got) != 1 {
		t.Errorf("app parent service = %v", got)
	}

	for _, bad := range []string{
		`not json`,
		`{"kind":"weird","raw":"x.example.com"}`,
		`{"kind":"app","name":"","service":"https://x.com/"}`,
		`{"kind":"app","name":"X","service":""}`,
		`{"kind":"service","port":0,"service_name":"ssh"}`,
		`{"kind":"service","ip":"1.2.3.4","port":99999,"service_name":"ssh"}`,
		`{"kind":"service","ip":"1.2.3.4","port":22,"service_name":""}`,
		`{"raw":""}`,
	} {
		if _, err := s.AddCandidate("p1", "probe", bad); err == nil {
			t.Errorf("AddCandidate(%q): want error", bad)
		}
	}
	if _, err := s.AddCandidate("", "probe", `{"raw":"x.example.com"}`); err == nil {
		t.Errorf("AddCandidate(project 0): want error")
	}
}
