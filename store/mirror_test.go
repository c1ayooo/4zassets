package store

import (
	"strings"
	"testing"

	"github.com/c1ayooo/4zassets/model"
)

// TestMirrorBuildsParentChain pins the chain rule: mirroring a subdomain
// brings its root domain into the library with the parent link set, and the
// root shows up under Roots while the subdomain hangs under it.
func TestMirrorBuildsParentChain(t *testing.T) {
	s := openStore(t)
	subID := mustMirror(t, s, "sub.chaintest.com", "p1", "f1")

	roots, err := s.Roots()
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}
	if len(roots) != 1 || roots[0].Type != "root_domain" || roots[0].Key != "chaintest.com" {
		t.Fatalf("roots = %+v, want the root domain", roots)
	}
	kids, err := s.Children(roots[0].ID)
	if err != nil {
		t.Fatalf("Children: %v", err)
	}
	if len(kids) != 1 || kids[0].Type != "subdomain" || kids[0].Key != "sub.chaintest.com|" || kids[0].ID != subID {
		t.Fatalf("children = %+v, want the subdomain", kids)
	}
	if kids[0].ParentID != roots[0].ID {
		t.Errorf("subdomain parent = %d, want %d", kids[0].ParentID, roots[0].ID)
	}
}

// TestMirrorHTTPServiceChainAndEndpointChain pins the URL shapes: a bare URL
// becomes an HTTP service under its subdomain and root, and a URL with a
// path becomes an endpoint under that service.
func TestMirrorHTTPServiceChainAndEndpointChain(t *testing.T) {
	s := openStore(t)
	svcID := mustMirror(t, s, "https://api.svcchain.com/", "p1", "f1")
	res, err := s.Search("", "type==service", SearchOptions{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res.Items) != 1 || res.Items[0].ID != svcID || res.Items[0].Label != "https://api.svcchain.com" {
		t.Fatalf("service page = %+v", res.Items)
	}

	epID := mustMirror(t, s, "https://api.svcchain.com/users/123", "p1", "f2")
	kids, err := s.Children(svcID)
	if err != nil {
		t.Fatalf("Children(service): %v", err)
	}
	if len(kids) != 1 || kids[0].ID != epID || kids[0].Type != "endpoint" {
		t.Fatalf("endpoint not under the service: %+v", kids)
	}
	keys := searchKeys(t, s, "", `path=="/users/{id}"`)
	if len(keys) != 1 || !containsKey(keys, "endpoint/https://api.svcchain.com/users/{id}|GET") {
		t.Errorf("templated path search = %v", keys)
	}
}

// TestMirrorSameAssetTwoProjects pins multi-project mirroring: the same host
// mirrored by two projects is ONE asset carrying two sources and two
// memberships.
func TestMirrorSameAssetTwoProjects(t *testing.T) {
	s := openStore(t)
	id1 := mustMirror(t, s, "shared.example.com", "p1", "fact-p1")
	id2 := mustMirror(t, s, "shared.example.com", "p2", "fact-p2")
	if id1 != id2 {
		t.Fatalf("same asset split into %d and %d", id1, id2)
	}
	var sources, members int
	if err := s.db.QueryRow("SELECT count(*) FROM sources WHERE asset_id=?", id1).Scan(&sources); err != nil || sources != 2 {
		t.Errorf("sources = %d (%v), want 2", sources, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM members WHERE asset_id=?", id1).Scan(&members); err != nil || members != 2 {
		t.Errorf("members = %d (%v), want 2", members, err)
	}
	inP1 := searchKeys(t, s, "p1", "type==subdomain")
	inP2 := searchKeys(t, s, "p2", "type==subdomain")
	if !containsKey(inP1, "subdomain/shared.example.com|") || !containsKey(inP2, "subdomain/shared.example.com|") {
		t.Errorf("scoped search lost the shared asset: p1=%v p2=%v", inP1, inP2)
	}
}

// TestMirrorUpdatesAssertVersion pins the re-mirror rule: the same fact
// mirrored with a newer asserted version updates that one source row, and
// nothing else is added.
func TestMirrorUpdatesAssertVersion(t *testing.T) {
	s := openStore(t)
	id := mustMirror(t, s, "ver.example.com", "p1", "fact-9")
	if _, err := s.Mirror(MirrorInput{Entity: mustClassify(t, "ver.example.com"), Source: SourceRef{ProjectID: "p1", FactID: "fact-9", AssertVer: 7}, Evidence: []string{"newer"}}); err != nil {
		t.Fatalf("re-mirror: %v", err)
	}
	var ver int
	var evidence string
	if err := s.db.QueryRow("SELECT assert_ver, evidence FROM sources WHERE project_id='p1' AND fact_id='fact-9'").Scan(&ver, &evidence); err != nil {
		t.Fatalf("read source: %v", err)
	}
	// 列存 JSON 数组：重镜像的证据原样覆盖为最新断言的那份。
	if ver != 7 || evidence != `["newer"]` {
		t.Errorf("source = ver %d evidence %q, want 7/newer-as-json-array", ver, evidence)
	}
	var sources int
	if err := s.db.QueryRow("SELECT count(*) FROM sources WHERE asset_id=?", id).Scan(&sources); err != nil || sources != 1 {
		t.Errorf("sources = %d (%v), want 1", sources, err)
	}
}

// TestWithdrawSourceOnlyTouchesTheSource pins the withdrawal rule: one
// source flips to withdrawn, the asset and the sibling source stay.
func TestWithdrawSourceOnlyTouchesTheSource(t *testing.T) {
	s := openStore(t)
	id := mustMirror(t, s, "withdraw.example.com", "p1", "fact-a")
	mustMirror(t, s, "withdraw.example.com", "p2", "fact-b")
	if err := s.WithdrawSource("p1", "fact-a"); err != nil {
		t.Fatalf("WithdrawSource: %v", err)
	}
	var status string
	if err := s.db.QueryRow("SELECT status FROM sources WHERE project_id='p1' AND fact_id='fact-a'").Scan(&status); err != nil || status != "withdrawn" {
		t.Errorf("withdrawn source status = %q (%v)", status, err)
	}
	if err := s.db.QueryRow("SELECT status FROM sources WHERE project_id='p2' AND fact_id='fact-b'").Scan(&status); err != nil || status != "active" {
		t.Errorf("sibling source status = %q (%v)", status, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM assets WHERE id=?", id).Scan(&status); err != nil {
		t.Fatalf("asset row: %v", err)
	}
	// withdrawing again is idempotent: the row is already withdrawn and
	// SQLite reports the matched row, which is fine — the state is what matters
	if err := s.WithdrawSource("p1", "fact-a"); err != nil {
		t.Errorf("repeated withdrawal: %v", err)
	}
	if err := s.WithdrawSource("p9", "missing"); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Errorf("unknown source: err = %v, want 不存在", err)
	}
}

// TestMirrorRejectsBadInput pins that a rejection leaves the library
// untouched — no half-written chain. A raw string that cannot be classified
// fails in ClassifyRaw before the store is involved; Mirror itself rejects a
// nil entity, a zero entity, and a bad source reference.
func TestMirrorRejectsBadInput(t *testing.T) {
	s := openStore(t)
	mustMirror(t, s, "keep.example.com", "p1", "f1")
	if _, err := ClassifyRaw("a b.com", ""); err == nil {
		t.Errorf("ClassifyRaw(\"a b.com\"): want error")
	}
	if _, err := ClassifyRaw("", ""); err == nil {
		t.Errorf("ClassifyRaw(\"\"): want error")
	}
	cases := []struct {
		name string
		in   MirrorInput
	}{
		{"nil entity", MirrorInput{Source: SourceRef{ProjectID: "p1", FactID: "f2", AssertVer: 1}}},
		{"zero entity", MirrorInput{Entity: &model.RootDomain{}, Source: SourceRef{ProjectID: "p1", FactID: "f3", AssertVer: 1}}},
		{"empty project", MirrorInput{Entity: mustClassify(t, "ok.example.com"), Source: SourceRef{ProjectID: "", FactID: "f4", AssertVer: 1}}},
		{"empty fact", MirrorInput{Entity: mustClassify(t, "ok.example.com"), Source: SourceRef{ProjectID: "p1", FactID: "", AssertVer: 1}}},
		{"bad assert version", MirrorInput{Entity: mustClassify(t, "ok.example.com"), Source: SourceRef{ProjectID: "p1", FactID: "f5", AssertVer: 0}}},
	}
	for _, tc := range cases {
		if _, err := s.Mirror(tc.in); err == nil {
			t.Errorf("Mirror(%s): want error", tc.name)
		}
	}
	keys := searchKeys(t, s, "", "")
	if len(keys) != 2 { // keep.example.com + its root
		t.Errorf("failed mirrors left rows behind: %v", keys)
	}
}

// TestMirrorAcceptsConstructedEntity pins the new entry shape: a caller that
// constructs a non-HTTP service with the model constructors mirrors it like
// any other entity — chain, source and membership all land.
func TestMirrorAcceptsConstructedEntity(t *testing.T) {
	s := openStore(t)
	svc, err := model.NewOtherService("ssh.example.com", "", 22, "ssh")
	if err != nil {
		t.Fatalf("NewOtherService: %v", err)
	}
	id, err := s.Mirror(MirrorInput{Entity: svc, Source: SourceRef{ProjectID: "p1", FactID: "f-svc", AssertVer: 1}, Evidence: []string{"ev-svc"}})
	if err != nil {
		t.Fatalf("Mirror(OtherService): %v", err)
	}
	keys := searchKeys(t, s, "p1", `service_type=="other"`)
	if len(keys) != 1 || !containsKey(keys, "service/ssh.example.com||22|ssh") {
		t.Fatalf("mirrored service = %v", keys)
	}
	if roots, _ := s.Roots(); len(roots) != 1 || roots[0].Key != "example.com" {
		t.Errorf("chain root = %+v, want example.com", roots)
	}
	var status string
	if err := s.db.QueryRow("SELECT status FROM sources WHERE asset_id=? AND fact_id='f-svc'", id).Scan(&status); err != nil || status != "active" {
		t.Errorf("source row = %q (%v)", status, err)
	}
	var members int
	if err := s.db.QueryRow(`SELECT count(*) FROM members WHERE project_id='p1' AND asset_id IN
		(SELECT id FROM assets WHERE key IN ('ssh.example.com||22|ssh','ssh.example.com|','example.com'))`).Scan(&members); err != nil || members != 3 {
		t.Errorf("chain members = %d (%v), want service, subdomain and root", members, err)
	}
}

// TestMirrorZeroEntityMessageNamesTheConstructor pins the zero-entity case's
// message so a caller passing a struct literal instead of a constructor
// result learns why it failed.
func TestMirrorZeroEntityMessageNamesTheConstructor(t *testing.T) {
	s := openStore(t)
	_, err := s.Mirror(MirrorInput{Entity: &model.Subdomain{}, Source: SourceRef{ProjectID: "p1", FactID: "f1", AssertVer: 1}})
	if err == nil || !strings.Contains(err.Error(), "构造函数") {
		t.Errorf("zero entity error = %v, want a message pointing at the model constructors", err)
	}
}
