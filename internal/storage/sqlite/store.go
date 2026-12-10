package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"hotel-bellweather/internal/game"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/mattn/go-sqlite3"
)

type Identity struct{ ID, Name, TokenHash, GameCode string }
type Store struct {
	db   *sql.DB
	lock *os.File
}

func Open(path string) (*Store, error) {
	dsn := ":memory:"
	var lock *os.File
	if path != ":memory:" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if err = os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
			return nil, err
		}
		// Resolve symlinks so every path to the same file shares one lock.
		if absolute, err = resolve(absolute); err != nil {
			return nil, err
		}
		// One server owns a database from Open until Close, so a second launch fails here
		// instead of restoring and overwriting newer snapshots. The lock lives in a side
		// file so that external readers such as `sqlite3 .backup` keep working.
		if lock, err = acquire(absolute); err != nil {
			return nil, err
		}
		u := url.URL{Scheme: "file", Path: absolute}
		dsn = u.String()
	}
	db, err := sql.Open("sqlite3", dsn+"?_journal_mode=WAL&_synchronous=FULL&_busy_timeout=5000&_foreign_keys=on")
	if err != nil {
		release(lock)
		return nil, err
	}
	db.SetMaxOpenConns(1)
	fail := func(err error) (*Store, error) { db.Close(); release(lock); return nil, err }
	var version int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fail(err)
	}
	if version > 1 {
		return fail(fmt.Errorf("database schema is newer than this server"))
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS games(code TEXT PRIMARY KEY,snapshot BLOB NOT NULL);
	CREATE TABLE IF NOT EXISTS identities(id TEXT PRIMARY KEY,name TEXT NOT NULL,token_hash TEXT UNIQUE NOT NULL,game_code TEXT NOT NULL DEFAULT '',created_at INTEGER NOT NULL DEFAULT(unixepoch()));
	CREATE TABLE IF NOT EXISTS worlds(fingerprint TEXT PRIMARY KEY,content BLOB NOT NULL);
	PRAGMA user_version=1;`)
	if err != nil {
		return fail(err)
	}
	return &Store{db, lock}, nil
}
func (s *Store) Close() error {
	err := s.db.Close()
	release(s.lock)
	return err
}
func resolve(path string) (string, error) {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	// A new database: resolve its directory, which MkdirAll has created.
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(path)), nil
}
func acquire(database string) (*os.File, error) {
	f, err := openLocked(database + ".lock")
	if err != nil {
		return nil, fmt.Errorf("database %s is in use by another server: %w", database, err)
	}
	return f, nil
}
func release(f *os.File) {
	if f != nil {
		f.Close() // Closing the descriptor drops the lock.
	}
}
func (s *Store) CreateIdentity(i Identity) error {
	_, err := s.db.Exec("INSERT INTO identities(id,name,token_hash) VALUES(?,?,?)", i.ID, i.Name, i.TokenHash)
	return err
}
func (s *Store) Lookup(hash string) (Identity, error) {
	var i Identity
	err := s.db.QueryRow("SELECT id,name,token_hash,game_code FROM identities WHERE token_hash=?", hash).Scan(&i.ID, &i.Name, &i.TokenHash, &i.GameCode)
	return i, err
}
func (s *Store) Load() ([]*game.State, error) {
	rows, err := s.db.Query("SELECT snapshot FROM games")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := []*game.State{}
	for rows.Next() {
		var data []byte
		if err = rows.Scan(&data); err != nil {
			return nil, err
		}
		var state game.State
		if err = json.Unmarshal(data, &state); err != nil {
			return nil, err
		}
		states = append(states, &state)
	}
	return states, rows.Err()
}
func (s *Store) Save(state *game.State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // No-op after a successful Commit.
	if _, err = tx.Exec("INSERT INTO games VALUES(?,?) ON CONFLICT(code) DO UPDATE SET snapshot=excluded.snapshot", state.Code, data); err != nil {
		return err
	}
	for _, p := range state.Players {
		if _, err = tx.Exec("UPDATE identities SET game_code=? WHERE id=?", state.Code, p.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Store) Delete(code string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // No-op after a successful Commit.
	if _, err = tx.Exec("UPDATE identities SET game_code='' WHERE game_code=?", code); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM games WHERE code=?", code); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Prune(protectedIDs []string) error {
	query := "DELETE FROM identities WHERE game_code='' AND created_at < unixepoch()-86400"
	args := make([]any, len(protectedIDs))
	if len(protectedIDs) > 0 {
		query += " AND id NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(protectedIDs)), ",") + ")"
		for i, id := range protectedIDs {
			args[i] = id
		}
	}
	_, err := s.db.Exec(query, args...)
	return err
}

// SaveWorld archives world content under its fingerprint. Older servers ignore this table, so
// adding it keeps schema version 1 and a rollback can still open the database.
func (s *Store) SaveWorld(fingerprint string, content []byte) error {
	_, err := s.db.Exec("INSERT INTO worlds VALUES(?,?) ON CONFLICT(fingerprint) DO NOTHING", fingerprint, content)
	return err
}

// LoadWorld returns archived content, or sql.ErrNoRows when none was kept.
func (s *Store) LoadWorld(fingerprint string) ([]byte, error) {
	var content []byte
	err := s.db.QueryRow("SELECT content FROM worlds WHERE fingerprint=?", fingerprint).Scan(&content)
	return content, err
}

// PruneWorlds deletes archived content that no listed fingerprint still needs.
func (s *Store) PruneWorlds(keep []string) error {
	query := "DELETE FROM worlds"
	args := make([]any, len(keep))
	if len(keep) > 0 {
		query += " WHERE fingerprint NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(keep)), ",") + ")"
		for i, f := range keep {
			args[i] = f
		}
	}
	_, err := s.db.Exec(query, args...)
	return err
}
