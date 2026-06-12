package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS urls (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    url         TEXT    UNIQUE NOT NULL,
    url_type    TEXT    NOT NULL,
    priority    INTEGER NOT NULL DEFAULT 2,
    status      TEXT    NOT NULL DEFAULT 'queued',
    attempts    INTEGER NOT NULL DEFAULT 0,
    discovered  DATETIME DEFAULT (datetime('now')),
    submitted   DATETIME,
    archive_url TEXT,
    error       TEXT
);

CREATE INDEX IF NOT EXISTS idx_status_priority ON urls (status, priority, id);

CREATE TABLE IF NOT EXISTS crawl_state (
    key   TEXT PRIMARY KEY,
    value TEXT
);
`

type Store struct {
	db *sql.DB
}

type URLRecord struct {
	ID       int64
	URL      string
	URLType  string
	Priority int
	Status   string
	Attempts int
}

type Stats struct {
	Total      int
	Queued     int
	Submitting int
	Done       int
	Failed     int
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) Init(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, schema)
	return err
}

func (s *Store) Enqueue(ctx context.Context, url, urlType string, priority int) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO urls (url, url_type, priority, status)
VALUES (?, ?, ?, 'queued')
ON CONFLICT(url) DO NOTHING`, url, urlType, priority)
	return err
}

func (s *Store) SetStatusByURL(ctx context.Context, rawURL, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE urls SET status = ? WHERE url = ?`, status, rawURL)
	return err
}

func (s *Store) MarkSubmitting(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE urls SET status = 'submitting', attempts = attempts + 1, error = NULL WHERE id = ?`, id)
	return err
}

func (s *Store) MarkDone(ctx context.Context, id int64, archiveURL string) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE urls
SET status = 'done', archive_url = ?, submitted = datetime('now'), error = NULL
WHERE id = ?`, archiveURL, id)
	return err
}

func (s *Store) MarkFailed(ctx context.Context, id int64, msg string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE urls SET status = 'failed', error = ? WHERE id = ?`, msg, id)
	return err
}

func (s *Store) RequeueSubmitting(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE urls SET status = 'queued' WHERE status = 'submitting'`)
	return err
}

func (s *Store) NextQueued(ctx context.Context, limit int) ([]URLRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, url, url_type, priority, status, attempts
FROM urls
WHERE status = 'queued'
ORDER BY priority ASC, id ASC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]URLRecord, 0, limit)
	for rows.Next() {
		var rec URLRecord
		if err := rows.Scan(&rec.ID, &rec.URL, &rec.URLType, &rec.Priority, &rec.Status, &rec.Attempts); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) ListByTypes(ctx context.Context, urlTypes ...string) ([]URLRecord, error) {
	if len(urlTypes) == 0 {
		return nil, errors.New("urlTypes required")
	}
	query := `SELECT id, url, url_type, priority, status, attempts FROM urls WHERE url_type IN (`
	args := make([]any, 0, len(urlTypes))
	for i, t := range urlTypes {
		if i > 0 {
			query += ","
		}
		query += "?"
		args = append(args, t)
	}
	query += `) ORDER BY id ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []URLRecord
	for rows.Next() {
		var rec URLRecord
		if err := rows.Scan(&rec.ID, &rec.URL, &rec.URLType, &rec.Priority, &rec.Status, &rec.Attempts); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) SetCrawlState(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO crawl_state(key, value) VALUES(?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) GetCrawlState(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM crawl_state WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (s *Store) HasCrawlState(ctx context.Context, key string) (bool, error) {
	_, ok, err := s.GetCrawlState(ctx, key)
	return ok, err
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM urls`).Scan(&st.Total); err != nil {
		return st, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM urls WHERE status = 'queued'`).Scan(&st.Queued); err != nil {
		return st, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM urls WHERE status = 'submitting'`).Scan(&st.Submitting); err != nil {
		return st, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM urls WHERE status = 'done'`).Scan(&st.Done); err != nil {
		return st, err
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM urls WHERE status = 'failed'`).Scan(&st.Failed); err != nil {
		return st, err
	}
	return st, nil
}

func CrawlStateKey(parts ...string) string {
	return fmt.Sprintf("%s", join(parts...))
}

func join(parts ...string) string {
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for i := 1; i < len(parts); i++ {
		out += ":" + parts[i]
	}
	return out
}

func FormatError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > 1024 {
		return msg[:1024]
	}
	return msg
}

func NowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}
