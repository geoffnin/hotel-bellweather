package lobby

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/storage/sqlite"
	"hotel-bellweather/internal/world"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type clock struct{ ms atomic.Int64 }

func (c *clock) Now() time.Time { return time.UnixMilli(c.ms.Load()) }

type testPeer struct {
	id       string
	mu       sync.Mutex
	messages []protocol.Message
}

func (p *testPeer) ID() string { return p.id }
func (p *testPeer) Send(m protocol.Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.messages = append(p.messages, m)
}
func (p *testPeer) Close() {}
func setup(t *testing.T) (*Manager, *clock, *sqlite.Store) {
	t.Helper()
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.Open(filepath.Join(t.TempDir(), "test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{}
	manager, err := New(w, store, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := manager.Close(); err != nil {
			t.Error(err)
		}
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	return manager, c, store
}
func handle(t *testing.T, m *Manager, p Peer, r protocol.Request) protocol.SessionView {
	t.Helper()
	v, err := m.Handle(context.Background(), p, r)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func TestEmptyGamePauseResumeAndExpiry(t *testing.T) {
	m, c, _ := setup(t)
	a := &testPeer{id: "a"}
	login := handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, a, protocol.Request{Op: "create"})
	handle(t, m, a, protocol.Request{Op: "command", Text: "start"})
	c.ms.Add(1000)
	if err := m.Disconnect(a); err != nil {
		t.Fatal(err)
	}
	c.ms.Add(game.GraceMS + game.ChimeMS)
	if err := m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	b := &testPeer{id: "b"}
	v := handle(t, m, b, protocol.Request{Op: "resume", Token: login.Token})
	if v.Game.ElapsedMS != 1000+game.GraceMS || v.Game.Paused {
		t.Fatalf("resume: %+v", v.Game)
	}
	c.ms.Add(1000)
	v = handle(t, m, b, protocol.Request{Op: "sync"})
	if v.Game.ElapsedMS != 2000+game.GraceMS {
		t.Fatal(v.Game.ElapsedMS)
	}
	if err := m.Disconnect(b); err != nil {
		t.Fatal(err)
	}
	c.ms.Add(game.RetentionMS)
	if err := m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	v = handle(t, m, &testPeer{id: "c"}, protocol.Request{Op: "resume", Token: login.Token})
	if v.Game != nil {
		t.Fatal("expired game restored")
	}
}
func TestTokensAreHashedAndReplacementDoesNotFreeSeat(t *testing.T) {
	m, _, store := setup(t)
	a := &testPeer{id: "a"}
	login := handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, a, protocol.Request{Op: "create"})
	if _, err := store.Lookup(login.Token); err == nil {
		t.Fatal("raw token stored")
	}
	digest := sha256.Sum256([]byte(login.Token))
	i, err := store.Lookup(hex.EncodeToString(digest[:]))
	if err != nil || i.ID != login.PlayerID {
		t.Fatal(i, err)
	}
	b := &testPeer{id: "b"}
	handle(t, m, b, protocol.Request{Op: "resume", Token: login.Token})
	if err := m.Disconnect(a); err != nil {
		t.Fatal(err)
	}
	v := handle(t, m, b, protocol.Request{Op: "sync"})
	if !v.Game.Self.Connected || len(v.Game.Players) != 1 {
		t.Fatal("replacement lost seat")
	}
}
func TestIncompatibleWorldFailsOnRestore(t *testing.T) {
	m, _, store := setup(t)
	p := &testPeer{id: "a"}
	handle(t, m, p, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, p, protocol.Request{Op: "create"})
	w, err := world.Load("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = New(w, store, &clock{}); err == nil {
		t.Fatal("different content accepted")
	}
}

type failingStore struct {
	Repository
	fail bool
}

func (s *failingStore) Save(state *game.State) error {
	if s.fail {
		return errors.New("disk full")
	}
	return s.Repository.Save(state)
}
func TestPresenceRecoversAfterFailedDisconnectSave(t *testing.T) {
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := &failingStore{Repository: db}
	c := &clock{}
	m, err := New(w, store, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	p := &testPeer{id: "a"}
	login := handle(t, m, p, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, p, protocol.Request{Op: "create"})
	handle(t, m, p, protocol.Request{Op: "command", Text: "start"})
	store.fail = true
	if m.Disconnect(p) == nil {
		t.Fatal("expected failed save")
	}
	store.fail = false
	if err := m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	c.ms.Add(game.GraceMS + 1000)
	if err := m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	v := handle(t, m, &testPeer{id: "b"}, protocol.Request{Op: "resume", Token: login.Token})
	if v.Game.ElapsedMS != game.GraceMS {
		t.Fatal("empty game kept advancing", v.Game.ElapsedMS)
	}
}
