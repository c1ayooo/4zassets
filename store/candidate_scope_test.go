package store

import (
	"errors"
	"testing"
)

// 候选操作按项目限定：id 不在本项目（不存在，或属于别的项目）两种情况对外
// 不可区分，都是 ErrCandidateNotFound——执行者不能借错误差异探测别的项目的
// 候选。本项目里存在但状态不允许 → 各自的哨兵。
func TestCandidateOpsAreProjectScoped(t *testing.T) {
	s := openStore(t)
	id, err := s.AddCandidate("p1", "probe", `{"raw":"10.0.0.5"}`)
	if err != nil {
		t.Fatal(err)
	}

	// 别的项目的 id：三种操作一律 ErrCandidateNotFound。
	if err := s.RecordEvaluation("p2", id, 1, "r", false, "x"); !errors.Is(err, ErrCandidateNotFound) {
		t.Fatalf("cross-project evaluate = %v, want ErrCandidateNotFound", err)
	}
	if err := s.Register("p2", id, nil); !errors.Is(err, ErrCandidateNotFound) {
		t.Fatalf("cross-project register = %v, want ErrCandidateNotFound", err)
	}
	if err := s.Drop("p2", id); !errors.Is(err, ErrCandidateNotFound) {
		t.Fatalf("cross-project drop = %v, want ErrCandidateNotFound", err)
	}
	// 不存在的 id 同样 ErrCandidateNotFound。
	if err := s.RecordEvaluation("p1", 424242, 1, "r", false, "x"); !errors.Is(err, ErrCandidateNotFound) {
		t.Fatalf("missing id evaluate = %v, want ErrCandidateNotFound", err)
	}

	// 本项目：pending 上 Register 是状态不允许（尚未评估）。
	if err := s.Register("p1", id, nil); !errors.Is(err, ErrCandidateNotEvaluated) {
		t.Fatalf("register on pending = %v, want ErrCandidateNotEvaluated", err)
	}

	// 正常走完评估+登记，之后三种操作都是状态不允许（ErrCandidateSettled）。
	if err := s.RecordEvaluation("p1", id, 1, "r", false, "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.Register("p1", id, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Register("p1", id, nil); !errors.Is(err, ErrCandidateSettled) {
		t.Fatalf("re-register = %v, want ErrCandidateSettled", err)
	}
	if err := s.RecordEvaluation("p1", id, 2, "r2", false, "x"); !errors.Is(err, ErrCandidateSettled) {
		t.Fatalf("evaluate after register = %v, want ErrCandidateSettled", err)
	}
	if err := s.Drop("p1", id); !errors.Is(err, ErrCandidateSettled) {
		t.Fatalf("drop after register = %v, want ErrCandidateSettled", err)
	}
}

// Exists 是详情接口 404 的依据：库里有的返回 true，没有的返回 false 不是错误。
func TestAssetExists(t *testing.T) {
	s := openStore(t)
	id, err := s.Mirror(MirrorInput{
		Entity: mustClassify(t, "exists.example.com"),
		Source: SourceRef{ProjectID: "p1", FactID: "f-1", AssertVer: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := s.Exists(id)
	if err != nil || !ok {
		t.Fatalf("Exists(%d) = %v, %v; want true, nil", id, ok, err)
	}
	ok, err = s.Exists(987654)
	if err != nil || ok {
		t.Fatalf("Exists(missing) = %v, %v; want false, nil", ok, err)
	}
}

// Evidence 是结构化列表：原样存原样取；列里的旧格式空串读回空列表。
func TestMirrorEvidenceListRoundTrip(t *testing.T) {
	s := openStore(t)
	id, err := s.Mirror(MirrorInput{
		Entity:   mustClassify(t, "ev.example.com"),
		Source:   SourceRef{ProjectID: "p1", FactID: "f-ev", AssertVer: 1},
		Evidence: []string{".evidence/objects/aaa", ".evidence/objects/bbb"},
	})
	if err != nil {
		t.Fatal(err)
	}
	srcs, err := s.Sources(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcs) != 1 || len(srcs[0].Evidence) != 2 || srcs[0].Evidence[0] != ".evidence/objects/aaa" {
		t.Fatalf("evidence round-trip = %+v", srcs)
	}

	// 重镜像覆盖为新列表（不是追加）：最新断言的证据原样盖旧的。
	if _, err := s.Mirror(MirrorInput{
		Entity:   mustClassify(t, "ev.example.com"),
		Source:   SourceRef{ProjectID: "p1", FactID: "f-ev", AssertVer: 2},
		Evidence: []string{".evidence/objects/ccc"},
	}); err != nil {
		t.Fatal(err)
	}
	srcs, err = s.Sources(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(srcs[0].Evidence) != 1 || srcs[0].Evidence[0] != ".evidence/objects/ccc" {
		t.Fatalf("evidence overwrite = %+v", srcs[0].Evidence)
	}
}
