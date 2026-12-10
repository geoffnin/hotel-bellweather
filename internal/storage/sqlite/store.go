package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	_ "github.com/mattn/go-sqlite3"
	"hotel-bellweather/internal/game"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Identity struct{ ID, Name, TokenHash, GameCode string }
type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	dsn := ":memory:"
	if path != ":memory:" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if err = os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
			return nil, err
		}
		u := url.URL{Scheme: "file", Path: absolute}
		dsn = u.String()
	}
	// Exclusive locking keeps the file owned by one server process from Open until Close,
	// so a second launch fails here instead of restoring and overwriting newer snapshots.
	db, err := sql.Open("sqlite3", dsn+"?_locking_mode=EXCLUSIVE&_journal_mode=WAL&_synchronous=FULL&_busy_timeout=5000&_foreign_keys=on")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	fail := func(err error) (*Store, error) { db.Close(); return nil, err }
	var version int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fail(fmt.Errorf("open database (is another server using it?): %w", err))
	}
	if version > 1 {
		return fail(fmt.Errorf("database schema is newer than this server"))
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS games(code TEXT PRIMARY KEY,snapshot BLOB NOT NULL);
	CREATE TABLE IF NOT EXISTS identities(id TEXT PRIMARY KEY,name TEXT NOT NULL,token_hash TEXT UNIQUE NOT NULL,game_code TEXT NOT NULL DEFAULT '',created_at INTEGER NOT NULL DEFAULT(unixepoch()));
	PRAGMA user_version=1;`)
	if err != nil {
		return fail(err)
	}
	return &Store{db}, nil
}
func (s *Store) Close() error { return s.db.Close() }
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
	defer tx.Rollback()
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
	defer tx.Rollback()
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
