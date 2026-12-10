package sqlite

import (
	"database/sql"
	"errors"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/world"
	"os"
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

func TestSymlinkedPathSharesTheLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "game.sqlite")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	fileLink := filepath.Join(dir, "file-link.sqlite")
	dirLink := filepath.Join(t.TempDir(), "dir-link")
	if err = os.Symlink(path, fileLink); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if err = os.Symlink(dir, dirLink); err != nil {
		t.Fatal(err)
	}
	for _, alias := range []string{fileLink, filepath.Join(dirLink, "game.sqlite")} {
		if second, err := Open(alias); err == nil {
			second.Close()
			t.Fatalf("%s opened a database another store owns", alias)
		}
	}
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

func TestArchivedWorldsSurviveReopenAndPrune(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.sqlite")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a", "b"} {
		if err = store.SaveWorld(f, []byte("content "+f)); err != nil {
			t.Fatal(err)
		}
	}
	// Archiving the same fingerprint again keeps the first copy.
	if err = store.SaveWorld("a", []byte("other")); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	if store, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if content, err := store.LoadWorld("a"); err != nil || string(content) != "content a" {
		t.Fatal(string(content), err)
	}
	if err = store.PruneWorlds([]string{"b"}); err != nil {
		t.Fatal(err)
	}
	if _, err = store.LoadWorld("a"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("pruned world remained", err)
	}
	if _, err = store.LoadWorld("b"); err != nil {
		t.Fatal(err)
	}
}
