// Package db is the server's SQL database: goose migrations and sqlc queries
// on top of database/sql and modernc SQLite.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

type DB struct {
	*Queries
	sql        *sql.DB
	persistent bool
}

func OpenMemory(ctx context.Context) (*DB, error) {
	sqlDB, err := open(ctx, ":memory:?_pragma=foreign_keys(1)", 1)
	if err != nil {
		return nil, err
	}
	return &DB{Queries: New(sqlDB), sql: sqlDB}, nil
}

func OpenFile(ctx context.Context, path string) (*DB, error) {
	if path == "" {
		return nil, errors.New("database: path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	sqlDB, err := open(ctx, "file:"+path+
		"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(wal)&_pragma=synchronous(normal)&_txlock=immediate", 0)
	if err != nil {
		return nil, err
	}
	return &DB{Queries: New(sqlDB), sql: sqlDB, persistent: true}, nil
}

func open(ctx context.Context, dsn string, maxConns int) (*sql.DB, error) {
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	sqlDB.SetMaxOpenConns(maxConns)
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, sqlDB, sub)
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("database: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("database: migrate: %w", err)
	}
	return sqlDB, nil
}

// Persistent reports whether the data survives a restart.
func (d *DB) Persistent() bool { return d.persistent }

func (d *DB) Close() error { return d.sql.Close() }

func (d *DB) Tx(ctx context.Context, fn func(*Queries) error) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(d.WithTx(tx)); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func IsNotFound(err error) bool { return errors.Is(err, sql.ErrNoRows) }
