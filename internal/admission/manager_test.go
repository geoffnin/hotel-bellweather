package admission

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/protocol"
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
func setup(t *testing.T) (*Manager, *clock) {
	t.Helper()
	w, _, err := game.Compile("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{}
	manager := New(c, w)
	t.Cleanup(manager.Close)
	return manager, c
}
func handle(t *testing.T, m *Manager, p Peer, r protocol.Request) protocol.SessionView {
	t.Helper()
	v, err := m.Handle(context.Background(), p, r)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func fails(t *testing.T, m *Manager, p Peer, r protocol.Request, want string) {
	t.Helper()
	_, err := m.Handle(context.Background(), p, r)
	var known *protocol.Error
	if !errors.As(err, &known) || known.Code != want {
		t.Fatalf("%s: want %s, got %v", r.Op, want, err)
	}
}
func TestEmptyGamePauseResumeAndExpiry(t *testing.T) {
	m, c := setup(t)
	a := &testPeer{id: "a"}
	login := handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, a, protocol.Request{Op: "create"})
	handle(t, m, a, protocol.Request{Op: "command", Text: "start"})
	c.ms.Add(1000)
	if err := m.Disconnect(a); err != nil {
		t.Fatal(err)
	}
	c.ms.Add(game.GraceMS + 300_000)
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
	m, _ := setup(t)
	a := &testPeer{id: "a"}
	login := handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, a, protocol.Request{Op: "create"})
	digest := sha256.Sum256([]byte(login.Token))
	m.mu.RLock()
	_, raw := m.accounts[login.Token]
	account := m.accounts[hex.EncodeToString(digest[:])]
	m.mu.RUnlock()
	if raw {
		t.Fatal("raw token kept")
	}
	if account == nil || account.ID != login.PlayerID {
		t.Fatal(account)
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

func TestStartAndJoinAreTheOnlyWaysIntoAGame(t *testing.T) {
	m, _ := setup(t)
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
func TestIdentitiesWithoutSeatsExpireAfterADay(t *testing.T) {
	m, c := setup(t)
	seated, idle := &testPeer{id: "seated"}, &testPeer{id: "idle"}
	seatedLogin := handle(t, m, seated, protocol.Request{Op: "login", Name: "Seated"})
	handle(t, m, seated, protocol.Request{Op: "create"})
	idleLogin := handle(t, m, idle, protocol.Request{Op: "login", Name: "Idle"})
	lingering := &testPeer{id: "lingering"}
	lingeringLogin := handle(t, m, lingering, protocol.Request{Op: "login", Name: "Lingering"})
	// The seated player stays connected, so their game doesn't expire either.
	if err := m.Disconnect(idle); err != nil {
		t.Fatal(err)
	}
	c.ms.Add(IdentityTTL)
	if err := m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	fails(t, m, &testPeer{id: "x"}, protocol.Request{Op: "resume", Token: idleLogin.Token}, "INVALID_TOKEN")
	// Staying online kept the lingering identity past a day; once it drops, it's expired
	// at once, without waiting for the next sweep.
	if err := m.Disconnect(lingering); err != nil {
		t.Fatal(err)
	}
	fails(t, m, &testPeer{id: "z"}, protocol.Request{Op: "resume", Token: lingeringLogin.Token}, "INVALID_TOKEN")
	if v := handle(t, m, &testPeer{id: "y"}, protocol.Request{Op: "resume", Token: seatedLogin.Token}); v.Game == nil {
		t.Fatal("a seated identity expired")
	}
}
func TestDrainRefusesNewPlayersAndGames(t *testing.T) {
	m, _ := setup(t)
	host, guest, idle := &testPeer{id: "host"}, &testPeer{id: "guest"}, &testPeer{id: "idle"}
	handle(t, m, host, protocol.Request{Op: "login", Name: "Host"})
	code := handle(t, m, host, protocol.Request{Op: "create"}).Game.Code
	guestLogin := handle(t, m, guest, protocol.Request{Op: "login", Name: "Guest"})
	handle(t, m, guest, protocol.Request{Op: "join", Code: code})
	idleLogin := handle(t, m, idle, protocol.Request{Op: "login", Name: "Idle"})
	deadline := time.Now().Add(130 * time.Second)
	m.Drain(deadline)
	if handle(t, m, host, protocol.Request{Op: "sync"}).Game.AcceptingPlayers {
		t.Fatal("draining game advertised an open seat")
	}
	if !m.Playing("host") || !m.Playing("guest") || m.Playing("idle") || m.Playing("unknown") {
		t.Fatal("Playing reports the wrong connections")
	}
	fails(t, m, &testPeer{id: "new"}, protocol.Request{Op: "login", Name: "Late"}, "DRAINING")
	fails(t, m, idle, protocol.Request{Op: "create"}, "DRAINING")
	fails(t, m, idle, protocol.Request{Op: "join", Code: code}, "DRAINING")
	// Players in a game keep playing, and a dropped player can still reclaim their seat.
	handle(t, m, host, protocol.Request{Op: "command", Text: "look"})
	if err := m.Disconnect(guest); err != nil {
		t.Fatal(err)
	}
	guest2 := &testPeer{id: "guest2"}
	if v := handle(t, m, guest2, protocol.Request{Op: "resume", Token: guestLogin.Token}); v.Game == nil {
		t.Fatal("resume lost the seat while draining")
	}
	// Only seated players can come back.
	fails(t, m, &testPeer{id: "idle2"}, protocol.Request{Op: "resume", Token: idleLogin.Token}, "DRAINING")
	notices := 0
	for _, p := range []*testPeer{host, guest, idle, guest2} {
		p.mu.Lock()
		for _, msg := range p.messages {
			if msg.Kind == "draining" {
				notices++
				// The notice gives the real deadline, not an assumed default, and says
				// the game won't survive.
				if msg.Deadline != deadline.UnixMilli() || !strings.Contains(msg.Text, "up to 2 minutes") || !strings.Contains(msg.Text, "progress is lost") {
					t.Fatalf("draining notice: %+v", msg)
				}
			}
		}
		p.mu.Unlock()
	}
	if notices != 3 {
		t.Fatalf("%d draining notices, want one per seated player and one on resume", notices)
	}
}

func (p *testPeer) panes() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var kinds []string
	for _, m := range p.messages {
		if m.Pane != nil {
			kinds = append(kinds, m.Type)
		}
	}
	return kinds
}

func TestNewConnectionsGetTheirPanes(t *testing.T) {
	m, _ := setup(t)
	a := &testPeer{id: "a"}
	login := handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, a, protocol.Request{Op: "create"})
	// The observatory has no plots, so there's a room pane and no map.
	if got := a.panes(); len(got) != 2 || got[0] != "room" || got[1] != "vocab" {
		t.Fatalf("on create: %v", got)
	}
	handle(t, m, a, protocol.Request{Op: "sync"})
	if got := a.panes(); len(got) != 2 {
		t.Fatalf("an unchanged pane was sent again: %v", got)
	}
	b := &testPeer{id: "b"}
	handle(t, m, b, protocol.Request{Op: "resume", Token: login.Token})
	if got := b.panes(); len(got) != 2 || got[0] != "room" {
		t.Fatalf("on resume: %v", got)
	}
}

func TestPickAWorld(t *testing.T) {
	observatory, _, err := game.Compile("../../tests/worlds/observatory")
	if err != nil {
		t.Fatal(err)
	}
	hotel, _, err := game.Compile("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	m := New(&clock{}, observatory, hotel)
	t.Cleanup(m.Close)
	a, b := &testPeer{id: "a"}, &testPeer{id: "b"}
	v := handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	if len(v.Worlds) != 2 || v.Worlds[0].ID != "observatory" || v.Worlds[1] != (protocol.WorldInfo{ID: "hotel", Name: "Hotel Bellweather"}) {
		t.Fatalf("worlds: %+v", v.Worlds)
	}
	fails(t, m, a, protocol.Request{Op: "create", World: "atlantis"}, "NO_WORLD")
	if v := handle(t, m, a, protocol.Request{Op: "create", World: "hotel"}); v.Game.World.ID != "hotel" || v.Game.Room.ID != "car" {
		t.Fatalf("the hotel game: %+v", v.Game)
	}
	handle(t, m, b, protocol.Request{Op: "login", Name: "Bob"})
	if v := handle(t, m, b, protocol.Request{Op: "create"}); v.Game.World.ID != "observatory" {
		t.Fatalf("no world named plays the first: %+v", v.Game.World)
	}
}

func TestLeaveAFinishedGame(t *testing.T) {
	w, _, err := game.Compile("../../worlds/kings-road")
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{}
	m := New(c, w)
	t.Cleanup(m.Close)
	a, b := &testPeer{id: "a"}, &testPeer{id: "b"}
	handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	bob := handle(t, m, b, protocol.Request{Op: "login", Name: "Bob"})
	v := handle(t, m, a, protocol.Request{Op: "create"})
	handle(t, m, b, protocol.Request{Op: "join", Code: v.Game.Code})
	handle(t, m, a, protocol.Request{Op: "command", Text: "start"})
	c.ms.Add(60_000) // the opening plays out
	for _, step := range kingsRoadWin {
		handle(t, m, a, protocol.Request{Op: "command", Text: step})
	}
	if v := handle(t, m, b, protocol.Request{Op: "sync"}); v.Game.Phase != "finished" {
		t.Fatalf("phase: %s", v.Game.Phase)
	}
	handle(t, m, b, protocol.Request{Op: "command", Text: "look"})
	handle(t, m, b, protocol.Request{Op: "command", Text: "say well done"})
	fails(t, m, b, protocol.Request{Op: "command", Text: "north"}, "FINISHED")
	if v := handle(t, m, a, protocol.Request{Op: "leave"}); v.Game != nil {
		t.Fatalf("still in the game: %+v", v.Game)
	}
	fails(t, m, a, protocol.Request{Op: "command", Text: "look"}, "NOT_IN_GAME")
	// Alice is still online, but only Bob's absence keeps the game around.
	if err := m.Disconnect(b); err != nil {
		t.Fatal(err)
	}
	c.ms.Add(game.RetentionMS)
	if err := m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := handle(t, m, &testPeer{id: "b2"}, protocol.Request{Op: "resume", Token: bob.Token}); v.Game != nil {
		t.Fatal("finished game kept after everyone left")
	}
	if v := handle(t, m, a, protocol.Request{Op: "create"}); v.Game == nil {
		t.Fatal("couldn't start another game")
	}
}

type remotePeer struct{ testPeer }

func (p *remotePeer) Remote() bool { return true }

func TestSharedGamesAndRemotePlayers(t *testing.T) {
	m, _ := setup(t)
	host := &testPeer{id: "host"}
	handle(t, m, host, protocol.Request{Op: "login", Name: "Host"})
	code := handle(t, m, host, protocol.Request{Op: "create"}).Game.Code
	fails(t, m, host, protocol.Request{Op: "share"}, "NO_RELAY")
	shares := 0
	m.Share = func(_ context.Context, game string) (string, error) {
		if game != code {
			t.Errorf("shared %s, want %s", game, code)
		}
		shares++
		return "BELL7KQ9", nil
	}
	if v := handle(t, m, host, protocol.Request{Op: "share"}); v.Game.Online != "BELL7KQ9" {
		t.Fatalf("share: %+v", v.Game)
	}
	handle(t, m, host, protocol.Request{Op: "share"})
	if shares != 1 {
		t.Fatalf("shared %d times; a game is shared once", shares)
	}
	// A friend over the relay joins by the online code, and only that game.
	guest := &remotePeer{testPeer{id: "guest"}}
	guestLogin := handle(t, m, guest, protocol.Request{Op: "login", Name: "Guest"})
	fails(t, m, guest, protocol.Request{Op: "create"}, "HOST_ONLY")
	fails(t, m, guest, protocol.Request{Op: "share"}, "HOST_ONLY")
	fails(t, m, guest, protocol.Request{Op: "join", Code: code}, "NO_GAME")
	if v := handle(t, m, guest, protocol.Request{Op: "join", Code: "BELL7KQ9"}); v.Game.Code != code || v.Game.Online != "BELL7KQ9" {
		t.Fatalf("join: %+v", v.Game)
	}
	// The relay can resume a seat in a shared game, but not take over the
	// host's computer's identity for anything else.
	if v := handle(t, m, &remotePeer{testPeer{id: "guest2"}}, protocol.Request{Op: "resume", Token: guestLogin.Token}); v.Game == nil {
		t.Fatal("a guest lost their seat on resume")
	}
	other := &testPeer{id: "other"}
	otherLogin := handle(t, m, other, protocol.Request{Op: "login", Name: "Other"})
	handle(t, m, other, protocol.Request{Op: "create"})
	fails(t, m, &remotePeer{testPeer{id: "thief"}}, protocol.Request{Op: "resume", Token: otherLogin.Token}, "INVALID_TOKEN")
	// The host's computer joins by either code.
	local := &testPeer{id: "local"}
	handle(t, m, local, protocol.Request{Op: "login", Name: "Local"})
	if v := handle(t, m, local, protocol.Request{Op: "join", Code: "BELL7KQ9"}); v.Game.Code != code {
		t.Fatalf("local join by online code: %+v", v.Game)
	}
}

func TestNoInvitesOnceTheGameHasStarted(t *testing.T) {
	m, _ := setup(t)
	m.Share = func(context.Context, string) (string, error) { return "BELL7KQ9", nil }
	// A game that starts unshared can't be shared afterwards.
	late := &testPeer{id: "late"}
	handle(t, m, late, protocol.Request{Op: "login", Name: "Late"})
	handle(t, m, late, protocol.Request{Op: "create"})
	handle(t, m, late, protocol.Request{Op: "command", Text: "start"})
	fails(t, m, late, protocol.Request{Op: "share"}, "STARTED")
	// A game shared before the start keeps its code for its own players,
	// but nobody new can join by it or have it handed out again.
	host := &testPeer{id: "host"}
	handle(t, m, host, protocol.Request{Op: "login", Name: "Host"})
	handle(t, m, host, protocol.Request{Op: "create"})
	handle(t, m, host, protocol.Request{Op: "share"})
	guest := &remotePeer{testPeer{id: "guest"}}
	guestLogin := handle(t, m, guest, protocol.Request{Op: "login", Name: "Guest"})
	handle(t, m, guest, protocol.Request{Op: "join", Code: "BELL7KQ9"})
	handle(t, m, host, protocol.Request{Op: "command", Text: "start"})
	fails(t, m, host, protocol.Request{Op: "share"}, "STARTED")
	stranger := &remotePeer{testPeer{id: "stranger"}}
	handle(t, m, stranger, protocol.Request{Op: "login", Name: "Stranger"})
	fails(t, m, stranger, protocol.Request{Op: "join", Code: "BELL7KQ9"}, "STARTED")
	if err := m.Disconnect(guest); err != nil {
		t.Fatal(err)
	}
	if v := handle(t, m, &remotePeer{testPeer{id: "guest-again"}}, protocol.Request{Op: "resume", Token: guestLogin.Token}); v.Game == nil || v.Game.Online != "BELL7KQ9" {
		t.Fatalf("a guest couldn't reconnect after the start: %+v", v.Game)
	}
}

func TestAnExpiredSharedGameIsUnshared(t *testing.T) {
	m, c := setup(t)
	host := &testPeer{id: "host"}
	handle(t, m, host, protocol.Request{Op: "login", Name: "Host"})
	code := handle(t, m, host, protocol.Request{Op: "create"}).Game.Code
	m.Share = func(context.Context, string) (string, error) { return "BELL7KQ9", nil }
	var unshared []string
	m.Unshare = func(game string) { unshared = append(unshared, game) }
	handle(t, m, host, protocol.Request{Op: "share"})
	if err := m.Disconnect(host); err != nil {
		t.Fatal(err)
	}
	c.ms.Add(game.RetentionMS + game.GraceMS)
	if err := m.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(unshared) != 1 || unshared[0] != code {
		t.Fatalf("unshared %v, want [%s]", unshared, code)
	}
}

func TestConcurrentSharesRegisterOnceAndOfflineSharesAgain(t *testing.T) {
	m, _ := setup(t)
	host := &testPeer{id: "host"}
	handle(t, m, host, protocol.Request{Op: "login", Name: "Host"})
	handle(t, m, host, protocol.Request{Op: "create"})
	var calls atomic.Int32
	m.Share = func(context.Context, string) (string, error) {
		n := calls.Add(1)
		time.Sleep(20 * time.Millisecond) // a slow relay
		return map[int32]string{1: "BELL7KQ9", 2: "NEWC0DE2"}[n], nil
	}
	var wg sync.WaitGroup
	codes := make([]string, 2)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := m.Handle(context.Background(), host, protocol.Request{Op: "share"})
			if err == nil {
				codes[i] = v.Game.Online
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 || codes[0] != "BELL7KQ9" || codes[1] != "BELL7KQ9" {
		t.Fatalf("%d registrations, codes %v", calls.Load(), codes)
	}
	// The relay forgot the game: its code goes, and sharing registers anew.
	m.Offline("BELL7KQ9")
	if v := handle(t, m, host, protocol.Request{Op: "sync"}); v.Game.Online != "" {
		t.Fatalf("still advertising %s", v.Game.Online)
	}
	if v := handle(t, m, host, protocol.Request{Op: "share"}); v.Game.Online != "NEWC0DE2" {
		t.Fatalf("share again: %+v", v.Game.Online)
	}
}

func (p *testPeer) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.messages)
}

func (p *testPeer) since(n int) []protocol.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]protocol.Message(nil), p.messages[n:]...)
}

// finishKingsRoad plays a two-player King's Road game to its end and
// returns the manager, its clock, both peers and the game's code.
// kingsRoadWin are the commands that win the King's Road from the
// campfire, once the opening has played out.
var kingsRoadWin = []string{"east", "north", "north", "down", "east", "west", "up", "west", "open stone", "down", "west", "take ring", "up", "east", "seal pardon"}

func finishKingsRoad(t *testing.T) (*Manager, *clock, *testPeer, *testPeer, string) {
	t.Helper()
	w, _, err := game.Compile("../../worlds/kings-road")
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{}
	m := New(c, w)
	t.Cleanup(m.Close)
	a, b := &testPeer{id: "a"}, &testPeer{id: "b"}
	handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, b, protocol.Request{Op: "login", Name: "Bob"})
	code := handle(t, m, a, protocol.Request{Op: "create"}).Game.Code
	handle(t, m, b, protocol.Request{Op: "join", Code: code})
	handle(t, m, a, protocol.Request{Op: "command", Text: "start"})
	c.ms.Add(60_000)
	for _, step := range kingsRoadWin {
		handle(t, m, a, protocol.Request{Op: "command", Text: step})
	}
	if v := handle(t, m, b, protocol.Request{Op: "sync"}); v.Game.Phase != "finished" {
		t.Fatalf("phase: %s", v.Game.Phase)
	}
	return m, c, a, b, code
}

// A player who leaves a finished game keeps an offline seat in it, for the
// others' reports. Nothing from that game may reach them in their next one.
func TestAnOldGameNeverReachesTheNextOne(t *testing.T) {
	m, _, a, b, old := finishKingsRoad(t)
	handle(t, m, a, protocol.Request{Op: "leave"})
	next := handle(t, m, a, protocol.Request{Op: "create"}).Game.Code
	if next == old {
		t.Fatal("same code twice")
	}
	n := a.count()
	handle(t, m, b, protocol.Request{Op: "command", Text: "say farewell"})
	if err := m.Disconnect(b); err != nil {
		t.Fatal(err)
	}
	for _, msg := range a.since(n) {
		if msg.Game == old {
			t.Fatalf("game %s reached Alice in game %s: %+v", old, next, msg)
		}
	}
}

// publish checks the game a delivery came from against the recipient's
// seat, whatever made the delivery.
func TestPublishOnlyReachesPlayersSeatedInTheGame(t *testing.T) {
	m, _ := setup(t)
	a := &testPeer{id: "a"}
	login := handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	code := handle(t, m, a, protocol.Request{Op: "create"}).Game.Code
	n := a.count()
	m.publish([]game.Delivery{
		{Recipients: []string{login.PlayerID}, Message: protocol.Message{Type: "event", Game: "DEADBEEF", Text: "stale"}},
		{Recipients: []string{login.PlayerID}, Message: protocol.Message{Type: "event", Game: code, Text: "current"}},
		{Recipients: []string{login.PlayerID}, Message: protocol.Message{Type: "event", Text: "server-wide"}},
	})
	var got []string
	for _, msg := range a.since(n) {
		got = append(got, msg.Text)
	}
	if strings.Join(got, ",") != "current,server-wide" {
		t.Fatalf("delivered %v", got)
	}
}

// Joining seats the player before the game publishes their first panes, and
// a join that fails leaves no seat behind.
func TestJoinersGetTheirPanesAndFailedJoinsLeaveNoSeat(t *testing.T) {
	m, _ := setup(t)
	a, b, c := &testPeer{id: "a"}, &testPeer{id: "b"}, &testPeer{id: "c"}
	handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	handle(t, m, b, protocol.Request{Op: "login", Name: "Bob"})
	handle(t, m, c, protocol.Request{Op: "login", Name: "Cy"})
	code := handle(t, m, a, protocol.Request{Op: "create"}).Game.Code
	handle(t, m, b, protocol.Request{Op: "join", Code: code})
	if got := b.panes(); len(got) != 2 || got[0] != "room" || got[1] != "vocab" {
		t.Fatalf("joiner's panes: %v", got)
	}
	handle(t, m, a, protocol.Request{Op: "command", Text: "start"})
	fails(t, m, c, protocol.Request{Op: "join", Code: code}, "STARTED")
	fails(t, m, c, protocol.Request{Op: "command", Text: "look"}, "NOT_IN_GAME")
	n := c.count()
	handle(t, m, a, protocol.Request{Op: "command", Text: "say hello"})
	for _, msg := range c.since(n) {
		if msg.Game == code {
			t.Fatalf("a refused joiner heard the game: %+v", msg)
		}
	}
	if v := handle(t, m, c, protocol.Request{Op: "create"}); v.Game == nil {
		t.Fatal("couldn't start a game after a refused join")
	}
}

func TestOnlyGamesCreatedWithLogWriteOne(t *testing.T) {
	m, _ := setup(t)
	a, b := &testPeer{id: "a"}, &testPeer{id: "b"}
	handle(t, m, a, protocol.Request{Op: "login", Name: "Alice"})
	fails(t, m, a, protocol.Request{Op: "create", Log: true}, "NO_LOGS")
	dir := t.TempDir()
	m.worlds[0].LogDir = dir
	handle(t, m, a, protocol.Request{Op: "create"})
	if files, _ := filepath.Glob(filepath.Join(dir, "*.binpb")); len(files) != 0 {
		t.Fatalf("a game created without log wrote %v", files)
	}
	handle(t, m, b, protocol.Request{Op: "login", Name: "Bob"})
	v := handle(t, m, b, protocol.Request{Op: "create", Log: true})
	if files, _ := filepath.Glob(filepath.Join(dir, "*-"+v.Game.Code+".binpb")); len(files) != 1 {
		t.Fatalf("a game created with log wrote %v", files)
	}
}
