package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/c1ayooo/4zassets/query"
)

// seedSearchLibrary loads one asset per shape so every query field has data
// to answer with, all under project 1.
func seedSearchLibrary(t *testing.T, s *Store) {
	t.Helper()
	mustMirror(t, s, "sub.example.com", "p1", "f-sub")
	mustMirror(t, s, "10.0.0.1", "p1", "f-ip")
	mustMirror(t, s, "https://svc.example.com:8443/", "p1", "f-svc")
	mustMirror(t, s, "https://svc.example.com:8443/login", "p1", "f-ep")
	app := mustCandidate(t, s, "p1", "probe", `{"kind":"app","name":"MyApp","bundle_id":"com.example.myapp","service":"https://svc.example.com:8443/"}`)
	if err := s.Register("p1", app, nil); err != nil {
		t.Fatalf("Register(app): %v", err)
	}
	svc := mustCandidate(t, s, "p1", "probe", `{"kind":"service","ip":"203.0.113.9","port":22,"service_name":"SSH"}`)
	if err := s.Register("p1", svc, nil); err != nil {
		t.Fatalf("Register(service): %v", err)
	}
	sub := mustCandidate(t, s, "p1", "probe", `{"kind":"subdomain","domain":"dns.example.com","record_type":"A","record_value":["1.2.3.4"]}`)
	if err := s.Register("p1", sub, nil); err != nil {
		t.Fatalf("Register(subdomain): %v", err)
	}
}

// TestSearchEveryFieldHitsAndMisses pins the executor's field mapping: every
// catalog field answers with at least one hit and one miss, so no field can
// silently match nothing.
func TestSearchEveryFieldHitsAndMisses(t *testing.T) {
	s := openStore(t)
	seedSearchLibrary(t, s)
	tests := []struct {
		expr     string
		hitKey   string
		missExpr string
	}{
		{"type==ip", "ip/10.0.0.1", "type==ip AND type==app"},
		{"domain==sub.example.com", "subdomain/sub.example.com|", "domain==nope.example.com"},
		{"root_domain==example.com", "subdomain/sub.example.com|", "root_domain==nope.com"},
		{"url==https://svc.example.com:8443", "service/https|svc.example.com|8443", "url==https://nope.example.com"},
		{"service_type==http", "service/https|svc.example.com|8443", "service_type==grpc"},
		{"service_type==other", "service/|203.0.113.9|22|ssh", "service_type==grpc"},
		{"method==GET", "endpoint/https://svc.example.com:8443/login|GET", "method==DELETE"},
		{`path=="/login"`, "endpoint/https://svc.example.com:8443/login|GET", `path=="/nope"`},
		{"app_name==MyApp", "app/bundle:com.example.myapp", "app_name==NopeApp"},
		{"bundle_id==com.example.myapp", "app/bundle:com.example.myapp", "bundle_id==com.nope"},
		{"record_type==A", "subdomain/dns.example.com|A", "record_type==MX"},
		{"port==8443", "service/https|svc.example.com|8443", "port==9999"},
	}
	for _, tc := range tests {
		hits := searchKeys(t, s, "", tc.expr)
		if !containsKey(hits, tc.hitKey) {
			t.Errorf("Search(%q): hits = %v, want %q", tc.expr, hits, tc.hitKey)
		}
		miss := searchKeys(t, s, "", tc.missExpr)
		if len(miss) != 0 {
			t.Errorf("Search(%q): want no rows, got %v", tc.missExpr, miss)
		}
	}
	// project: exact membership whatever the operator looks like
	if hits := searchKeys(t, s, "", "project=p1"); len(hits) == 0 {
		t.Errorf("Search(project=1): no rows")
	}
	if miss := searchKeys(t, s, "", "project=p42"); len(miss) != 0 {
		t.Errorf("Search(project=42) = %v, want empty", miss)
	}
	// bare text searches labels and attrs
	if hits := searchKeys(t, s, "", "svc.example"); len(hits) < 2 {
		t.Errorf("bare svc.example = %v, want service and endpoint at least", hits)
	}
	if miss := searchKeys(t, s, "", "zzzz-nothing"); len(miss) != 0 {
		t.Errorf("bare zzzz-nothing = %v, want empty", miss)
	}
	// numeric comparisons
	if got := searchKeys(t, s, "", "port>8000"); len(got) != 1 {
		t.Errorf("port>8000 = %v", got)
	}
}

// TestSearchOperatorsAndComposition pins operator semantics: fuzzy LIKE,
// exact match, exclusion, AND/OR nesting.
func TestSearchOperatorsAndComposition(t *testing.T) {
	s := openStore(t)
	seedSearchLibrary(t, s)
	if got := searchKeys(t, s, "", "domain=sub.example"); len(got) != 1 {
		t.Errorf("fuzzy domain=sub.example = %v", got)
	}
	if got := searchKeys(t, s, "", "domain!=sub.example"); len(got) < 3 {
		t.Errorf("domain!=sub.example = %v, want the rest", got)
	}
	// three IPs: the mirrored 10.0.0.1 plus the ssh service's chain IP, and one app
	if got := searchKeys(t, s, "", "type==ip OR type==app"); len(got) != 3 {
		t.Errorf("type==ip OR type==app = %v, want three", got)
	}
	if got := searchKeys(t, s, "", "type==subdomain AND domain=dns"); len(got) != 1 {
		t.Errorf("AND composition = %v", got)
	}
	if got := searchKeys(t, s, "", "(type==service OR type==ip) AND port<100"); len(got) != 1 || !containsKey(got, "service/|203.0.113.9|22|ssh") {
		t.Errorf("parenthesized composition = %v, want the ssh service", got)
	}
}

// TestSearchScopedByProject pins the scope rule: a non-zero projectID
// restricts to that project's membership, zero searches everything.
func TestSearchScopedByProject(t *testing.T) {
	s := openStore(t)
	mustMirror(t, s, "one.example.com", "p1", "f1")
	mustMirror(t, s, "two.other.org", "p2", "f2")
	in1 := searchKeys(t, s, "p1", "")
	inAll := searchKeys(t, s, "", "")
	if containsKey(in1, "subdomain/two.other.org|") || containsKey(in1, "root_domain/other.org") {
		t.Errorf("project 1 leaked project 2 rows: %v", in1)
	}
	if !containsKey(inAll, "subdomain/two.other.org|") {
		t.Errorf("unscoped search lost project 2: %v", inAll)
	}
	// Search validates before executing: a bad value is an error, not silence
	if _, err := s.Search("", "port=abc", SearchOptions{}); err == nil {
		t.Errorf("Search(port=abc): want validation error")
	}
}

// TestSearchPagination pins the cursor walk: limit-sized pages cover every
// asset exactly once, the cursor closes at the end, and a malformed cursor
// is an error.
func TestSearchPagination(t *testing.T) {
	s := openStore(t)
	const n = 25
	for i := 0; i < n; i++ {
		mustMirror(t, s, fmt.Sprintf("paging%02d.pageexample.com", i), "p1", fmt.Sprintf("f%02d", i))
	}
	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		res, err := s.Search("", "type==subdomain", SearchOptions{Limit: 10, Cursor: cursor})
		if err != nil {
			t.Fatalf("Search(page %d): %v", pages, err)
		}
		pages++
		for _, a := range res.Items {
			if seen[a.Key] {
				t.Fatalf("asset %q returned twice", a.Key)
			}
			seen[a.Key] = true
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}
	if len(seen) != n {
		t.Errorf("walked %d assets, want %d", len(seen), n)
	}
	if _, err := s.Search("", "", SearchOptions{Cursor: "!!not-a-cursor!!"}); err == nil {
		t.Errorf("bad cursor: want error")
	}
}

// 坏游标是操作员可控的输入（翻页令牌被改或过期），与「查询写错了」同一类
// （assets-s4 条 2）：命中 ErrInvalidQuery 让外壳答 400 带原文，不再落到 500。
func TestCorruptCursorIsInvalidQuery(t *testing.T) {
	s := openStore(t)
	for i := 0; i < 12; i++ {
		mustMirror(t, s, fmt.Sprintf("cursor%02d.pageexample.com", i), "p1", fmt.Sprintf("f%02d", i))
	}
	res, err := s.Search("", "type==subdomain", SearchOptions{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if res.NextCursor == "" {
		t.Fatal("fixture produced no cursor")
	}
	for _, broken := range []string{"!!not-base64!!", "aWQ6eG1s", "id:-3", res.NextCursor[:len(res.NextCursor)-2] + "xx"} {
		_, err := s.Search("", "type==subdomain", SearchOptions{Limit: 10, Cursor: broken})
		if err == nil {
			t.Fatalf("cursor %q accepted", broken)
		}
		if !errors.Is(err, query.ErrInvalidQuery) {
			t.Fatalf("cursor %q = %v, want ErrInvalidQuery", broken, err)
		}
		if !strings.Contains(err.Error(), "游标无法解析") {
			t.Fatalf("cursor %q text lost the reason: %q", broken, err.Error())
		}
	}
	// 好游标照常翻页：分型不许波及合法路径。
	if _, err := s.Search("", "type==subdomain", SearchOptions{Limit: 10, Cursor: res.NextCursor}); err != nil {
		t.Fatalf("valid cursor broke: %v", err)
	}
}
