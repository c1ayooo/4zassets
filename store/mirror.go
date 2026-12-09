package store

import (
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/c1ayooo/4zassets/model"
)

// SourceRef names the fact a mirror comes from. ProjectID is the shell's
// string project id (p1, …), verbatim — never a number.
type SourceRef struct {
	ProjectID string
	FactID    string
	AssertVer int64
}

// MirrorInput is one mirror request: a constructed entity plus where the
// assertion came from. The caller builds the entity with the model
// constructors, so normalization has already happened and non-HTTP services
// mirror the same way hosts do; the store only writes the chain, the source
// and the membership.
type MirrorInput struct {
	Entity     model.Entity
	Source     SourceRef // project, fact ID, asserted version
	Evidence   []string  // 该断言事实声明的证据引用，调用方给什么原样存什么
	ObservedAt time.Time // zero → now
}

// Mirror upserts the entity together with its parent chain, writes the
// source row and puts the chain into the project's membership — all in one
// transaction. Mirroring the same fact again updates that source's asserted
// version. A nil or zero-value entity, or an invalid source reference,
// returns an error with nothing written.
func (s *Store) Mirror(input MirrorInput) (int64, error) {
	if input.Entity == nil {
		return 0, fmt.Errorf("entity 为空：需要 model 构造出的实体")
	}
	// The zero-value check must come before any method call: a zero
	// Subdomain hands a typed-nil parent out of Parent(), and the chain walk
	// would panic on it. reflect keeps this a general rule — no per-type
	// special cases — and a struct literal instead of a constructor result is
	// exactly the caller bug worth naming.
	if v := reflect.ValueOf(input.Entity); v.Kind() == reflect.Pointer && (v.IsNil() || v.Elem().IsZero()) {
		return 0, fmt.Errorf("entity 是零值：零值实体不可核验，请用 model 的构造函数")
	}
	if input.Entity.Key() == "" {
		return 0, fmt.Errorf("entity 的去重键为空：零值实体不是合法输入，请用 model 的构造函数")
	}
	if input.Source.ProjectID == "" {
		return 0, fmt.Errorf("source.project_id 为空：镜像需要一个项目编号（如 p1）")
	}
	if input.Source.FactID == "" {
		return 0, fmt.Errorf("source.fact_id 为空：镜像需要事实 ID")
	}
	if input.Source.AssertVer <= 0 {
		return 0, fmt.Errorf("source.assert_ver 必须为正整数，收到 %d", input.Source.AssertVer)
	}
	observed := input.ObservedAt
	if observed.IsZero() {
		observed = nowUTC()
	}
	now := nowUTC()
	encoded, err := encodeEvidence(input.Evidence)
	if err != nil {
		return 0, err
	}
	var primaryID int64
	err = s.withTx(func(tx *sql.Tx) error {
		id, ids, err := writeAssetChain(tx, input.Entity, now)
		if err != nil {
			return err
		}
		if err := upsertSource(tx, id, input.Source, encoded, observed); err != nil {
			return err
		}
		primaryID = id
		return writeMembers(tx, input.Source.ProjectID, ids, ViaFact)
	})
	if err != nil {
		return 0, err
	}
	return primaryID, nil
}

// upsertSource writes the fact mirror. Re-mirroring the same (project, fact)
// updates the asserted version, evidence and observation time, points the
// source at the asset from this mirror, and revives a withdrawn source: a
// fresh assertion supersedes the withdrawal.
func upsertSource(tx *sql.Tx, assetID int64, ref SourceRef, encodedEvidence string, observed time.Time) error {
	_, err := tx.Exec(`INSERT INTO sources(asset_id,project_id,fact_id,assert_ver,evidence,status,observed_at)
		VALUES(?,?,?,?,?,'active',?)
		ON CONFLICT(project_id,fact_id) DO UPDATE SET
			asset_id=excluded.asset_id,
			assert_ver=excluded.assert_ver,
			evidence=excluded.evidence,
			status='active',
			observed_at=excluded.observed_at`,
		assetID, ref.ProjectID, ref.FactID, ref.AssertVer, encodedEvidence, formatTime(observed))
	if err != nil {
		return fmt.Errorf("写入 sources 失败（project %q, fact %q）：%v", ref.ProjectID, ref.FactID, err)
	}
	return nil
}

// WithdrawSource marks exactly one source withdrawn. The asset and every
// other source stay untouched.
func (s *Store) WithdrawSource(projectID, factID string) error {
	res, err := s.db.Exec(`UPDATE sources SET status='withdrawn' WHERE project_id=? AND fact_id=?`, projectID, factID)
	if err != nil {
		return fmt.Errorf("撤回来源失败（project %q, fact %q）：%v", projectID, factID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("来源不存在：project %q / fact %q", projectID, factID)
	}
	return nil
}

// ClassifyRaw turns a raw value into an entity: the single classification
// for callers that only hold a bare string (candidate registration keeps
// using it; Mirror takes a constructed entity instead). The shape decides
// the constructor, so the same raw string always lands on the same entity:
// an address parses as an IP, a URL without path as an HTTP service, a URL
// with a path as an endpoint (method defaults to GET — a raw URL carries
// none), anything else as a domain, subdomain when it is strictly below its
// registrable domain and root domain otherwise.
func ClassifyRaw(raw, method string) (model.Entity, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return nil, fmt.Errorf("raw 为空：需要一个域名、地址或 URL")
	}
	if net.ParseIP(v) != nil {
		return model.NewIP(v)
	}
	if strings.Contains(v, "://") {
		u, err := url.Parse(v)
		if err != nil {
			return nil, fmt.Errorf("raw %q：无法解析（%v）", raw, err)
		}
		if u.Scheme == "" || u.Host == "" {
			return nil, fmt.Errorf("raw %q：缺少协议或主机名", raw)
		}
		if path := u.EscapedPath(); path != "" && path != "/" {
			if strings.TrimSpace(method) == "" {
				method = "GET"
			}
			return model.NewEndpoint(v, method)
		}
		return model.NewHTTPService(v)
	}
	if _, err := model.DomainKey(v); err != nil {
		return nil, fmt.Errorf("raw %q：%v", raw, err)
	}
	if sub, err := model.NewSubdomain(v, "", nil); err == nil {
		return sub, nil
	}
	root, err := model.NewRootDomain(v)
	if err != nil {
		return nil, fmt.Errorf("raw %q：无法归类为 IP、URL 或域名：%v", raw, err)
	}
	return root, nil
}
