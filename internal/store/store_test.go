package store_test

import (
	"context"
	"errors"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/store"
	"hotel-bellweather/internal/store/storetest"
	"hotel-bellweather/internal/world"
	"strings"
	"testing"
	"time"
)

func reopen(t *testing.T, s *store.Store, config store.Config) *store.Store {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return storetest.Open(t, config)
}

func TestSnapshotAndMembershipSaveTogetherAndReopen(t *testing.T) {
	config := storetest.Config(t)
	s := storetest.Open(t, config)
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.CreateIdentity(store.Identity{ID: "alice", Name: "Alice", TokenHash: "hash"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Lookup("other"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("unknown token", err)
	}
	state := game.New("1234ABCD", w, "alice", "Alice", 0)
	state.Flags["annex-open"] = true
	if err = s.Save(state); err != nil {
		t.Fatal(err)
	}
	s = reopen(t, s, config)
	i, err := s.Lookup("hash")
	if err != nil || i.ID != "alice" || i.Name != "Alice" || i.GameCode != state.Code {
		t.Fatal(i, err)
	}
	states, err := s.Load()
	if err != nil || len(states) != 1 || !states[0].Flags["annex-open"] || states[0].Players[0].Connected {
		t.Fatal(states, err)
	}
	if err = s.Delete(state.Code); err != nil {
		t.Fatal(err)
	}
	i, err = s.Lookup("hash")
	if err != nil || i.GameCode != "" {
		t.Fatal(i, err)
	}
	if states, err = s.Load(); err != nil || len(states) != 0 {
		t.Fatal(states, err)
	}
}

func TestDeploymentsAreSeparate(t *testing.T) {
	a := storetest.Open(t, storetest.Config(t))
	b := storetest.Open(t, storetest.Config(t))
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	if err = a.CreateIdentity(store.Identity{ID: "alice", Name: "Alice", TokenHash: "hash"}); err != nil {
		t.Fatal(err)
	}
	if err = a.Save(game.New("1234ABCD", w, "alice", "Alice", 0)); err != nil {
		t.Fatal(err)
	}
	if states, err := b.Load(); err != nil || len(states) != 0 {
		t.Fatal("another deployment's games leaked", states, err)
	}
	if _, err := b.Lookup("hash"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("another deployment's identity leaked", err)
	}
}

func TestSecondServerWaitsForTheLease(t *testing.T) {
	config := storetest.Config(t)
	first := storetest.Open(t, config)
	if second, err := store.Open(context.Background(), config); err == nil {
		second.Close()
		t.Fatal("a second store opened a deployment another store holds")
	} else if !strings.Contains(err.Error(), "in use by another server") {
		t.Fatal(err)
	}
	// A server that waits gets the lease once the first one closes.
	go func() {
		time.Sleep(500 * time.Millisecond)
		_ = first.Close()
	}()
	config.LeaseWait = 10 * time.Second
	storetest.Open(t, config)
}

func TestCrashedServersLeaseExpires(t *testing.T) {
	config := storetest.Config(t)
	crashed := storetest.Open(t, config)
	// Simulate a crash: the lease is never renewed or released. Close is deferred to cleanup.
	crashed.StopRenewing()
	config.LeaseWait = 3 * config.LeaseTTL
	started := time.Now()
	next := storetest.Open(t, config)
	if time.Since(started) > 2*config.LeaseTTL {
		t.Fatal("waited longer than the lease")
	}
	// The crashed server can no longer write, so it can't overwrite the new owner's games.
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	if err = next.CreateIdentity(store.Identity{ID: "alice", Name: "Alice", TokenHash: "hash"}); err != nil {
		t.Fatal(err)
	}
	if err = crashed.Save(game.New("1234ABCD", w, "alice", "Alice", 0)); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatal("a server without the lease saved a game", err)
	}
	select {
	case <-crashed.Lost():
	default:
		t.Fatal("losing the lease did not signal the server to stop")
	}
	if err = next.Save(game.New("1234ABCD", w, "alice", "Alice", 0)); err != nil {
		t.Fatal(err)
	}
}

func TestPruneKeepsSeatedAndProtectedIdentities(t *testing.T) {
	s := storetest.Open(t, storetest.Config(t))
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().Add(-25 * time.Hour)
	for _, id := range []string{"seated", "online", "stale"} {
		if err = s.CreateIdentityAt(store.Identity{ID: id, Name: id, TokenHash: id}, day); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.CreateIdentity(store.Identity{ID: "new", Name: "new", TokenHash: "new"}); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(game.New("1234ABCD", w, "seated", "seated", 0)); err != nil {
		t.Fatal(err)
	}
	if err = s.Prune([]string{"online"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"seated", "online", "new"} {
		if _, err = s.Lookup(id); err != nil {
			t.Fatal(id, err)
		}
	}
	if _, err = s.Lookup("stale"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("stale identity remained", err)
	}
}

func TestArchivedWorldsSurviveReopenAndPrune(t *testing.T) {
	config := storetest.Config(t)
	s := storetest.Open(t, config)
	for _, f := range []string{"a", "b"} {
		if err := s.SaveWorld(f, []byte("content "+f)); err != nil {
			t.Fatal(err)
		}
	}
	// Archiving the same fingerprint again keeps the first copy.
	if err := s.SaveWorld("a", []byte("other")); err != nil {
		t.Fatal(err)
	}
	s = reopen(t, s, config)
	if content, err := s.LoadWorld("a"); err != nil || string(content) != "content a" {
		t.Fatal(string(content), err)
	}
	if err := s.PruneWorlds([]string{"b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadWorld("a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("pruned world remained", err)
	}
	if _, err := s.LoadWorld("b"); err != nil {
		t.Fatal(err)
	}
}
