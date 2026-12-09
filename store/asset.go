package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/c1ayooo/4zassets/model"
)

// Asset is the read-side view of one stored entity. It carries no SQL types.
type Asset struct {
	ID        int64
	Type      model.Type
	Key       string
	Label     string
	ParentID  int64 // 0 = no parent
	UnitID    int64 // 0 = not assigned to any unit
	Attrs     map[string]any
	FirstSeen time.Time
	LastSeen  time.Time
}

const assetCols = `a.id, a.type, a.key, a.label, COALESCE(a.parent_id, 0), COALESCE(a.unit_id, 0), a.attrs, a.first_seen, a.last_seen`

// scanAssets reads asset rows in order. Attrs and timestamps come back as
// errors, never guesses, when a row holds something this code cannot parse.
func scanAssets(rows *sql.Rows) ([]Asset, error) {
	var out []Asset
	for rows.Next() {
		var id, parentID, unitID int64
		var typ, key, label, attrs, firstSeen, lastSeen string
		if err := rows.Scan(&id, &typ, &key, &label, &parentID, &unitID, &attrs, &firstSeen, &lastSeen); err != nil {
			return nil, err
		}
		built, err := buildAsset(id, typ, key, label, attrs, firstSeen, lastSeen)
		if err != nil {
			return nil, err
		}
		built.ParentID = parentID
		built.UnitID = unitID
		out = append(out, built)
	}
	return out, rows.Err()
}

func buildAsset(id int64, typ, key, label, attrs, firstSeen, lastSeen string) (Asset, error) {
	a := Asset{ID: id, Type: model.Type(typ), Key: key, Label: label}
	if err := json.Unmarshal([]byte(attrs), &a.Attrs); err != nil {
		return Asset{}, fmt.Errorf("asset %d 的 attrs 不是合法 JSON：%v", id, err)
	}
	var err error
	if a.FirstSeen, err = parseStoredTime(id, "first_seen", firstSeen); err != nil {
		return Asset{}, err
	}
	if a.LastSeen, err = parseStoredTime(id, "last_seen", lastSeen); err != nil {
		return Asset{}, err
	}
	return a, nil
}

func parseStoredTime(id int64, field, value string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("asset %d 的 %s 不是合法时间（%q）：%v", id, field, value, err)
	}
	return t, nil
}

// Roots returns the assets without a parent — root domains and IPs — sorted
// for stable display grouping.
func (s *Store) Roots() ([]Asset, error) {
	rows, err := s.db.Query("SELECT " + assetCols + " FROM assets a WHERE a.parent_id IS NULL ORDER BY a.type, a.label, a.id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// Children returns the direct children of one asset.
func (s *Store) Children(assetID int64) ([]Asset, error) {
	rows, err := s.db.Query("SELECT "+assetCols+" FROM assets a WHERE a.parent_id = ? ORDER BY a.type, a.label, a.id", assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// entityRow is one entity flattened for writing: display label plus the
// type-specific attributes the query executor reads back.
type entityRow struct {
	entity model.Entity
	label  string
	attrs  map[string]any
}

// flattenEntityChain walks entity and ancestors and returns rows
// parents-first, ready for insertion in one pass. Every descendant carries
// its root domain in attrs so the root_domain query field has a concrete
// attribute to read; the root domain row itself does not (its domain is its
// own identity).
func flattenEntityChain(primary model.Entity) []entityRow {
	var chain []model.Entity
	for e := primary; e != nil; e = e.Parent() {
		chain = append(chain, e)
	}
	rootDomain := ""
	for _, e := range chain {
		if rd, ok := e.(*model.RootDomain); ok {
			rootDomain = rd.Domain()
			break
		}
	}
	rows := make([]entityRow, 0, len(chain))
	for i := len(chain) - 1; i >= 0; i-- {
		e := chain[i]
		rows = append(rows, entityRow{entity: e, label: entityLabel(e), attrs: entityAttrs(e, rootDomain)})
	}
	return rows
}

// entityLabel renders the human-readable display value per type.
func entityLabel(e model.Entity) string {
	switch t := e.(type) {
	case *model.RootDomain:
		return t.Domain()
	case *model.Subdomain:
		return t.Domain()
	case *model.IP:
		return t.Addr()
	case *model.App:
		return t.Name()
	case *model.Service:
		if t.Kind() == model.ServiceHTTP {
			return t.URL()
		}
		host := t.Domain()
		if host == "" {
			host = t.IPAddr()
		}
		// An unidentified open port keeps its empty name; the label falls back
		// to host:port instead of rendering "@host:port".
		if t.ServiceName() == "" {
			return host + ":" + strconv.Itoa(t.Port())
		}
		return t.ServiceName() + "@" + host + ":" + strconv.Itoa(t.Port())
	case *model.Endpoint:
		return t.Method() + " " + t.Origin() + t.Template()
	}
	return e.Key()
}

// entityAttrs serializes the entity's own fields into the attrs JSON object.
// The keys are the query executor's attribute mapping ($.domain, $.port, …),
// so write side and query side share one vocabulary.
func entityAttrs(e model.Entity, rootDomain string) map[string]any {
	switch t := e.(type) {
	case *model.RootDomain:
		return map[string]any{"domain": t.Domain()}
	case *model.Subdomain:
		m := map[string]any{"domain": t.Domain(), "record_type": t.RecordType()}
		if rootDomain != "" {
			m["root_domain"] = rootDomain
		}
		if len(t.RecordValues()) > 0 {
			m["record_value"] = t.RecordValues()
		}
		return m
	case *model.IP:
		return map[string]any{"ip": t.Addr()}
	case *model.App:
		m := map[string]any{"app_name": t.Name()}
		if t.BundleID() != "" {
			m["bundle_id"] = t.BundleID()
		}
		return m
	case *model.Service:
		m := map[string]any{"service_type": string(t.Kind()), "port": t.Port(), "service_name": t.ServiceName()}
		if t.Kind() == model.ServiceHTTP {
			m["url"] = t.URL()
			m["scheme"] = t.Scheme()
			m["host"] = t.Host()
		} else {
			if t.Domain() != "" {
				m["domain"] = t.Domain()
			}
			if t.IPAddr() != "" {
				m["ip"] = t.IPAddr()
			}
		}
		if rootDomain != "" {
			m["root_domain"] = rootDomain
		}
		return m
	case *model.Endpoint:
		m := map[string]any{"method": t.Method(), "url": t.Origin(), "path": t.Template()}
		if rootDomain != "" {
			m["root_domain"] = rootDomain
		}
		return m
	}
	return map[string]any{}
}

// upsertAsset inserts the row or refreshes the existing one (same type and
// dedup key), keeping the first-seen time and parent: a dedup key always
// computes the same parent, so the link is immutable.
func upsertAsset(tx *sql.Tx, row entityRow, parentID int64, now time.Time) (int64, error) {
	attrsJSON, err := json.Marshal(row.attrs)
	if err != nil {
		return 0, fmt.Errorf("attrs 序列化失败：%v", err)
	}
	var parent any
	if parentID != 0 {
		parent = parentID
	}
	stamp := formatTime(now)
	var id int64
	err = tx.QueryRow(`INSERT INTO assets(type,key,label,attrs,parent_id,first_seen,last_seen) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(type,key) DO UPDATE SET label=excluded.label, attrs=excluded.attrs,
			last_seen=MAX(assets.last_seen, excluded.last_seen)
		RETURNING id`,
		string(row.entity.Type()), row.entity.Key(), row.label, string(attrsJSON), parent, stamp, stamp).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("写入 asset %s/%s 失败：%v", row.entity.Type(), row.entity.Key(), err)
	}
	return id, nil
}

// writeAssetChain upserts the whole chain parents-first and returns the
// primary entity's id plus all chain ids.
func writeAssetChain(tx *sql.Tx, primary model.Entity, now time.Time) (int64, []int64, error) {
	rows := flattenEntityChain(primary)
	ids := make([]int64, 0, len(rows))
	parentID := int64(0)
	for _, row := range rows {
		id, err := upsertAsset(tx, row, parentID, now)
		if err != nil {
			return 0, nil, err
		}
		ids = append(ids, id)
		parentID = id
	}
	return ids[len(ids)-1], ids, nil
}

// Via distinguishes how an asset entered a project's membership.
type Via string

const (
	ViaFact      Via = "fact"      // mirrored from a project fact
	ViaImport    Via = "import"    // bulk import through the shell's import path
	ViaCandidate Via = "candidate" // admitted from a candidate
)

// writeMembers puts every chain asset into the project's membership. An
// existing membership keeps its original via: the first way in wins.
func writeMembers(tx *sql.Tx, projectID string, assetIDs []int64, via Via) error {
	for _, id := range assetIDs {
		if _, err := tx.Exec(`INSERT INTO members(asset_id,project_id,via) VALUES(?,?,?)
			ON CONFLICT(asset_id,project_id) DO NOTHING`, id, projectID, string(via)); err != nil {
			return fmt.Errorf("写入 members 失败（asset %d, project %q）：%v", id, projectID, err)
		}
	}
	return nil
}
