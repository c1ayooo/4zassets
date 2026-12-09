package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"modernc.org/sqlite"
)

// ErrUnit* are the business sentinels of unit ownership: a duplicate name,
// a unit still referenced by assets, or a missing unit/asset. Callers
// classify with errors.Is; internal failures wrap ErrStorage instead and
// never match these.
var (
	ErrUnitExists   = errors.New("同名单位已存在")
	ErrUnitInUse    = errors.New("单位仍有挂靠资产")
	ErrUnitNotFound = errors.New("单位不存在")
	// ErrAssetNotFound marks an asset id this library does not hold.
	ErrAssetNotFound = errors.New("资产不存在")
)

// Unit is one operator-defined ownership group (a subsidiary, department or
// business line). The normalized name is the identity.
type Unit struct {
	ID        int64
	Name      string
	CreatedAt string
	// Assets counts assets directly assigned to this unit.
	Assets int
}

// normalizeUnitName collapses whitespace runs into single spaces and trims
// the ends, so "A  B" and "A B" are one unit (the ARTEX companyNKey rule).
// An empty result is a caller error, not a unit.
func normalizeUnitName(name string) string {
	return strings.Join(strings.Fields(name), " ")
}

// CreateUnit adds a unit under its normalized name. A second unit with the
// same normalized name is ErrUnitExists.
func (s *Store) CreateUnit(name string) (Unit, error) {
	normalized := normalizeUnitName(name)
	if normalized == "" {
		return Unit{}, fmt.Errorf("单位名不能为空")
	}
	created := nowUTC()
	var id int64
	err := s.withTx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO units(name, created_at) VALUES(?, ?)`,
			normalized, formatTime(created))
		if err != nil {
			if isUniqueViolation(err) {
				return ErrUnitExists
			}
			return storageErr(err, "写入单位失败")
		}
		id, err = res.LastInsertId()
		if err != nil {
			return storageErr(err, "读取单位 id 失败")
		}
		return nil
	})
	if err != nil {
		return Unit{}, err
	}
	return Unit{ID: id, Name: normalized, CreatedAt: formatTime(created)}, nil
}

// Units lists every unit with its direct asset count, ordered by name.
func (s *Store) Units() ([]Unit, error) {
	rows, err := s.db.Query(`SELECT u.id, u.name, u.created_at,
		(SELECT count(*) FROM assets a WHERE a.unit_id = u.id)
		FROM units u ORDER BY u.name`)
	if err != nil {
		return nil, storageErr(err, "读取单位列表失败")
	}
	defer rows.Close()
	var out []Unit
	for rows.Next() {
		var u Unit
		if err := rows.Scan(&u.ID, &u.Name, &u.CreatedAt, &u.Assets); err != nil {
			return nil, storageErr(err, "读取单位行失败")
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteUnit removes a unit that no asset references. A referenced unit is
// ErrUnitInUse: detaching assets is the operator's explicit act, never a
// side effect of deletion.
func (s *Store) DeleteUnit(id int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		var refs int
		if err := tx.QueryRow(`SELECT count(*) FROM assets WHERE unit_id = ?`, id).Scan(&refs); err != nil {
			return storageErr(err, "读取单位挂靠数失败")
		}
		if refs > 0 {
			return ErrUnitInUse
		}
		res, err := tx.Exec(`DELETE FROM units WHERE id = ?`, id)
		if err != nil {
			return storageErr(err, "删除单位失败")
		}
		if n, err := res.RowsAffected(); err != nil {
			return storageErr(err, "读取删除结果失败")
		} else if n == 0 {
			return ErrUnitNotFound
		}
		return nil
	})
}

// SetAssetUnit assigns an asset to a unit; unitID 0 clears the assignment.
// The asset and the unit must both exist — a dangling unit_id is not a state
// this method can write.
func (s *Store) SetAssetUnit(assetID, unitID int64) error {
	return s.withTx(func(tx *sql.Tx) error {
		if unitID != 0 {
			var n int
			if err := tx.QueryRow(`SELECT count(*) FROM units WHERE id = ?`, unitID).Scan(&n); err != nil {
				return storageErr(err, "读取单位失败")
			}
			if n == 0 {
				return ErrUnitNotFound
			}
		}
		var unit any
		if unitID != 0 {
			unit = unitID
		}
		res, err := tx.Exec(`UPDATE assets SET unit_id = ? WHERE id = ?`, unit, assetID)
		if err != nil {
			return storageErr(err, "写入资产归属失败")
		}
		if n, err := res.RowsAffected(); err != nil {
			return storageErr(err, "读取归属写入结果失败")
		} else if n == 0 {
			return ErrAssetNotFound
		}
		return nil
	})
}

// Asset returns one stored asset by id, for detail views and unit writes.
func (s *Store) Asset(id int64) (Asset, error) {
	rows, err := s.db.Query("SELECT "+assetCols+" FROM assets a WHERE a.id = ?", id)
	if err != nil {
		return Asset{}, storageErr(err, "读取资产失败")
	}
	defer rows.Close()
	items, err := scanAssets(rows)
	if err != nil {
		return Asset{}, err
	}
	if len(items) == 0 {
		return Asset{}, ErrAssetNotFound
	}
	return items[0], nil
}

// isUniqueViolation reports whether a write failed on a UNIQUE constraint,
// the driver-typed way to map a duplicate onto a business sentinel. The
// extended result code for a UNIQUE failure is 2067
// (SQLITE_CONSTRAINT_UNIQUE); the message check covers drivers that lose
// the extended code.
func isUniqueViolation(err error) bool {
	var drv *sqlite.Error
	if errors.As(err, &drv) && drv.Code() == 2067 {
		return true
	}
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
