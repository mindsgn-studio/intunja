package engine

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// Simple SQLite-based persister prototype.
type Persister struct {
	db *sql.DB
}

// NewPersister opens (or creates) the SQLite database at path.
// Use ":memory:" for an in-memory DB for tests.
func NewPersister(dsn string) (*Persister, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer at a time; a single connection serializes
	// access instead of surfacing SQLITE_BUSY under concurrent use.
	db.SetMaxOpenConns(1)
	p := &Persister{db: db}
	if err := p.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return p, nil
}

func (p *Persister) Close() error {
	if p.db == nil {
		return nil
	}
	return p.db.Close()
}

func (p *Persister) initSchema() error {
	schema := `
CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT
);
CREATE TABLE IF NOT EXISTS torrents (
  infohash TEXT PRIMARY KEY,
  name TEXT,
  magnet TEXT,
  torrent_path TEXT,
  desired_state TEXT,
  destination TEXT NOT NULL DEFAULT '',
  files_state TEXT NOT NULL DEFAULT '',
  added_at DATETIME,
  updated_at DATETIME
);
`
	if _, err := p.db.Exec(schema); err != nil {
		return err
	}
	// Migrate databases created before destination and file selection were stored.
	for _, col := range []struct{ name, decl string }{
		{"destination", "TEXT NOT NULL DEFAULT ''"},
		{"files_state", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := p.ensureColumn("torrents", col.name, col.decl); err != nil {
			return err
		}
	}
	return nil
}

func (p *Persister) ensureColumn(table, column, decl string) error {
	rows, err := p.db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	if found {
		return nil
	}
	_, err = p.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, decl))
	return err
}

func (p *Persister) UpsertTorrent(infohash, name, magnet, torrentPath, desiredState string) error {
	now := time.Now().UTC()
	// Never overwrite a stored magnet/torrent_path (or name) with an empty
	// value: callers that only know the infohash upsert with empty strings.
	_, err := p.db.Exec(`INSERT INTO torrents(infohash,name,magnet,torrent_path,desired_state,added_at,updated_at)
VALUES(?,?,?,?,?,?,?)
ON CONFLICT(infohash) DO UPDATE SET
  name=CASE WHEN excluded.name <> '' THEN excluded.name ELSE torrents.name END,
  magnet=CASE WHEN excluded.magnet <> '' THEN excluded.magnet ELSE torrents.magnet END,
  torrent_path=CASE WHEN excluded.torrent_path <> '' THEN excluded.torrent_path ELSE torrents.torrent_path END,
  desired_state=excluded.desired_state,
  updated_at=excluded.updated_at`, infohash, name, magnet, torrentPath, desiredState, now, now)
	if err != nil {
		return fmt.Errorf("upsert torrent: %w", err)
	}
	return nil
}

func (p *Persister) SetTorrentDestination(infohash, destination string) error {
	_, err := p.db.Exec(`UPDATE torrents SET destination = ?, updated_at = ? WHERE infohash = ?`, destination, time.Now().UTC(), infohash)
	if err != nil {
		return fmt.Errorf("set torrent destination: %w", err)
	}
	return nil
}

func (p *Persister) SetTorrentFileStates(infohash, states string) error {
	_, err := p.db.Exec(`UPDATE torrents SET files_state = ?, updated_at = ? WHERE infohash = ?`, states, time.Now().UTC(), infohash)
	if err != nil {
		return fmt.Errorf("set torrent file states: %w", err)
	}
	return nil
}

func (p *Persister) GetAllTorrents() ([]map[string]string, error) {
	rows, err := p.db.Query(`SELECT infohash,name,magnet,torrent_path,desired_state,destination,files_state FROM torrents`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []map[string]string
	for rows.Next() {
		var infohash, name, magnet, torrentPath, desiredState, destination, filesState sql.NullString
		if err := rows.Scan(&infohash, &name, &magnet, &torrentPath, &desiredState, &destination, &filesState); err != nil {
			return nil, err
		}
		m := map[string]string{}
		if infohash.Valid {
			m["infohash"] = infohash.String
		}
		if name.Valid {
			m["name"] = name.String
		}
		if magnet.Valid {
			m["magnet"] = magnet.String
		}
		if torrentPath.Valid {
			m["torrent_path"] = torrentPath.String
		}
		if desiredState.Valid {
			m["desired_state"] = desiredState.String
		}
		if destination.Valid && destination.String != "" {
			m["destination"] = destination.String
		}
		if filesState.Valid && filesState.String != "" {
			m["files_state"] = filesState.String
		}
		out = append(out, m)
	}
	return out, nil
}

func (p *Persister) DeleteTorrent(infohash string) error {
	_, err := p.db.Exec(`DELETE FROM torrents WHERE infohash = ?`, infohash)
	if err != nil {
		return fmt.Errorf("delete torrent: %w", err)
	}
	return nil
}
