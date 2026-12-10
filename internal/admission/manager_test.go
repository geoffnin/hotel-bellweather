package admission

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/store"
	"hotel-bellweather/internal/store/storetest"
	"hotel-bellweather/internal/world"
	"os"
	"path/filepath"
	"strings"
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
func setup(t *testing.T) (*Manager, *clock, *store.Store) {
	t.Helper()
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	store, err := open(t)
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

// editedWorld copies the observatory and changes the car's description, giving new content.
func editedWorld(t *testing.T) *world.World {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"world.json", "car.json", "observatory.json"} {
		data, err := os.ReadFile(filepath.Join("../../tests/worlds/observatory", name))
		if err != nil {
			t.Fatal(err)
		}
		data = bytes.ReplaceAll(data, []byte("TEST CAR: four seats"), []byte("EDITED CAR: four seats"))
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	w, err := world.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return w
}
func TestSavedGamesKeepTheirWorldAfterContentChanges(t *testing.T) {
	m, c, store := setup(t)
	a := &testPeer{id: "a"}
	login := handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	old := handle(t, m, a, protocol.Request{Op: "create"})
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	edited := editedWorld(t)
	restarted, err := New(edited, store, c)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	resumed := handle(t, restarted, &testPeer{id: "a2"}, protocol.Request{Op: "resume", Token: login.Token})
	if resumed.Game.Code != old.Game.Code || !strings.Contains(resumed.Game.Room.Description, "TEST CAR") {
		t.Fatalf("saved game lost its content: %+v", resumed.Game.Room)
	}
	// Joining the old game shows its original content too.
	b := &testPeer{id: "b"}
	handle(t, restarted, b, protocol.Request{Op: "login", Name: "Bob"})
	joined := handle(t, restarted, b, protocol.Request{Op: "join", Code: old.Game.Code})
	if !strings.Contains(joined.Game.Room.Description, "TEST CAR") {
		t.Fatalf("joiner saw new content: %+v", joined.Game.Room)
	}
	d := &testPeer{id: "d"}
	handle(t, restarted, d, protocol.Request{Op: "login", Name: "Dana"})
	fresh := handle(t, restarted, d, protocol.Request{Op: "create"})
	if !strings.Contains(fresh.Game.Room.Description, "EDITED CAR") {
		t.Fatalf("new game used old content: %+v", fresh.Game.Room)
	}
}
func TestExpiredGamesReleaseTheirWorld(t *testing.T) {
	m, c, db := setup(t)
	a := &testPeer{id: "a"}
	handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	old := handle(t, m, a, protocol.Request{Op: "create"})
	if err := m.Disconnect(a); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	states, err := db.Load()
	if err != nil || len(states) != 1 {
		t.Fatal(states, err)
	}
	fingerprint := states[0].World
	edited := editedWorld(t)
	c.ms.Add(game.RetentionMS)
	restarted, err := New(edited, db, c)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if _, err = db.LoadWorld(fingerprint); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired game %s kept its world: %v", old.Game.Code, err)
	}
	if _, err = db.LoadWorld(edited.Fingerprint); err != nil {
		t.Fatal(err)
	}
}

type forgetfulStore struct{ Repository }

func (forgetfulStore) LoadWorld(string) ([]byte, error) { return nil, store.ErrNotFound }
func TestSavedGameWithoutArchivedWorldFailsOnRestore(t *testing.T) {
	m, _, store := setup(t)
	p := &testPeer{id: "a"}
	handle(t, m, p, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, p, protocol.Request{Op: "create"})
	if _, err := New(editedWorld(t), forgetfulStore{store}, &clock{}); err == nil {
		t.Fatal("restored a game without its content")
	}
}

type failingStore struct {
	Repository
	fail     bool
	failCode string
}

func (s *failingStore) Save(state *game.State) error {
	if s.fail || (s.failCode != "" && state.Code == s.failCode) {
		return errors.New("disk full")
	}
	return s.Repository.Save(state)
}
func TestPresenceRecoversAfterFailedDisconnectSave(t *testing.T) {
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	db, err := open(t)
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
func TestRestoreCheckpointsFirstEmptyTime(t *testing.T) {
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	db, err := open(t)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.CreateIdentity(store.Identity{ID: "alice", Name: "Alice", TokenHash: "alice"}); err != nil {
		t.Fatal(err)
	}
	// A snapshot saved while occupied has no empty time, as after a crash.
	if err = db.Save(game.New("1234ABCD", w, "alice", "Alice", 0)); err != nil {
		t.Fatal(err)
	}
	c := &clock{}
	if _, err = New(w, db, c); err != nil {
		t.Fatal(err)
	}
	// Crash again without a shutdown checkpoint, then restart after the retention period.
	c.ms.Add(game.RetentionMS)
	if _, err = New(w, db, c); err != nil {
		t.Fatal(err)
	}
	states, err := db.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 0 {
		t.Fatal("second crash renewed the retention period")
	}
}
func TestTickContinuesPastFailedGame(t *testing.T) {
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	db, err := open(t)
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
	codes := []string{}
	for _, id := range []string{"a", "b"} {
		p := &testPeer{id: id}
		handle(t, m, p, protocol.Request{Op: "login", Name: id})
		v := handle(t, m, p, protocol.Request{Op: "create"})
		codes = append(codes, v.Game.Code)
		if err := m.Disconnect(p); err != nil {
			t.Fatal(err)
		}
	}
	store.failCode = codes[0]
	c.ms.Add(game.RetentionMS)
	if err := m.Tick(context.Background()); err == nil {
		t.Fatal("expected the failing game's error")
	}
	m.mu.RLock()
	_, failed := m.games[codes[0]]
	_, healthy := m.games[codes[1]]
	m.mu.RUnlock()
	if !failed || healthy {
		t.Fatalf("failing game kept=%v, healthy game kept=%v", failed, healthy)
	}
	store.failCode = ""
	if err := m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	m.mu.RLock()
	remaining := len(m.games)
	m.mu.RUnlock()
	if remaining != 0 {
		t.Fatal("retry tick did not expire the failed game")
	}
}
func TestStartAndJoinAreTheOnlyWaysIntoAGame(t *testing.T) {
	m, _, _ := setup(t)
	host, guest := &testPeer{id: "host"}, &testPeer{id: "guest"}
	handle(t, m, host, protocol.Request{Op: "login", Name: "Host"})
	handle(t, m, guest, protocol.Request{Op: "login", Name: "Guest"})
	var known *protocol.Error
	if _, err := m.Handle(context.Background(), guest, protocol.Request{Op: "command", Text: "look"}); !errors.As(err, &known) || known.Code != "NOT_IN_GAME" {
		t.Fatalf("command before joining: %v", err)
	}
	if v := handle(t, m, guest, protocol.Request{Op: "sync"}); v.Game != nil {
		t.Fatalf("sync before joining returned a game: %+v", v.Game)
	}
	if _, err := m.Handle(context.Background(), guest, protocol.Request{Op: "join", Code: "00000000"}); !errors.As(err, &known) || known.Code != "NO_GAME" {
		t.Fatalf("join with unknown invite: %v", err)
	}
	started := handle(t, m, host, protocol.Request{Op: "create"})
	if started.Game == nil || started.Game.Code == "" {
		t.Fatal("Start Game did not return an invite code")
	}
	joined := handle(t, m, guest, protocol.Request{Op: "join", Code: started.Game.Code})
	if joined.Game == nil || joined.Game.Code != started.Game.Code || len(joined.Game.Players) != 2 {
		t.Fatalf("Join Game did not seat the guest: %+v", joined.Game)
	}
}
func TestMovesSaveOnCheckpointAndLeave(t *testing.T) {
	w, err := world.Load("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	db, err := open(t)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := &clock{}
	m, err := New(w, db, c)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	saved := func() *game.State {
		t.Helper()
		states, err := db.Load()
		if err != nil || len(states) != 1 {
			t.Fatal(err, len(states))
		}
		return states[0]
	}
	a, b := &testPeer{id: "a"}, &testPeer{id: "b"}
	alice := handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"}).PlayerID
	code := handle(t, m, a, protocol.Request{Op: "create"}).Game.Code
	handle(t, m, b, protocol.Request{Op: "login", Name: "Bob"})
	handle(t, m, b, protocol.Request{Op: "join", Code: code})
	if len(saved().Players) != 2 {
		t.Fatal("join was not saved at once")
	}
	handle(t, m, a, protocol.Request{Op: "command", Text: "start"})
	if saved().Phase != "car" {
		t.Fatal("a move was saved before the checkpoint")
	}
	if err = m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if saved().Phase != "car" {
		t.Fatal("checkpoint saved before it was due")
	}
	c.ms.Add(game.SaveMS)
	if err = m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if saved().Phase != "hotel" {
		t.Fatal("checkpoint did not save the move")
	}
	handle(t, m, a, protocol.Request{Op: "command", Text: "take coin"})
	if err = m.Disconnect(a); err != nil {
		t.Fatal(err)
	}
	if saved().Locations["coin"] != "player:"+alice {
		t.Fatal("leaving did not save the move")
	}
}

func open(t *testing.T) (*store.Store, error) {
	t.Helper()
	return storetest.Open(t, storetest.Config(t)), nil
}
