package store

import (
	"strings"
	"testing"

	"github.com/c1ayooo/4zassets/model"
)

// TestCoverageThreeStates pins the coverage accounting: an asset with an
// active host/service source is tested, membership without one is untested
// (a mirror then withdrawn lands here, and so does the chain's root domain —
// it carries no source of its own), and assets outside the membership are
// outside.
func TestCoverageThreeStates(t *testing.T) {
	s := openStore(t)
	mustMirror(t, s, "tested.example.com", "p1", "f-tested")
	mustMirror(t, s, "untested.example.com", "p1", "f-drop")
	if err := s.WithdrawSource("p1", "f-drop"); err != nil {
		t.Fatalf("WithdrawSource: %v", err)
	}
	mustMirror(t, s, "outside.example.com", "p2", "f-other")

	// assets: the shared root example.com (member of p1, no own source →
	// untested), sub tested.example.com (tested), sub untested.example.com
	// (untested); sub outside.example.com is a member of p2 only — counted,
	// but NOT listed, because the listing covers members of the project in
	// question only.
	cov, err := s.Coverage("p1")
	if err != nil {
		t.Fatalf("Coverage: %v", err)
	}
	if cov.Tested != 1 || cov.Untested != 2 || cov.Outside != 1 {
		t.Fatalf("counts = tested %d untested %d outside %d, want 1/2/1", cov.Tested, cov.Untested, cov.Outside)
	}
	if len(cov.Assets) != 3 {
		t.Fatalf("listing holds %d entries, want only the three members (outside assets are counted, not listed)", len(cov.Assets))
	}
	states := map[int64]CoverageState{}
	for _, ac := range cov.Assets {
		states[ac.AssetID] = ac.State
	}
	checkState := func(expr string, want CoverageState, listed bool) {
		t.Helper()
		res, err := s.Search("", expr, SearchOptions{})
		if err != nil || len(res.Items) != 1 {
			t.Fatalf("Search(%q) = %v, %v; want exactly one asset", expr, res.Items, err)
		}
		got, ok := states[res.Items[0].ID]
		if listed && (!ok || got != want) {
			t.Errorf("asset %s state = %q (listed=%v), want %q", expr, got, ok, want)
		}
		if !listed && ok {
			t.Errorf("asset %s appears in the listing, want outside assets omitted", expr)
		}
	}
	checkState("domain==tested.example.com", CoverageTested, true)
	checkState("domain==untested.example.com", CoverageUntested, true)
	checkState("domain==outside.example.com", CoverageOutside, false)

	if _, err := s.Coverage(""); err == nil {
		t.Errorf("Coverage(\"\"): want error (project required)")
	}
}

// TestCoverageSearchField pins coverage as a query field inside a project
// scope: tested and untested match their own assets (plus the chain's root,
// which has no source of its own), outside matches nothing inside the scope.
func TestCoverageSearchField(t *testing.T) {
	s := openStore(t)
	mustMirror(t, s, "cov-tested.example.com", "p1", "f1")
	mustMirror(t, s, "cov-untested.example.com", "p1", "f2")
	if err := s.WithdrawSource("p1", "f2"); err != nil {
		t.Fatalf("WithdrawSource: %v", err)
	}

	if got := searchKeys(t, s, "p1", "coverage==tested"); len(got) != 1 || !containsKey(got, "subdomain/cov-tested.example.com|") {
		t.Errorf("coverage==tested = %v", got)
	}
	if got := searchKeys(t, s, "p1", "coverage==untested"); len(got) != 2 ||
		!containsKey(got, "subdomain/cov-untested.example.com|") ||
		!containsKey(got, "root_domain/example.com") {
		t.Errorf("coverage==untested = %v, want the withdrawn subdomain plus its unsourced root", got)
	}
	if got := searchKeys(t, s, "p1", "coverage==outside"); len(got) != 0 {
		t.Errorf("coverage==outside in scope = %v, want empty", got)
	}
	// whole-library mode: membership means ANY project, so the project-2
	// asset is not outside; in fact every write path registers membership,
	// so the unscoped outside set stays empty by construction
	mustMirror(t, s, "other.example.com", "p2", "f3")
	if got := searchKeys(t, s, "", "coverage==outside"); len(got) != 0 {
		t.Errorf("coverage==outside unscoped = %v, want empty (every asset has membership)", got)
	}
	if got := searchKeys(t, s, "p2", "coverage==tested"); len(got) != 1 || !containsKey(got, "subdomain/other.example.com|") {
		t.Errorf("coverage==tested in project 2 = %v", got)
	}
	// the negation flips the verdict
	if got := searchKeys(t, s, "p1", "coverage!=tested"); len(got) != 2 ||
		!containsKey(got, "subdomain/cov-untested.example.com|") ||
		!containsKey(got, "root_domain/example.com") {
		t.Errorf("coverage!=tested = %v", got)
	}
}

// TestCoverageTestedFollowsProjectSources pins rule (a): the same asset in
// two projects has two different verdicts — the active source counts only
// for the project that produced it.
func TestCoverageTestedFollowsProjectSources(t *testing.T) {
	s := openStore(t)
	mustMirror(t, s, "shared.example.com", "p1", "f-p1")
	mustMirror(t, s, "shared.example.com", "p2", "f-p2")
	if err := s.WithdrawSource("p2", "f-p2"); err != nil {
		t.Fatalf("WithdrawSource: %v", err)
	}
	inP1, err := s.Coverage("p1")
	if err != nil {
		t.Fatalf("Coverage(p1): %v", err)
	}
	inP2, err := s.Coverage("p2")
	if err != nil {
		t.Fatalf("Coverage(p2): %v", err)
	}
	state := func(cov Coverage, key string) CoverageState {
		t.Helper()
		for _, ac := range cov.Assets {
			if ac.AssetID == assetIDByKey(t, s, key) {
				return ac.State
			}
		}
		t.Fatalf("asset %q not listed", key)
		return ""
	}
	if got := state(inP1, "subdomain/shared.example.com|"); got != CoverageTested {
		t.Errorf("p1 sees the shared subdomain as %q, want tested", got)
	}
	if got := state(inP2, "subdomain/shared.example.com|"); got != CoverageUntested {
		t.Errorf("p2 sees the same subdomain as %q, want untested (its own source was withdrawn)", got)
	}
}

// assetIDByKey takes a "type/key" pair as the listings spell them.
func assetIDByKey(t *testing.T, s *Store, pair string) int64 {
	t.Helper()
	typ, key, _ := strings.Cut(pair, "/")
	var id int64
	if err := s.db.QueryRow("SELECT id FROM assets WHERE type=? AND key=?", typ, key).Scan(&id); err != nil {
		t.Fatalf("asset %q: %v", pair, err)
	}
	return id
}

// TestCoverageHostTestedViaDirectService pins rule (b): a host is tested
// when a service hanging DIRECTLY under it carries an active source. The
// service behind https://svc.hostcover.com/ hangs under the subdomain
// svc.hostcover.com, not under the root — so the root is not tested by it
// (a root is never tested through a subdomain, nor through a subdomain's
// service). A service constructed with a bare registrable domain does hang
// directly under the root, and then the root is tested.
func TestCoverageHostTestedViaDirectService(t *testing.T) {
	s := openStore(t)
	mustMirror(t, s, "https://svc.hostcover.com/", "p1", "f-svc")
	mustMirror(t, s, "sub.cover.com", "p1", "f-sub")
	direct, err := model.NewOtherService("cover.com", "", 22, "ssh")
	if err != nil {
		t.Fatalf("NewOtherService: %v", err)
	}
	if _, err := s.Mirror(MirrorInput{Entity: direct, Source: SourceRef{ProjectID: "p1", FactID: "f-ssh", AssertVer: 1}, Evidence: []string{"ev-ssh"}}); err != nil {
		t.Fatalf("Mirror(direct ssh): %v", err)
	}
	cov, err := s.Coverage("p1")
	if err != nil {
		t.Fatalf("Coverage: %v", err)
	}
	states := map[int64]CoverageState{}
	for _, ac := range cov.Assets {
		states[ac.AssetID] = ac.State
	}
	check := func(key string, want CoverageState) {
		t.Helper()
		if got := states[assetIDByKey(t, s, key)]; got != want {
			t.Errorf("asset %q = %q, want %q", key, got, want)
		}
	}
	check("service/https|svc.hostcover.com|443", CoverageTested)
	check("subdomain/svc.hostcover.com|", CoverageTested) // the service hangs directly under it
	check("root_domain/hostcover.com", CoverageUntested)  // its only direct child is a subdomain, not a service
	check("service/cover.com||22|ssh", CoverageTested)    // carries its own source
	check("root_domain/cover.com", CoverageTested)        // the ssh service hangs directly under it
	check("subdomain/sub.cover.com|", CoverageTested)     // own source
}

// TestCoverageEndpointAndAppViaOwningService pins rule (c): endpoints and
// apps reach tested through their owning service, even without a source of
// their own.
func TestCoverageEndpointAndAppViaOwningService(t *testing.T) {
	s := openStore(t)
	mustMirror(t, s, "https://api.ownsvc.com/", "p1", "f-svc")
	ep := mustMirror(t, s, "https://api.ownsvc.com/users/1", "p1", "f-ep")
	app := mustCandidate(t, s, "p1", "probe", `{"kind":"app","name":"OwnApp","service":"https://api.ownsvc.com/"}`)
	if err := s.Register("p1", app, nil); err != nil {
		t.Fatalf("Register(app): %v", err)
	}
	// the endpoint carries its own source too — rule (a) applies to it as to
	// any asset; pin that explicitly, then withdraw it and watch rule (c)
	// keep it tested through the service.
	if err := s.WithdrawSource("p1", "f-ep"); err != nil {
		t.Fatalf("WithdrawSource: %v", err)
	}
	cov, err := s.Coverage("p1")
	if err != nil {
		t.Fatalf("Coverage: %v", err)
	}
	states := map[int64]CoverageState{}
	for _, ac := range cov.Assets {
		states[ac.AssetID] = ac.State
	}
	if got := states[ep]; got != CoverageTested {
		t.Errorf("endpoint = %q, want tested through its owning service", got)
	}
	check := func(key string, want CoverageState) {
		t.Helper()
		if got := states[assetIDByKey(t, s, key)]; got != want {
			t.Errorf("asset %q = %q, want %q", key, got, want)
		}
	}
	check("service/https|api.ownsvc.com|443", CoverageTested)
	check("subdomain/api.ownsvc.com|", CoverageTested)
	check("root_domain/ownsvc.com", CoverageUntested) // the service hangs under the subdomain, not under the root
	check("app/name:OwnApp", CoverageTested)

	// the owning service's source withdraws: the whole downstream flips to
	// untested — service, sub, root, endpoint, app
	if err := s.WithdrawSource("p1", "f-svc"); err != nil {
		t.Fatalf("WithdrawSource(service): %v", err)
	}
	cov, err = s.Coverage("p1")
	if err != nil {
		t.Fatalf("Coverage(after): %v", err)
	}
	for _, ac := range cov.Assets {
		if ac.State != CoverageUntested {
			t.Errorf("asset %d = %q after the service source withdrew, want untested", ac.AssetID, ac.State)
		}
	}
	if cov.Tested != 0 {
		t.Errorf("tested count = %d after withdrawal, want 0", cov.Tested)
	}
}

// TestCoverageQueryMatchesCoverage pins the single source of truth: the
// query executor's coverage field and the Coverage() accounting must agree
// on the same library, asset for asset.
func TestCoverageQueryMatchesCoverage(t *testing.T) {
	s := openStore(t)
	mustMirror(t, s, "https://svc.qcheck.com/", "p1", "f1")
	mustMirror(t, s, "https://api.qcheck.com/users/2", "p1", "f2")
	mustMirror(t, s, "plain.qcheck.com", "p1", "f3")
	if err := s.WithdrawSource("p1", "f3"); err != nil {
		t.Fatalf("WithdrawSource: %v", err)
	}
	cov, err := s.Coverage("p1")
	if err != nil {
		t.Fatalf("Coverage: %v", err)
	}
	stateOf := map[int64]CoverageState{}
	for _, ac := range cov.Assets {
		stateOf[ac.AssetID] = ac.State
	}
	for _, state := range []CoverageState{CoverageTested, CoverageUntested} {
		queried := map[int64]bool{}
		res, err := s.Search("p1", "coverage=="+string(state), SearchOptions{})
		if err != nil {
			t.Fatalf("Search(coverage==%s): %v", state, err)
		}
		for _, a := range res.Items {
			queried[a.ID] = true
		}
		for _, ac := range cov.Assets {
			if (ac.State == state) != queried[ac.AssetID] {
				t.Errorf("asset %d: Coverage says %q, query says in %s set = %v", ac.AssetID, ac.State, state, queried[ac.AssetID])
			}
		}
	}
}
