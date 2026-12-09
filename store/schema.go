package store

import (
	"database/sql"
	"fmt"
)

// SchemaVersion is the on-disk schema version this code writes. Opening a
// file stamped with a different version is refused outright: no migration,
// no cleanup, no modification. Version 2 added the units table and the
// assets.unit_id column (operator-defined ownership).
const SchemaVersion = 2

const ddl = `
CREATE TABLE assets (
	id         INTEGER PRIMARY KEY,
	type       TEXT    NOT NULL,
	key        TEXT    NOT NULL,
	label      TEXT    NOT NULL DEFAULT '',
	parent_id  INTEGER REFERENCES assets(id),
	attrs      TEXT    NOT NULL DEFAULT '{}',
	first_seen TEXT    NOT NULL,
	last_seen  TEXT    NOT NULL,
	unit_id    INTEGER REFERENCES units(id),
	UNIQUE(type, key)
);

CREATE TABLE units (
	id         INTEGER PRIMARY KEY,
	name       TEXT    NOT NULL UNIQUE,
	created_at TEXT    NOT NULL
);

CREATE TABLE sources (
	id          INTEGER PRIMARY KEY,
	asset_id    INTEGER NOT NULL REFERENCES assets(id),
	project_id  TEXT    NOT NULL,
	fact_id     TEXT    NOT NULL,
	assert_ver  INTEGER NOT NULL,
	evidence    TEXT    NOT NULL DEFAULT '',
	status      TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active','withdrawn')),
	observed_at TEXT    NOT NULL,
	UNIQUE(project_id, fact_id)
);

CREATE TABLE members (
	asset_id   INTEGER NOT NULL REFERENCES assets(id),
	project_id TEXT    NOT NULL,
	via        TEXT    NOT NULL CHECK (via IN ('fact','import','candidate')),
	PRIMARY KEY (asset_id, project_id)
);

CREATE TABLE candidates (
	id           INTEGER PRIMARY KEY,
	project_id   TEXT    NOT NULL,
	origin       TEXT    NOT NULL DEFAULT '',
	raw          TEXT    NOT NULL,
	status       TEXT    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','evaluated','registered','dropped')),
	priority     INTEGER,
	reason       TEXT    NOT NULL DEFAULT '',
	enqueued     INTEGER,
	evaluator    TEXT    NOT NULL DEFAULT '',
	evaluated_at TEXT    NOT NULL DEFAULT '',
	-- Structured review hits waiting for the operator (scope rules and red
	-- lines whose verdict was review). Empty JSON array = nothing pending.
	review_hits  TEXT    NOT NULL DEFAULT '[]'
);

CREATE TABLE meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE INDEX idx_sources_asset   ON sources(asset_id);
CREATE INDEX idx_members_project ON members(project_id);
`

// initSchema creates the schema in a fresh file, or checks the version of an
// existing one. A fresh file is one with no assets table and no version
// stamp; anything else must match the code's version exactly.
func (s *Store) initSchema() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("无法读取 schema 版本：%v", err)
	}
	var tables int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('assets','units','sources','members','candidates','meta')`).Scan(&tables); err != nil {
		return fmt.Errorf("无法读取表清单：%v", err)
	}
	if tables == 0 {
		if version != 0 {
			return fmt.Errorf("schema 版本不符：空库却带着版本 %d（代码要 %d），拒绝打开", version, SchemaVersion)
		}
		return s.withTx(func(tx *sql.Tx) error {
			if _, err := tx.Exec(ddl); err != nil {
				return fmt.Errorf("无法写入 schema：%v", err)
			}
			if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)); err != nil {
				return fmt.Errorf("无法写入 schema 版本：%v", err)
			}
			return nil
		})
	}
	if version != SchemaVersion {
		return fmt.Errorf("schema 版本不符：文件是 %d，代码要 %d；拒绝打开，不迁移，不动文件", version, SchemaVersion)
	}
	if tables != 6 {
		return fmt.Errorf("schema 不完整：找到 %d/6 张表；拒绝打开", tables)
	}
	return nil
}
