package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Source is one read-side source row: which project's fact asserted this
// asset, at which claim version, backed by which evidence digest, and
// whether that assertion still stands.
type Source struct {
	ProjectID string
	FactID    string
	AssertVer int64
	// Evidence is the evidence references the asserting fact declared, kept
	// verbatim as the caller gave them (the shape is the caller's contract).
	Evidence   []string
	Status     string // active | withdrawn
	ObservedAt time.Time
}

// Sources lists every source row of one asset, oldest first. An asset with
// no sources returns an empty slice — a registered candidate chain member,
// for example, has no fact behind it.
func (s *Store) Sources(assetID int64) ([]Source, error) {
	rows, err := s.db.Query(`SELECT project_id, fact_id, assert_ver, evidence, status, observed_at
		FROM sources WHERE asset_id = ? ORDER BY id`, assetID)
	if err != nil {
		return nil, fmt.Errorf("读取来源失败（asset %d）：%v", assetID, err)
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		var src Source
		var observed string
		var evidence string
		if err := rows.Scan(&src.ProjectID, &src.FactID, &src.AssertVer, &evidence, &src.Status, &observed); err != nil {
			return nil, err
		}
		// 列里是 JSON 数组；历史行可能是空串（列的建表默认值），读回空列表。
		if evidence != "" {
			if err := json.Unmarshal([]byte(evidence), &src.Evidence); err != nil {
				return nil, fmt.Errorf("asset %d 的来源证据不是合法列表：%v", assetID, err)
			}
		}
		if src.Evidence == nil {
			src.Evidence = []string{}
		}
		t, err := time.Parse(time.RFC3339, observed)
		if err != nil {
			return nil, fmt.Errorf("asset %d 的来源观察时间不是合法时间：%v", assetID, err)
		}
		src.ObservedAt = t
		out = append(out, src)
	}
	return out, rows.Err()
}

// Exists reports whether the library holds this asset id. The detail
// endpoint's 404 is its only consumer: an unknown id is a broken link, not
// an asset with no sources.
func (s *Store) Exists(assetID int64) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM assets WHERE id = ?`, assetID).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("读取资产 %d 失败：%v", assetID, err)
	}
	return true, nil
}

// GetMeta reads one library-level marker. ok=false means the key is unset.
func (s *Store) GetMeta(key string) (string, bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("读取 meta %q 失败：%v", key, err)
	}
	return value, true, nil
}

// SetMeta writes one library-level marker, overwriting any previous value.
// The backfill-done marker is the intended user: it is written only after
// the whole backfill finished, so a crashed process re-runs the idempotent
// backfill on the next start.
func (s *Store) SetMeta(key, value string) error {
	return s.withTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO meta(key,value) VALUES(?,?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
		if err != nil {
			return fmt.Errorf("写入 meta %q 失败：%v", key, err)
		}
		return nil
	})
}

// Reset wipes every table and marker in one transaction: the explicit
// rebuild's entry point. The library is a derived index, so this loses no
// facts — the ledgers stay untouched.
func (s *Store) Reset() error {
	return s.withTx(func(tx *sql.Tx) error {
		for _, table := range []string{"sources", "members", "candidates", "meta", "assets"} {
			if _, err := tx.Exec("DELETE FROM " + table); err != nil {
				return fmt.Errorf("清空 %s 失败：%v", table, err)
			}
		}
		return nil
	})
}

// ReviewHit is one structured scope/red-line hit waiting for the operator:
// which entity, which rule row, and the row's verdict (review). Block
// verdicts never reach here — they reject the whole registration instead.
type ReviewHit struct {
	Type    string `json:"type"`
	Key     string `json:"key"`
	Rule    string `json:"rule"`
	Verdict string `json:"verdict"`
}

// SetReviewHits replaces a candidate's pending review hits. Only an
// evaluated candidate carries them: hits record what the operator must
// confirm before registering, and a successful registration or a drop
// clears them (Register and Drop do this themselves).
func (s *Store) SetReviewHits(candidateID int64, hits []ReviewHit) error {
	if hits == nil {
		hits = []ReviewHit{}
	}
	encoded, err := encodeReviewHits(hits)
	if err != nil {
		return err
	}
	return s.withTx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE candidates SET review_hits=? WHERE id=? AND status='evaluated'`, encoded, candidateID)
		if err != nil {
			return fmt.Errorf("写入候选 %d 的待确认命中失败：%v", candidateID, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("候选 %d 不存在或不在评估态，不能携带待确认命中", candidateID)
		}
		return nil
	})
}

// Drop moves a pending or evaluated candidate of this project to dropped and
// clears its pending hits. Registration never happens for it. An id outside
// the project (or a missing one) answers ErrCandidateNotFound; a registered
// candidate answers ErrCandidateSettled.
func (s *Store) Drop(projectID string, candidateID int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		var status string
		err := tx.QueryRow(`SELECT status FROM candidates WHERE id=? AND project_id=?`, candidateID, projectID).Scan(&status)
		if err == sql.ErrNoRows {
			return fmt.Errorf("%w: %d", ErrCandidateNotFound, candidateID)
		}
		if err != nil {
			return fmt.Errorf("放弃候选 %d 失败：%v", candidateID, err)
		}
		if status == string(CandidateRegistered) {
			return fmt.Errorf("%w: %d 已登记", ErrCandidateSettled, candidateID)
		}
		res, err := tx.Exec(`UPDATE candidates SET status='dropped', review_hits='[]'
			WHERE id=? AND project_id=? AND status IN ('pending','evaluated')`, candidateID, projectID)
		if err != nil {
			return fmt.Errorf("放弃候选 %d 失败：%v", candidateID, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: %d 状态已变化", ErrCandidateSettled, candidateID)
		}
		return nil
	})
}

// encodeReviewHits serializes the hits for the candidates column; an empty
// list stores as [].
func encodeReviewHits(hits []ReviewHit) (string, error) {
	b, err := json.Marshal(hits)
	if err != nil {
		return "", fmt.Errorf("序列化待确认命中失败：%v", err)
	}
	return string(b), nil
}

func decodeReviewHits(raw string) ([]ReviewHit, error) {
	var hits []ReviewHit
	if err := json.Unmarshal([]byte(raw), &hits); err != nil {
		return nil, fmt.Errorf("候选的待确认命中不是合法 JSON：%v", err)
	}
	return hits, nil
}

// encodeEvidence serializes the evidence references for the sources column;
// an empty/nil list stores as [] so reads never see null.
func encodeEvidence(refs []string) (string, error) {
	if refs == nil {
		refs = []string{}
	}
	b, err := json.Marshal(refs)
	if err != nil {
		return "", fmt.Errorf("序列化来源证据失败：%v", err)
	}
	return string(b), nil
}
