package store

// 存储内部失败的类别（assets-s4 条 1）：磁盘/数据库故障是 ErrStorage，不是
// 业务结果——外壳据此答 500，而不是把故障读成「候选不存在」（404）或「状
// 冲突」（409/400）。注入方式是关库：Begin/Commit 与每条语句都会失败。三个
// 业务哨兵互不命中、也不命中 ErrStorage，业务分型测试原样通过。
import (
	"errors"
	"testing"
)

func TestStorageFailuresAreSentinelTyped(t *testing.T) {
	s, err := Open(t.TempDir() + "/assets.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCandidate("p1", "probe", `{"raw":"storage.example.com"}`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := s.AddCandidate("p1", "probe", `{"raw":"again.example.com"}`); !errors.Is(err, ErrStorage) {
		t.Fatalf("AddCandidate = %v, want ErrStorage", err)
	}
	if err := s.RecordEvaluation("p1", 1, 1, "", false, "worker"); !errors.Is(err, ErrStorage) {
		t.Fatalf("RecordEvaluation = %v, want ErrStorage", err)
	}
	if err := s.Register("p1", 1, nil); !errors.Is(err, ErrStorage) {
		t.Fatalf("Register = %v, want ErrStorage", err)
	}
	if err := s.Drop("p1", 1); !errors.Is(err, ErrStorage) {
		t.Fatalf("Drop = %v, want ErrStorage", err)
	}
	if _, err := s.ListCandidates("p1", ""); !errors.Is(err, ErrStorage) {
		t.Fatalf("ListCandidates = %v, want ErrStorage", err)
	}

	// 存储哨兵与三个业务哨兵互不命中：分型测试的既有断言不许被波及。
	for _, business := range []error{ErrCandidateNotFound, ErrCandidateNotEvaluated, ErrCandidateSettled} {
		if errors.Is(ErrStorage, business) || errors.Is(business, ErrStorage) {
			t.Fatalf("storage sentinel cross-matches %v", business)
		}
	}
}
