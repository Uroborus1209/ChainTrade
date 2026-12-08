package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed migrations/001_auth.sql
var migration1 string

//go:embed migrations/002_files.sql
var migration2 string

//go:embed migrations/003_operations.sql
var migration3 string

const SchemaVersion = 3

func private(path string, dir bool) error {
	f, e := os.Lstat(path)
	if e != nil {
		return e
	}
	st, ok := f.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) || f.Mode().Perm()&0077 != 0 || (dir && !f.IsDir()) || (!dir && (!f.Mode().IsRegular() || st.Nlink != 1)) {
		return errors.New("unsafe database path or permissions")
	}
	return nil
}

// Open：安全打开本地业务数据库。
func Open(ctx context.Context, root string) (*sql.DB, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, errors.New("absolute clean data root required")
	}
	for _, p := range []string{root, filepath.Join(root, "database")} {
		if e := os.Mkdir(p, 0700); e != nil && !os.IsExist(e) {
			return nil, e
		}
		if e := private(p, true); e != nil {
			return nil, e
		}
	}
	path := filepath.Join(root, "database", "app.db")
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e == nil {
		if e = f.Close(); e != nil {
			return nil, e
		}
	} else if !os.IsExist(e) {
		return nil, e
	}
	if e = private(path, false); e != nil {
		return nil, e
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if e = private(path+suffix, false); e != nil && !os.IsNotExist(e) {
			return nil, e
		}
	}
	u := url.URL{Scheme: "file", Path: path}
	q := u.Query()
	q.Set("mode", "rw")
	q.Set("_foreign_keys", "on")
	q.Set("_journal_mode", "WAL")
	q.Set("_synchronous", "FULL")
	q.Set("_busy_timeout", "5000")
	q.Set("_txlock", "immediate")
	u.RawQuery = q.Encode()
	db, e := sql.Open("sqlite3", u.String())
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if e = db.PingContext(ctx); e == nil {
		e = checkPragmas(ctx, db)
	}
	if e != nil {
		db.Close()
		return nil, e
	}
	return db, nil
}
func checkPragmas(ctx context.Context, db *sql.DB) error {
	var mode string
	var fk, sync, timeout int
	for _, p := range []struct {
		q string
		v any
	}{{"PRAGMA journal_mode", &mode}, {"PRAGMA foreign_keys", &fk}, {"PRAGMA synchronous", &sync}, {"PRAGMA busy_timeout", &timeout}} {
		if e := db.QueryRowContext(ctx, p.q).Scan(p.v); e != nil {
			return e
		}
	}
	if mode != "wal" || fk != 1 || sync != 2 || timeout != 5000 {
		return errors.New("SQLite settings mismatch")
	}
	return nil
}
func Migrate(ctx context.Context, db *sql.DB) error {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY CHECK(version>0), checksum TEXT NOT NULL, applied_at INTEGER NOT NULL)`); e != nil {
		return e
	}
	migrations := []string{migration1, migration2, migration3}
	rows, e := tx.QueryContext(ctx, "SELECT version,checksum FROM schema_migrations ORDER BY version")
	if e != nil {
		return e
	}
	count := 0
	for rows.Next() {
		var version int
		var checksum string
		if e = rows.Scan(&version, &checksum); e != nil {
			rows.Close()
			return e
		}
		if count >= len(migrations) || version != count+1 || checksum != fmt.Sprintf("%x", sha256.Sum256([]byte(migrations[count]))) {
			rows.Close()
			return errors.New("unsupported or altered migration history")
		}
		count++
	}
	if e = rows.Err(); e != nil {
		rows.Close()
		return e
	}
	if e = rows.Close(); e != nil {
		return e
	}
	for i := count; i < len(migrations); i++ {
		if _, e = tx.ExecContext(ctx, migrations[i]); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO schema_migrations VALUES(?,?,?)", i+1, fmt.Sprintf("%x", sha256.Sum256([]byte(migrations[i]))), time.Now().Unix()); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func Check(ctx context.Context, db *sql.DB) error {
	if e := checkPragmas(ctx, db); e != nil {
		return e
	}
	var integrity string
	if e := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); e != nil {
		return e
	}
	if integrity != "ok" {
		return errors.New("SQLite integrity check failed")
	}
	rows, e := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if e != nil {
		return e
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("SQLite foreign key check failed")
	}
	return rows.Err()
}
