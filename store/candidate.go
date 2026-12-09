package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/c1ayooo/4zassets/model"
)

// 候选操作的哨兵错误。NotFound 刻意把「id 不存在」与「id 属于别的项目」合成
// 一种：两种对外不可区分，执行者不能借错误差异探测别的项目的候选。
var (
	ErrCandidateNotFound     = errors.New("候选不存在")
	ErrCandidateSettled      = errors.New("候选已登记或已放弃")
	ErrCandidateNotEvaluated = errors.New("候选尚未评估")
)

// CandidateStatus is the candidate's lifecycle state: raw input waits for
// evaluation, an evaluated candidate can be registered as an asset or
// dropped, registration ends the lifecycle.
type CandidateStatus string

const (
	CandidatePending    CandidateStatus = "pending"
	CandidateEvaluated  CandidateStatus = "evaluated"
	CandidateRegistered CandidateStatus = "registered"
	CandidateDropped    CandidateStatus = "dropped"
)

// Candidate is the read-side view of one candidate.
type Candidate struct {
	ID          int64
	ProjectID   string
	Origin      string // where the candidate came from, kept verbatim
	Raw         string // the original input, kept verbatim
	Status      CandidateStatus
	Priority    int64
	Reason      string
	Enqueued    bool
	Evaluator   string
	EvaluatedAt time.Time // zero until evaluated
	// ReviewHits are the structured scope/red-line hits awaiting the
	// operator's confirmation; non-empty means the candidate cannot be
	// registered without that confirmation. Cleared by a successful
	// registration or a drop.
	ReviewHits []ReviewHit
}

// AddCandidate stores one raw candidate input. The raw value must be a JSON
// object (see candidateInput for the accepted shapes) so Register can later
// normalize it deterministically; validity is checked here so a candidate
// that could never be registered does not enter the pool.
func (s *Store) AddCandidate(projectID string, origin, raw string) (int64, error) {
	if strings.TrimSpace(projectID) == "" {
		return 0, fmt.Errorf("projectID 为空：候选登记需要一个项目编号（如 p1）")
	}
	if _, err := parseCandidateInput(raw); err != nil {
		return 0, err
	}
	var id int64
	err := s.withTx(func(tx *sql.Tx) error {
		err := tx.QueryRow(`INSERT INTO candidates(project_id,origin,raw,status) VALUES(?,?,?,'pending') RETURNING id`,
			projectID, origin, raw).Scan(&id)
		if err != nil {
			return storageErr(err, "写入候选失败（project %q）", projectID)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// ListCandidates returns the candidates of one project, optionally filtered
// by status ("" means all), oldest first.
func (s *Store) ListCandidates(projectID string, status CandidateStatus) ([]Candidate, error) {
	q := `SELECT id, project_id, origin, raw, status, COALESCE(priority,0), reason, COALESCE(enqueued,0), evaluator, evaluated_at, review_hits
		FROM candidates WHERE project_id = ?`
	args := []any{projectID}
	if status != "" {
		q += " AND status = ?"
		args = append(args, string(status))
	}
	q += " ORDER BY id"
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, storageErr(err, "")
	}
	defer rows.Close()
	var out []Candidate
	for rows.Next() {
		var c Candidate
		var st, evaluatedAt, reviewHits string
		var enqueued int64
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Origin, &c.Raw, &st, &c.Priority, &c.Reason, &enqueued, &c.Evaluator, &evaluatedAt, &reviewHits); err != nil {
			return nil, storageErr(err, "")
		}
		if c.ReviewHits, err = decodeReviewHits(reviewHits); err != nil {
			return nil, storageErr(err, "")
		}
		c.Status = CandidateStatus(st)
		c.Enqueued = enqueued != 0
		if evaluatedAt != "" {
			t, err := time.Parse(time.RFC3339, evaluatedAt)
			if err != nil {
				return nil, storageErr(err, "候选 %d 的 evaluated_at 不是合法时间", c.ID)
			}
			c.EvaluatedAt = t
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, storageErr(err, "")
	}
	return out, nil
}

// RecordEvaluation records one evaluation result. A pending or evaluated
// candidate of this project can be (re-)evaluated; registered and dropped
// candidates answer ErrCandidateSettled, an id outside the project (or a
// missing one) answers ErrCandidateNotFound — the two are indistinguishable
// to a caller that only knows its own project.
func (s *Store) RecordEvaluation(projectID string, candidateID int64, priority int64, reason string, enqueued bool, evaluator string) error {
	return s.withTx(func(tx *sql.Tx) error {
		var status string
		err := tx.QueryRow(`SELECT status FROM candidates WHERE id=? AND project_id=?`, candidateID, projectID).Scan(&status)
		if err == sql.ErrNoRows {
			return fmt.Errorf("%w: %d", ErrCandidateNotFound, candidateID)
		}
		if err != nil {
			return storageErr(err, "记录评估失败（候选 %d）", candidateID)
		}
		if status == string(CandidateRegistered) || status == string(CandidateDropped) {
			return fmt.Errorf("%w: %d 已是 %s", ErrCandidateSettled, candidateID, status)
		}
		res, err := tx.Exec(`UPDATE candidates SET status='evaluated', priority=?, reason=?, enqueued=?, evaluator=?, evaluated_at=?
			WHERE id=? AND project_id=? AND status IN ('pending','evaluated')`,
			priority, reason, enqueued, evaluator, formatTime(nowUTC()), candidateID, projectID)
		if err != nil {
			return storageErr(err, "记录评估失败（候选 %d）", candidateID)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return storageErr(err, "")
		}
		if n == 0 {
			// 并发变化：评估读到的状态在更新前被改走，整笔不落。
			return fmt.Errorf("%w: %d 状态已变化", ErrCandidateSettled, candidateID)
		}
		return nil
	})
}

// Register normalizes the candidate's raw input into an entity, checks the
// whole parent chain through admit (nil admit skips the review — projects
// without configured scoping), then upserts the chain as assets and writes
// the membership in one transaction. An admit rejection or a normalization
// failure writes nothing.
func (s *Store) Register(projectID string, candidateID int64, admit func(model.Entity) error) error {
	var raw string
	var status string
	err := s.withTx(func(tx *sql.Tx) error {
		return tx.QueryRow(`SELECT raw, status FROM candidates WHERE id=? AND project_id=?`, candidateID, projectID).Scan(&raw, &status)
	})
	if err == sql.ErrNoRows {
		return fmt.Errorf("%w: %d", ErrCandidateNotFound, candidateID)
	}
	if err != nil {
		return storageErr(err, "")
	}
	if status != string(CandidateEvaluated) {
		if status == string(CandidatePending) {
			return fmt.Errorf("%w: %d", ErrCandidateNotEvaluated, candidateID)
		}
		return fmt.Errorf("%w: %d 已是 %s", ErrCandidateSettled, candidateID, status)
	}
	in, err := parseCandidateInput(raw)
	if err != nil {
		return err
	}
	entity, err := entityOfCandidate(in)
	if err != nil {
		return err
	}
	chain := flattenEntityChain(entity)
	if admit != nil {
		for _, row := range chain { // parents first: admit the root before the leaf
			if err := admit(row.entity); err != nil {
				// %w keeps the caller's sentinel errors intact: the shell
				// distinguishes a block (403) from a pending review (202)
				// with errors.Is on the wrapped value.
				return fmt.Errorf("范围复核拒绝（%s %s）：%w", row.entity.Type(), row.entity.Key(), err)
			}
		}
	}
	now := nowUTC()
	return s.withTx(func(tx *sql.Tx) error {
		_, ids, err := writeAssetChain(tx, entity, now)
		if err != nil {
			return storageErr(err, "")
		}
		if err := writeMembers(tx, projectID, ids, ViaCandidate); err != nil {
			return storageErr(err, "")
		}
		res, err := tx.Exec(`UPDATE candidates SET status='registered', review_hits='[]'
			WHERE id=? AND project_id=? AND status='evaluated'`, candidateID, projectID)
		if err != nil {
			return storageErr(err, "登记候选 %d 失败", candidateID)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return storageErr(err, "")
		}
		if n == 0 {
			// 并发变化：首查读到的已评估在更新前被改走，整笔不落。
			return fmt.Errorf("%w: %d 状态已变化", ErrCandidateSettled, candidateID)
		}
		return nil
	})
}

// candidateInput is the accepted JSON shape of a candidate's raw input:
//
//	{"raw": "…"}                                    — auto-classified host, service or endpoint URL
//	{"kind": "endpoint", "raw": "…", "method": "GET"} — endpoint with an explicit method
//	{"kind": "service", "domain": "…", "ip": "…", "port": 22, "service_name": "ssh"} — non-HTTP service
//	{"kind": "subdomain", "domain": "…", "record_type": "A", "record_value": ["…"]} — subdomain with DNS records
//	{"kind": "app", "name": "…", "bundle_id": "…", "service": "…"} — app under an HTTP service
type candidateInput struct {
	Kind        string   `json:"kind"`
	Raw         string   `json:"raw"`
	Method      string   `json:"method"`
	Domain      string   `json:"domain"`
	IP          string   `json:"ip"`
	Port        int      `json:"port"`
	ServiceName string   `json:"service_name"`
	RecordType  string   `json:"record_type"`
	RecordValue []string `json:"record_value"`
	Name        string   `json:"name"`
	BundleID    string   `json:"bundle_id"`
	Service     string   `json:"service"`
}

func parseCandidateInput(raw string) (candidateInput, error) {
	var in candidateInput
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		return in, fmt.Errorf("候选 raw 不是合法 JSON：%v", err)
	}
	switch in.Kind {
	case "", "endpoint", "service", "subdomain", "app":
	default:
		return in, fmt.Errorf("候选 raw.kind %q 不认识；支持空、\"endpoint\"、\"service\"、\"subdomain\"、\"app\"", in.Kind)
	}
	if in.Kind == "app" {
		if in.Name == "" {
			return in, fmt.Errorf("候选 raw.name 为空：应用候选需要应用名")
		}
		if in.Service == "" {
			return in, fmt.Errorf("候选 raw.service 为空：应用候选需要上级服务的 URL")
		}
		return in, nil
	}
	if in.Kind == "subdomain" {
		if in.Domain == "" {
			return in, fmt.Errorf("候选 subdomain 的 domain 为空")
		}
		return in, nil
	}
	if in.Kind == "service" {
		if in.Domain == "" && in.IP == "" {
			return in, fmt.Errorf("候选 service 需要 domain 或 ip")
		}
		if in.Port < 1 || in.Port > 65535 {
			return in, fmt.Errorf("候选 service 的 port 必须在 1-65535 内，收到 %d", in.Port)
		}
		if in.ServiceName == "" {
			return in, fmt.Errorf("候选 service 的 service_name 为空")
		}
		return in, nil
	}
	if in.Raw == "" {
		return in, fmt.Errorf("候选 raw.raw 为空：需要一个域名、地址或 URL")
	}
	return in, nil
}

// entityOfCandidate builds the entity the candidate's raw input denotes.
func entityOfCandidate(in candidateInput) (model.Entity, error) {
	switch in.Kind {
	case "app":
		svc, err := model.NewHTTPService(in.Service)
		if err != nil {
			return nil, fmt.Errorf("候选 raw.service %q：%v", in.Service, err)
		}
		app, err := model.NewApp(in.Name, in.BundleID, svc)
		if err != nil {
			return nil, fmt.Errorf("候选应用归一化失败：%v", err)
		}
		return app, nil
	case "service":
		svc, err := model.NewOtherService(in.Domain, in.IP, in.Port, in.ServiceName)
		if err != nil {
			return nil, fmt.Errorf("候选服务归一化失败：%v", err)
		}
		return svc, nil
	case "subdomain":
		sub, err := model.NewSubdomain(in.Domain, in.RecordType, in.RecordValue)
		if err != nil {
			return nil, fmt.Errorf("候选子域名归一化失败：%v", err)
		}
		return sub, nil
	}
	return ClassifyRaw(in.Raw, in.Method)
}
