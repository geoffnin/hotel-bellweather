package e2e

import (
	"errors"
	"fmt"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/tests/client"
	"hotel-bellweather/tests/harness"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func must(t *testing.T, v protocol.SessionView, err error) protocol.SessionView {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func create(t *testing.T, s *harness.Suite, c *client.Client) protocol.SessionView {
	t.Helper()
	v, e := c.Create(s.Context)
	return must(t, v, e)
}
func join(t *testing.T, s *harness.Suite, c *client.Client, code string) protocol.SessionView {
	t.Helper()
	v, e := c.Join(s.Context, code)
	return must(t, v, e)
}
func command(t *testing.T, s *harness.Suite, c *client.Client, text string) protocol.SessionView {
	t.Helper()
	v, e := c.Command(s.Context, text)
	return must(t, v, e)
}
func syncClient(t *testing.T, s *harness.Suite, c *client.Client) protocol.SessionView {
	t.Helper()
	v, e := c.Sync(s.Context)
	return must(t, v, e)
}
func flush(t *testing.T, s *harness.Suite, clients ...*client.Client) {
	t.Helper()
	for _, c := range clients {
		syncClient(t, s, c)
	}
}
func code(t *testing.T, err error, want string) {
	t.Helper()
	var e *protocol.Error
	if !errors.As(err, &e) || e.Code != want {
		t.Fatalf("want %s, got %v", want, err)
	}
}
func count(c *client.Client, kind, contains string) int {
	n := 0
	for _, e := range c.Events() {
		if e.Kind == kind && strings.Contains(e.Text, contains) {
			n++
		}
	}
	return n
}
func party(t *testing.T, s *harness.Suite, prefix string, n int) ([]*client.Client, string) {
	t.Helper()
	clients := []*client.Client{}
	invitation := ""
	for i := 0; i < n; i++ {
		c, _ := s.Client(t, fmt.Sprintf("%s-%d", prefix, i))
		clients = append(clients, c)
		if i == 0 {
			invitation = create(t, s, c).Game.Code
		} else {
			join(t, s, c, invitation)
		}
	}
	return clients, invitation
}

func TestLoginCarAdmissionAndStreams(t *testing.T) {
	s := harness.New(t, "")
	unauth, _ := s.Client(t, "")
	_, err := unauth.Create(s.Context)
	code(t, err, "LOGIN_REQUIRED")
	a, invitation := party(t, s, "party-a", 4)
	b, otherCode := party(t, s, "party-b", 2)
	if invitation == otherCode {
		t.Fatal("duplicate code")
	}
	extra, _ := s.Client(t, "extra")
	_, err = extra.Join(s.Context, invitation)
	code(t, err, "FULL")
	v := syncClient(t, s, a[0])
	for i, p := range v.Game.Players {
		if p.Seat != game.Seats[i] {
			t.Fatal("seat order", v.Game.Players)
		}
	}
	command(t, s, a[0], "examine instrument case")
	flush(t, s, a...)
	if count(a[0], "examine", "TEST CASE:") != 1 || count(a[1], "examine", "TEST CASE:") != 0 {
		t.Fatal("private examination leaked")
	}
	command(t, s, a[0], "open case")
	flush(t, s, append(a, b...)...)
	if count(a[1], "interaction", "opens the instrument case") != 1 || count(b[0], "interaction", "") != 0 {
		t.Fatal("car observation routing")
	}
	_, err = a[1].Command(s.Context, "start")
	code(t, err, "HOST_ONLY")
	command(t, s, a[0], "start")
	flush(t, s, append(a, b...)...)
	if syncClient(t, s, a[1]).Game.Room.ID != "atrium" || syncClient(t, s, b[0]).Game.Phase != "car" {
		t.Fatal("party departure isolation")
	}
	if count(a[0], "travel", "TEST ROAD") != 1 {
		t.Fatal("test-owned world was not loaded")
	}
	_, err = extra.Join(s.Context, invitation)
	code(t, err, "DEPARTED")
	command(t, s, a[0], "help")
	command(t, s, a[0], "map")
	commandLog, worldLog := a[0].Logs()
	foundHelp, foundRoom := false, false
	for _, e := range commandLog {
		foundHelp = foundHelp || e.Kind == "help"
		if e.Kind == "travel" {
			t.Fatal("world event in command log")
		}
	}
	for _, e := range worldLog {
		foundRoom = foundRoom || e.Kind == "room"
		if e.Kind == "help" || e.Kind == "examine" {
			t.Fatal("private result in world log")
		}
	}
	if !foundHelp || !foundRoom {
		t.Fatal("stream logs missing")
	}
}

func TestSpeechEventsDialogueAndConcurrentInteractionAcrossParties(t *testing.T) {
	s := harness.New(t, "")
	a, _ := party(t, s, "a", 4)
	b, _ := party(t, s, "b", 2)
	all := append(append([]*client.Client{}, a...), b...)
	command(t, s, a[0], "start")
	command(t, s, b[0], "start")
	command(t, s, a[1], "north")
	command(t, s, a[2], "east")
	command(t, s, a[3], "north")
	command(t, s, a[3], "north")
	command(t, s, a[0], "say local-only")
	command(t, s, a[0], "shout one-hop-only")
	flush(t, s, all...)
	if count(a[0], "speech", "local-only") != 1 || count(a[1], "speech", "local-only") != 0 {
		t.Fatal("say range or echo")
	}
	if count(a[0], "speech", "one-hop-only") != 1 || count(a[1], "speech", "one-hop-only") != 1 {
		t.Fatal("shout did not reach source and adjacent")
	}
	for _, c := range []*client.Client{a[2], a[3], b[0], b[1]} {
		if count(c, "speech", "") != 0 {
			t.Fatal("speech crossed blocked edge, two rooms, or party")
		}
	}
	// Add a listener in the source room, then check exactly one self echo and delivery to them.
	command(t, s, a[2], "west")
	command(t, s, a[0], "shout source-room")
	flush(t, s, all...)
	if count(a[2], "speech", "source-room") != 1 || count(a[0], "speech", "source-room") != 1 {
		t.Fatal("source-room delivery")
	}
	command(t, s, a[0], "talk keeper")
	command(t, s, a[0], "ask keeper where is the lens?")
	flush(t, s, all...)
	if count(a[0], "dialogue", "TEST CLUE") != 1 || count(a[2], "dialogue", "") != 0 {
		t.Fatal("dialogue scope")
	}
	_, err := a[1].Command(s.Context, "east")
	code(t, err, "NO_EXIT")
	command(t, s, a[0], "use switch")
	flush(t, s, all...)
	if count(a[1], "effect", "TEST EFFECT") != 1 || count(a[0], "effect", "") != 0 || count(a[3], "effect", "") != 0 || count(b[0], "effect", "") != 0 {
		t.Fatal("effect recipient scope")
	}
	if !strings.Contains(syncClient(t, s, a[1]).Game.Room.Description, "TEST REVEALED") {
		t.Fatal("revealed state missing")
	}
	command(t, s, a[0], "use switch")
	flush(t, s, a...)
	if count(a[1], "effect", "") != 1 {
		t.Fatal("event repeated")
	}
	command(t, s, a[1], "east")
	if syncClient(t, s, a[1]).Game.Room.ID != "annex" {
		t.Fatal("revealed exit inaccessible")
	}
	command(t, s, b[1], "north")
	if strings.Contains(syncClient(t, s, b[1]).Game.Room.Description, "TEST REVEALED") {
		t.Fatal("state leaked to another party")
	}
	_, err = b[1].Command(s.Context, "east")
	code(t, err, "NO_EXIT")
	// Two simultaneous requests for one item: exactly one wins; the other party keeps its copy.
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, c := range []*client.Client{a[0], a[2]} {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := c.Command(s.Context, "take coin"); results <- err }()
	}
	wg.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
		} else {
			code(t, err, "NO_ITEM")
		}
	}
	if winners != 1 {
		t.Fatalf("%d item winners", winners)
	}
	if len(syncClient(t, s, b[0]).Game.Items) != 2 {
		t.Fatal("other party lost its item")
	}
	var holder, receiver *client.Client
	if len(syncClient(t, s, a[0]).Game.Inventory) == 1 {
		holder, receiver = a[0], a[2]
	} else {
		holder, receiver = a[2], a[0]
	}
	command(t, s, holder, "drop coin")
	command(t, s, receiver, "take coin")
	if len(syncClient(t, s, holder).Game.Inventory) != 0 || len(syncClient(t, s, receiver).Game.Inventory) != 1 {
		t.Fatal("drop/take transfer")
	}
}

func TestIndependentClocksWithIdlePlayers(t *testing.T) {
	s := harness.New(t, "")
	a, _ := party(t, s, "a", 2)
	b, _ := party(t, s, "b", 2)
	command(t, s, a[0], "start")
	command(t, s, a[1], "north")
	s.Process.Advance(t, 100_000)
	command(t, s, b[0], "start")
	s.Process.Advance(t, 199_999)
	flush(t, s, a...)
	if count(a[0], "chime", "") != 0 {
		t.Fatal("early chime")
	}
	s.Process.Advance(t, 1)
	flush(t, s, append(a, b...)...)
	if count(a[0], "chime", "clear strike") != 1 || count(a[1], "chime", "distant strike") != 1 || count(b[0], "chime", "") != 0 {
		t.Fatal("first chime / independent arrival time")
	}
	s.Process.Advance(t, 100_000)
	flush(t, s, b...)
	if count(b[0], "chime", "") != 1 {
		t.Fatal("second party clock")
	}
	s.Process.Advance(t, 200_000)
	flush(t, s, append(a, b...)...)
	if count(a[0], "chime", "") != 2 || count(b[0], "chime", "") != 1 {
		t.Fatal("successive chime spacing")
	}
	command(t, s, a[0], "look")
	if syncClient(t, s, a[0]).Game.Phase != "hotel" {
		t.Fatal("clock escalated sandbox")
	}
}

func TestReconnectReplacementAndCrashRecovery(t *testing.T) {
	s := harness.New(t, "")
	host, login := s.Client(t, "host")
	invitation := create(t, s, host).Game.Code
	guest, guestLogin := s.Client(t, "guest")
	join(t, s, guest, invitation)
	command(t, s, host, "start")
	command(t, s, host, "take coin")
	command(t, s, host, "use switch")
	command(t, s, guest, "north")
	replacement, _ := s.Client(t, "")
	v, err := replacement.Resume(s.Context, login.Token)
	v = must(t, v, err)
	if v.PlayerID != login.PlayerID || v.Game.Self.Seat != "driver" || len(v.Game.Inventory) != 1 {
		t.Fatal("seat restoration")
	}
	// A resumed token replaces an existing connection, rather than creating another seat.
	ctx := s.Context
	_, err = host.Sync(ctx)
	if err == nil {
		t.Fatal("old connection stayed authoritative")
	}
	if len(syncClient(t, s, replacement).Game.Players) != 2 {
		t.Fatal("duplicate player")
	}
	// Moves live in memory until the periodic checkpoint; a crash loses only what came after it.
	s.Process.Advance(t, game.SaveMS)
	command(t, s, guest, "east")
	s.Restart(t, true)
	restored, _ := s.Client(t, "")
	v, err = restored.Resume(s.Context, login.Token)
	v = must(t, v, err)
	if v.Game.Code != invitation || v.Game.Self.Seat != "driver" || len(v.Game.Inventory) != 1 {
		t.Fatal("snapshot recovery")
	}
	restoredGuest, _ := s.Client(t, "")
	gv, err := restoredGuest.Resume(s.Context, guestLogin.Token)
	gv = must(t, gv, err)
	if gv.Game.Room.ID != "gallery" || !strings.Contains(gv.Game.Room.Description, "TEST REVEALED") {
		t.Fatal("guest/event recovery: the move after the checkpoint should be lost", gv.Game.Room.ID)
	}
	command(t, s, restoredGuest, "east")
	_, err = restoredGuest.Command(s.Context, "start")
	code(t, err, "HOST_ONLY")
	bad, _ := s.Client(t, "")
	_, err = bad.Resume(s.Context, strings.Repeat("0", 64))
	code(t, err, "INVALID_TOKEN")
}

func TestGracefulRestartKeepsUnsavedMoves(t *testing.T) {
	s := harness.New(t, "")
	host, login := s.Client(t, "host")
	create(t, s, host)
	command(t, s, host, "start")
	command(t, s, host, "take coin")
	// No checkpoint has run; a graceful stop must still save the move.
	s.Restart(t, false)
	restored, _ := s.Client(t, "")
	v, err := restored.Resume(s.Context, login.Token)
	v = must(t, v, err)
	if v.Game.Phase != "hotel" || len(v.Game.Inventory) != 1 {
		t.Fatal("graceful restart lost moves", v.Game.Phase, len(v.Game.Inventory))
	}
}

func TestShippingHotelContent(t *testing.T) {
	s := harness.New(t, filepath.Join(harness.WorldDirectory(), "../../../worlds/hotel"))
	a, _ := party(t, s, "hotel", 2)
	b, _ := party(t, s, "other-hotel", 1)
	command(t, s, a[0], "examine glove compartment")
	command(t, s, a[0], "open glove compartment")
	command(t, s, a[0], "start")
	command(t, s, b[0], "start")
	command(t, s, a[0], "talk clerk")
	command(t, s, a[0], "ask clerk key")
	command(t, s, a[0], "ask clerk brass key")
	flush(t, s, a...)
	if count(a[0], "dialogue", "beside the cold tea") != 0 ||
		count(a[0], "dialogue", "What would you like to know?") != 2 {
		t.Fatal("bare key phrases should prompt the player to ask a question")
	}
	command(t, s, a[0], "ask clerk Where did you leave the brass key?")
	command(t, s, a[0], "ask clerk Could you tell me about the key?")
	command(t, s, a[0], "ask clerk about the key and the bell")
	command(t, s, a[0], "ask clerk what does the key open?")
	command(t, s, a[0], "ask clerk what does the bell do?")
	flush(t, s, a...)
	if count(a[1], "dialogue", "") != 0 {
		t.Fatal("the clerk replied to another player in the foyer")
	}
	if count(a[0], "dialogue", "beside the cold tea") != 2 ||
		count(a[0], "dialogue", "Which did you want to ask about, key or bell?") != 1 ||
		count(a[0], "dialogue", "What would you like to know?") != 3 ||
		count(a[0], "dialogue", "It calls me to the desk.") != 1 {
		t.Fatal("unexpected dialogue before ringing the bell")
	}
	command(t, s, a[1], "north")
	command(t, s, a[0], "use bell")
	answers := make(chan error, 2)
	for _, c := range []*client.Client{a[0], b[0]} {
		go func() {
			_, err := c.Command(s.Context, "ask clerk what does the reception bell do?")
			answers <- err
		}()
	}
	for range 2 {
		if err := <-answers; err != nil {
			t.Fatal(err)
		}
	}
	flush(t, s, a[0], a[1], b[0])
	if count(a[1], "effect", "door appears") != 1 ||
		count(a[0], "dialogue", "Something answered from the hallway.") != 1 ||
		count(b[0], "dialogue", "It calls me to the desk.") != 1 ||
		count(b[0], "dialogue", "") != 1 {
		t.Fatal("hotel event or dialogue crossed party boundaries")
	}
	command(t, s, a[1], "east")
	if syncClient(t, s, a[1]).Game.Room.ID != "hidden-room" {
		t.Fatal("hotel door")
	}
}

// A deploy that edits world content must not strand games saved under the old content.
func TestContentChangeKeepsSavedGamesOnTheirOriginalWorld(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(harness.WorldDirectory())); err != nil {
		t.Fatal(err)
	}
	s := harness.New(t, dir)
	host, login := s.Client(t, "host")
	invitation := create(t, s, host).Game.Code
	command(t, s, host, "start")
	path := filepath.Join(dir, "observatory.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "TEST ATRIUM:", "EDITED ATRIUM:", 1)
	if edited == string(data) {
		t.Fatal("fixture text moved")
	}
	if err = os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "dialogue", "keeper", "replies.json")
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited = strings.Replace(string(data), "the lens is in the shuttle case", "the lens is upstairs", 1)
	if edited == string(data) {
		t.Fatal("fixture reply moved")
	}
	if err = os.WriteFile(path, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	s.Restart(t, false)
	restored, _ := s.Client(t, "")
	v, err := restored.Resume(s.Context, login.Token)
	v = must(t, v, err)
	if v.Game.Code != invitation || !strings.Contains(v.Game.Room.Description, "TEST ATRIUM") {
		t.Fatalf("saved game changed content: %q", v.Game.Room.Description)
	}
	fresh, _ := s.Client(t, "fresh")
	create(t, s, fresh)
	v = command(t, s, fresh, "start")
	if !strings.Contains(v.Game.Room.Description, "EDITED ATRIUM") {
		t.Fatalf("new game used old content: %q", v.Game.Room.Description)
	}
	command(t, s, restored, "ask keeper where is the lens?")
	command(t, s, fresh, "ask keeper where is the lens?")
	flush(t, s, restored, fresh)
	if count(restored, "dialogue", "the lens is in the shuttle case") != 1 ||
		count(fresh, "dialogue", "the lens is upstairs") != 1 {
		t.Fatal("original and new games must use their own dialogue bundles")
	}
}

func TestScriptedDialogueUsesTheAddressedNPC(t *testing.T) {
	s := harness.New(t, "")
	players, _ := party(t, s, "dialogue", 1)
	p := players[0]
	command(t, s, p, "start")
	command(t, s, p, "ask keeper where is the lens?")
	command(t, s, p, "ask attendant where is the lens?")
	command(t, s, p, "north")
	_, err := p.Command(s.Context, "ask attendant where is the lens?")
	code(t, err, "NO_NPC")
	flush(t, s, p)
	if count(p, "dialogue", "TEST CLUE: the lens is in the shuttle case.") != 1 ||
		count(p, "dialogue", "TEST ATTENDANT CLUE:") != 1 ||
		count(p, "dialogue", "") != 2 {
		t.Fatal("expected a distinct reply from each NPC for the same question")
	}
}
