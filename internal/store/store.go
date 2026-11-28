// Package store persists collected articles in SQLite.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const keyLastCollectAt = "last_collect_at"

// Article is a collected article as stored in the database.
type Article struct {
	ID          string
	URL         string
	Title       string
	Category    string
	Source      string
	PublishedAt time.Time
	Content     string
	WordCount   int
	CollectedAt time.Time
}

// Store wraps the SQLite database.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the database at path and applies pending migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)

	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}
	sort.Strings(names)

	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	for i := version; i < len(names); i++ {
		query, err := migrationFiles.ReadFile(names[i])
		if err != nil {
			return fmt.Errorf("read migration %s: %w", names[i], err)
		}
		if err := s.applyMigration(ctx, string(query), i+1); err != nil {
			return fmt.Errorf("apply migration %s: %w", names[i], err)
		}
	}
	return nil
}

func (s *Store) applyMigration(ctx context.Context, query string, version int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, query); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return err
	}
	return tx.Commit()
}

// Exists reports whether an article with the given id is already stored.
func (s *Store) Exists(ctx context.Context, id string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM articles WHERE id = ?", id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check article %s: %w", id, err)
	}
	return true, nil
}

// InsertArticle stores a, ignoring it if the id already exists.
// It reports whether a new row was inserted.
func (s *Store) InsertArticle(ctx context.Context, a Article) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO articles (id, url, title, category, source, published_at, content, word_count, collected_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO NOTHING`,
		a.ID, a.URL, a.Title, a.Category, a.Source,
		a.PublishedAt.Unix(), a.Content, a.WordCount, a.CollectedAt.Unix(),
	)
	if err != nil {
		return false, fmt.Errorf("insert article %s: %w", a.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("insert article %s: %w", a.ID, err)
	}
	return n > 0, nil
}

// LastCollectAt returns the time of the last successful collection.
// ok is false if no collection has completed yet.
func (s *Store) LastCollectAt(ctx context.Context) (t time.Time, ok bool, err error) {
	var value string
	err = s.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = ?", keyLastCollectAt).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("read %s: %w", keyLastCollectAt, err)
	}
	unix, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("parse %s %q: %w", keyLastCollectAt, value, err)
	}
	return time.Unix(unix, 0), true, nil
}

// SetLastCollectAt records the time of a successful collection.
func (s *Store) SetLastCollectAt(ctx context.Context, t time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		keyLastCollectAt, strconv.FormatInt(t.Unix(), 10),
	)
	if err != nil {
		return fmt.Errorf("write %s: %w", keyLastCollectAt, err)
	}
	return nil
}
