package sqlite

import (
	"database/sql"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/world"
	"path/filepath"
	"testing"
)

func TestSnapshotAndMembershipCommitTogetherAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.sqlite")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.Load("../../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.CreateIdentity(Identity{ID: "alice", Name: "Alice", TokenHash: "hash"}); err != nil {
		t.Fatal(err)
	}
	s := game.New("1234ABCD", w, "alice", "Alice", 0)
	s.Flags["annex-open"] = true
	if err = store.Save(s); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	i, err := store.Lookup("hash")
	if err != nil || i.GameCode != s.Code {
		t.Fatal(i, err)
	}
	states, err := store.Load()
	if err != nil || len(states) != 1 || !states[0].Flags["annex-open"] || states[0].Players[0].Connected {
		t.Fatal(states, err)
	}
	if err = store.Delete(s.Code); err != nil {
		t.Fatal(err)
	}
	i, err = store.Lookup("hash")
	if err != nil || i.GameCode != "" {
		t.Fatal(i, err)
	}
}

func TestSecondOpenOfLiveDatabaseFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.sqlite")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Open(path); err == nil {
		second.Close()
		t.Fatal("a second store opened a database another store owns")
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatalf("database stayed locked after close: %v", err)
	}
	again.Close()
}

func TestLiveDatabaseCanBeBackedUp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "game.sqlite")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.CreateIdentity(Identity{ID: "alice", Name: "Alice", TokenHash: "hash"}); err != nil {
		t.Fatal(err)
	}
	// An outside connection, as a backup tool would use, must not be locked out.
	external, err := sql.Open("sqlite3", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer external.Close()
	backup := filepath.Join(dir, "backup.sqlite")
	if _, err = external.Exec("VACUUM INTO ?", backup); err != nil {
		t.Fatalf("backup of a live database failed: %v", err)
	}
	copied, err := Open(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()
	if i, err := copied.Lookup("hash"); err != nil || i.ID != "alice" {
		t.Fatal("backup is missing committed data", i, err)
	}
}
