// Package store persists snapshots of normalized records in SQLite (pure Go, no cgo).
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"rvq/internal/model"
)

type Snap struct {
	ID         string
	ASN        uint32
	TS         time.Time
	Source     string // api | mrt
	Collectors []string
}

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS snapshots(id TEXT PRIMARY KEY, asn INTEGER NOT NULL, ts TEXT NOT NULL, source TEXT NOT NULL, collectors TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS records(
  snap_id TEXT NOT NULL REFERENCES snapshots(id), ts TEXT NOT NULL, collector TEXT NOT NULL, peer_asn INTEGER NOT NULL, peer_ip TEXT NOT NULL,
  prefix TEXT NOT NULL, origin_asn INTEGER NOT NULL, as_path TEXT NOT NULL, communities TEXT NOT NULL,
  UNIQUE(snap_id, collector, peer_ip, prefix));
CREATE INDEX IF NOT EXISTS snap_asn ON snapshots(asn, ts);`

// DefaultPath is <user cache dir>/rvq/rvq.db.
func DefaultPath() string {
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "rvq", "rvq.db")
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// Insert stores a snapshot and its records in one transaction (all or nothing).
func (s *Store) Insert(ctx context.Context, sn Snap, recs []model.Record) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cols, _ := json.Marshal(sn.Collectors)
	if _, err := tx.ExecContext(ctx, `INSERT INTO snapshots VALUES(?,?,?,?,?)`, sn.ID, sn.ASN, ts(sn.TS), sn.Source, string(cols)); err != nil {
		return err
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO records VALUES(?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, r := range recs {
		path, _ := json.Marshal(r.ASPath)
		cm, _ := json.Marshal(r.Communities)
		if _, err := st.ExecContext(ctx, sn.ID, ts(r.TS), r.Collector, r.PeerASN, r.PeerIP, r.Prefix, r.OriginASN, string(path), string(cm)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Snapshots lists an ASN's snapshots oldest first.
func (s *Store) Snapshots(ctx context.Context, asn uint32) ([]Snap, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, asn, ts, source, collectors FROM snapshots WHERE asn=? ORDER BY ts, id`, asn)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Snap
	for rows.Next() {
		var sn Snap
		var t, cols string
		if err := rows.Scan(&sn.ID, &sn.ASN, &t, &sn.Source, &cols); err != nil {
			return nil, err
		}
		if sn.TS, err = time.Parse(time.RFC3339Nano, t); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(cols), &sn.Collectors)
		out = append(out, sn)
	}
	return out, rows.Err()
}

func (s *Store) Load(ctx context.Context, snapID string) ([]model.Record, error) {
	var source string
	if err := s.db.QueryRowContext(ctx, `SELECT source FROM snapshots WHERE id=?`, snapID).Scan(&source); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT ts, collector, peer_asn, peer_ip, prefix, origin_asn, as_path, communities FROM records WHERE snap_id=?`, snapID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Record
	for rows.Next() {
		r := model.Record{Source: source}
		var t, path, cm string
		if err := rows.Scan(&t, &r.Collector, &r.PeerASN, &r.PeerIP, &r.Prefix, &r.OriginASN, &path, &cm); err != nil {
			return nil, err
		}
		if r.TS, err = time.Parse(time.RFC3339Nano, t); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(path), &r.ASPath)
		json.Unmarshal([]byte(cm), &r.Communities)
		out = append(out, r)
	}
	return out, rows.Err()
}
