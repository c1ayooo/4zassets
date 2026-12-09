// Package store keeps the asset library in a SQLite file database: assets
// with their dedup keys and parent chain, fact-mirrored sources, project
// membership, candidates, coverage accounting and the query executor for the
// query package's syntax tree. It depends only on the standard library, the
// modernc.org/sqlite driver and the model and query packages of this
// repository.
//
// The storage layer is implemented here for SQLite; the entity, dedup and
// hierarchy semantics it persists come from the model package (ported from
// ARTEX-Pro). Writes go through short transactions; SQLite's own locking
// (WAL plus busy_timeout) serializes writers, readers run concurrently.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	_ "modernc.org/sqlite"
)

// ErrStorage marks an internal store failure — disk, database, transaction —
// that no operator action can fix. Callers classify with errors.Is so a
// broken store answers 500 instead of reading as a business result (a
// missing candidate, a settled state); it never matches the business
// sentinels and they never match it.
var ErrStorage = errors.New("资产库存储失败")

// storageErr wraps one internal failure with ErrStorage while keeping the
// original wording and the cause reachable (dual %w, Go 1.20+). With no
// cause of its own a bare database error wraps as 哨兵：原因.
func storageErr(cause error, format string, args ...any) error {
	if len(format) == 0 {
		return fmt.Errorf("%w：%w", ErrStorage, cause)
	}
	return fmt.Errorf("%w：%s：%w", ErrStorage, fmt.Sprintf(format, args...), cause)
}

// Store is one open asset library file. All methods are safe for concurrent
// use; SQLite locking (WAL, busy timeout) serializes writers.
type Store struct {
	db *sql.DB
}

// Open opens the library at path, creating the file with the current schema
// when it does not exist yet. An existing file whose schema version differs
// from SchemaVersion is refused: no migration, no cleanup, no modification.
func Open(path string) (*Store, error) {
	// The DSN is built with net/url, not string concatenation: a path with
	// spaces, '?' or '#' must survive as the file name, and the pragmas are
	// the query part so every pooled connection gets them — foreign_keys is
	// per-connection, WAL and busy_timeout are the single-writer-multi-reader
	// setup. Path carries the file so String() escapes it; Opaque would pass
	// the bytes through unescaped, defeating the point.
	dsn := (&url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: "_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)",
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("无法打开资产库 %s：%v", path, err)
	}
	s := &Store{db: db}
	if err := s.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying database handle.
func (s *Store) Close() error {
	return s.db.Close()
}

// withTx runs fn inside one transaction, rolling back on error so a failed
// write never leaves half of it behind.
func (s *Store) withTx(fn func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		// 事务边界是纯存储面：Begin/Commit 失败没有业务语义可读。
		return storageErr(err, "事务开启失败")
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return storageErr(err, "事务提交失败")
	}
	return nil
}

func nowUTC() time.Time {
	return time.Now().UTC()
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
