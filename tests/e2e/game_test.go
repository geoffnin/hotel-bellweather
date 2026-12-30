package e2e

import (
	"errors"
	"fmt"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/tests/client"
	"hotel-bellweather/tests/harness"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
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

// heard counts the lines in one stream that contain text.
func heard(c *client.Client, stream, contains string) int {
	n := 0
	for _, e := range c.Events() {
		if e.Type == "event" && e.Stream == stream && strings.Contains(e.Text, contains) {
			n++
		}
	}
	return n
}

// anywhere counts the lines in either stream that contain text.
func anywhere(c *client.Client, contains string) int {
	return heard(c, "command", contains) + heard(c, "world", contains)
}

// says runs a command and checks that the player reads text in reply.
func says(t *testing.T, s *harness.Suite, c *client.Client, text, contains string) {
	t.Helper()
	before := len(c.Events())
	command(t, s, c, text)
	syncClient(t, s, c)
	for _, e := range c.Events()[before:] {
		if e.Stream == "command" && strings.Contains(e.Text, contains) {
			return
		}
	}
	t.Fatalf("%s: no reply with %q in %+v", text, contains, c.Events()[before:])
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
	if v.Game.AcceptingPlayers {
		t.Fatal("full party advertised room for more")
	}
	for _, client := range b {
		gameView := syncClient(t, s, client).Game
		if !gameView.AcceptingPlayers || gameView.Room.ID != "shuttle" || gameView.Self.Room != "shuttle" {
			t.Fatalf("expected host and guest in the authored starting room with room for more: %+v", gameView)
		}
	}
	for i, p := range v.Game.Players {
		if p.Name != fmt.Sprintf("party-a-%d", i) {
			t.Fatal("join order", v.Game.Players)
		}
	}
	command(t, s, a[0], "examine instrument case")
	flush(t, s, a...)
	if heard(a[0], "command", "TEST CASE:") != 1 || heard(a[1], "command", "TEST CASE:")+heard(a[1], "world", "TEST CASE:") != 0 {
		t.Fatal("private examination leaked")
	}
	command(t, s, a[0], "open case")
	flush(t, s, append(a, b...)...)
	if heard(a[1], "world", "opens the instrument case") != 1 || heard(b[0], "world", "instrument case") != 0 {
		t.Fatal("car observation routing")
	}
	_, err = a[1].Command(s.Context, "start")
	code(t, err, "HOST_ONLY")
	command(t, s, a[0], "start")
	flush(t, s, append(a, b...)...)
	if syncClient(t, s, a[1]).Game.Room.ID != "atrium" || syncClient(t, s, b[0]).Game.Phase != "lobby" {
		t.Fatal("party departure isolation")
	}
	if heard(a[0], "world", "TEST ROAD") != 1 || heard(a[0], "command", "TEST ROAD") != 0 {
		t.Fatal("test-owned world was not loaded")
	}
	_, err = extra.Join(s.Context, invitation)
	code(t, err, "STARTED")
	command(t, s, a[0], "help")
	commandLog, worldLog := a[0].Logs()
	foundHelp, foundRoom := false, false
	for _, e := range commandLog {
		foundHelp = foundHelp || e.Kind == "help"
		if strings.Contains(e.Text, "TEST ROAD") {
			t.Fatal("world event in command log")
		}
	}
	for _, e := range worldLog {
		foundRoom = foundRoom || strings.Contains(e.Text, "TEST ATRIUM")
		if e.Kind == "help" || strings.Contains(e.Text, "TEST CASE:") {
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
	command(t, s, a[0], "shout two-rooms")
	flush(t, s, all...)
	// The speaker reads their own line once, in the command stream.
	if heard(a[0], "command", `You say, "local-only"`) != 1 || heard(a[0], "world", "local-only") != 0 || heard(a[1], "world", "local-only") != 0 {
		t.Fatal("say range or echo")
	}
	// A shout carries two rooms: the gallery, the quiet room and the tower.
	if heard(a[0], "command", `You shout, "two-rooms"`) != 1 || heard(a[0], "world", "two-rooms") != 0 {
		t.Fatal("shout echoed into the speaker's world stream")
	}
	for _, c := range a[1:] {
		if heard(c, "world", `shouts, "two-rooms"`) != 1 {
			t.Fatal("a shout didn't reach two rooms")
		}
	}
	for _, c := range b {
		if heard(c, "world", "two-rooms")+heard(c, "world", "local-only") != 0 {
			t.Fatal("speech crossed into another party")
		}
	}
	// A listener in the source room hears it once.
	command(t, s, a[2], "west")
	command(t, s, a[0], "shout source-room")
	flush(t, s, all...)
	if heard(a[2], "world", "source-room") != 1 || heard(a[0], "command", "source-room") != 1 || heard(a[0], "world", "source-room") != 0 {
		t.Fatal("source-room delivery")
	}
	says(t, s, a[0], "talk keeper", "TEST DIALOGUE")
	says(t, s, a[0], "ask keeper where is the lens?", "TEST CLUE")
	flush(t, s, all...)
	// A reply is heard by the room, in the world stream.
	if heard(a[2], "world", "TEST CLUE") != 1 || heard(a[2], "command", "TEST CLUE") != 0 {
		t.Fatal("dialogue scope")
	}
	for _, c := range append(a[1:2:2], b...) {
		if anywhere(c, "TEST CLUE") != 0 {
			t.Fatal("a reply reached someone outside the room")
		}
	}
	says(t, s, a[1], "east", "You can't go that way.")
	says(t, s, a[0], "use switch", "TEST SWITCH USED.")
	flush(t, s, all...)
	if heard(a[1], "world", "TEST EFFECT") != 1 || heard(a[0], "world", "TEST EFFECT") != 0 || heard(a[3], "world", "TEST EFFECT") != 0 || heard(b[0], "world", "TEST EFFECT") != 0 {
		t.Fatal("effect recipient scope")
	}
	says(t, s, a[1], "look", "TEST REVEALED")
	says(t, s, a[0], "use switch", "TEST SWITCH ALREADY USED.")
	flush(t, s, a...)
	if heard(a[1], "world", "TEST EFFECT") != 1 {
		t.Fatal("event repeated")
	}
	command(t, s, a[1], "east")
	if syncClient(t, s, a[1]).Game.Room.ID != "annex" {
		t.Fatal("revealed exit inaccessible")
	}
	command(t, s, b[1], "north")
	command(t, s, b[1], "look")
	if heard(b[1], "command", "TEST REVEALED") != 0 {
		t.Fatal("state leaked to another party")
	}
	says(t, s, b[1], "east", "You can't go that way.")
	// Two simultaneous requests for one item: exactly one wins; the other party keeps its copy.
	var wg sync.WaitGroup
	for _, c := range []*client.Client{a[0], a[2]} {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := c.Command(s.Context, "take coin"); results(t, err) }()
	}
	wg.Wait()
	held := len(syncClient(t, s, a[0]).Game.Inventory) + len(syncClient(t, s, a[2]).Game.Inventory)
	if held != 1 {
		t.Fatalf("%d coins taken", held)
	}
	if len(syncClient(t, s, b[0]).Game.Items) != 1 {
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

// results fails the test on an error from a command run in a goroutine.
func results(t *testing.T, err error) {
	if err != nil {
		t.Error(err)
	}
}

// Each game's clock runs from when it was created. The observatory's
// clock strikes every 300 seconds, once the game has started.
func TestIndependentClocksWithIdlePlayers(t *testing.T) {
	s := harness.New(t, "")
	a, _ := party(t, s, "a", 2)
	command(t, s, a[0], "start")
	command(t, s, a[1], "north")
	s.Process.Advance(t, 100_000)
	b, _ := party(t, s, "b", 2)
	command(t, s, b[0], "start")
	s.Process.Advance(t, 199_999)
	flush(t, s, a...)
	if heard(a[0], "world", "TEST CLOCK") != 0 {
		t.Fatal("early chime")
	}
	s.Process.Advance(t, 1)
	flush(t, s, append(a, b...)...)
	if heard(a[0], "world", "clear strike") != 1 || heard(a[1], "world", "distant strike") != 1 || heard(b[0], "world", "TEST CLOCK") != 0 {
		t.Fatal("first chime / independent arrival time")
	}
	s.Process.Advance(t, 100_000)
	flush(t, s, b...)
	if heard(b[0], "world", "TEST CLOCK") != 1 {
		t.Fatal("second party clock")
	}
	s.Process.Advance(t, 200_000)
	flush(t, s, append(a, b...)...)
	if heard(a[0], "world", "TEST CLOCK") != 2 || heard(b[0], "world", "TEST CLOCK") != 1 {
		t.Fatal("successive chime spacing")
	}
	command(t, s, a[0], "look")
	if syncClient(t, s, a[0]).Game.Phase != "playing" {
		t.Fatal("clock escalated sandbox")
	}
}

func TestReconnectReplacementAndRestartForgetsEverything(t *testing.T) {
	s := harness.New(t, "")
	host, login := s.Client(t, "host")
	invitation := create(t, s, host).Game.Code
	guest, _ := s.Client(t, "guest")
	join(t, s, guest, invitation)
	command(t, s, host, "start")
	command(t, s, host, "take coin")
	command(t, s, host, "use switch")
	command(t, s, guest, "north")
	replacement, _ := s.Client(t, "")
	v, err := replacement.Resume(s.Context, login.Token)
	v = must(t, v, err)
	if v.PlayerID != login.PlayerID || v.Game.Self.ID != login.PlayerID || v.Game.AcceptingPlayers || len(v.Game.Inventory) != 1 {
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
	bad, _ := s.Client(t, "")
	_, err = bad.Resume(s.Context, strings.Repeat("0", 64))
	code(t, err, "INVALID_TOKEN")
	// Nothing is stored: after a restart, games and reconnect tokens are gone.
	s.Restart(t, true)
	restored, _ := s.Client(t, "")
	_, err = restored.Resume(s.Context, login.Token)
	code(t, err, "INVALID_TOKEN")
	fresh, _ := s.Client(t, "fresh")
	_, err = fresh.Join(s.Context, invitation)
	code(t, err, "NO_GAME")
}

func health(t *testing.T, s *harness.Suite) int {
	t.Helper()
	url := strings.Replace(strings.TrimSuffix(s.Process.URL, "/ws"), "ws://", "http://", 1) + "/health"
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestDrainLetsPlayersFinishThenStops(t *testing.T) {
	s := harness.New(t, "")
	a, invitation := party(t, s, "drain", 2)
	lobby, _ := s.Client(t, "lobby")
	command(t, s, a[0], "start")
	began := time.Now()
	s.Process.Drain(t, 30_000)
	if got := health(t, s); got != http.StatusServiceUnavailable {
		t.Fatalf("health while draining: %d", got)
	}
	// Players in a game keep playing and hear why the server will stop.
	command(t, s, a[0], "take coin")
	flush(t, s, a[1])
	// The notice gives this drain's real deadline, not the 15-minute default.
	if count(a[1], "draining", "up to 30 seconds; then this game ends and all its progress is lost") != 1 {
		t.Fatalf("no draining notice with the deadline: %+v", a[1].Events())
	}
	for _, e := range a[1].Events() {
		if e.Kind == "draining" && (e.Deadline < began.Add(29*time.Second).UnixMilli() || e.Deadline > time.Now().Add(31*time.Second).UnixMilli()) {
			t.Fatalf("draining deadline %d is not about 30s away", e.Deadline)
		}
	}
	// Nobody new gets in: no new players, games or seats.
	late, err := client.Dial(s.Context, s.Process.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer late.Close()
	_, err = late.Login(s.Context, "late")
	code(t, err, "DRAINING")
	if _, err := lobby.Sync(s.Context); err == nil {
		t.Fatal("a connection without a game stayed open while draining")
	}
	_, err = a[1].Join(s.Context, invitation)
	code(t, err, "ALREADY_IN_GAME")
	select {
	case <-s.Process.Exited():
		t.Fatal("server stopped while players were still connected")
	default:
	}
	// Once the last player leaves, the server closes.
	for _, c := range append(a, late) {
		_ = c.Close()
	}
	select {
	case <-s.Process.Exited():
	case <-time.After(10 * time.Second):
		t.Fatal("server kept running after every player left")
	}
}

func TestDrainLetsSeatedPlayersReconnect(t *testing.T) {
	s := harness.New(t, "")
	host, _ := s.Client(t, "host")
	invitation := create(t, s, host).Game.Code
	guest, guestLogin := s.Client(t, "guest")
	join(t, s, guest, invitation)
	lobby, lobbyLogin := s.Client(t, "lobby")
	command(t, s, host, "start")
	s.Process.Drain(t, 30_000)
	// The guest's connection drops while the host keeps playing.
	_ = guest.Close()
	command(t, s, host, "look")
	back, err := client.Dial(s.Context, s.Process.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	v, err := back.Resume(s.Context, guestLogin.Token)
	v = must(t, v, err)
	if v.Game == nil || v.Game.Code != invitation || v.Game.Self.ID != guestLogin.PlayerID {
		t.Fatalf("guest did not get their seat back: %+v", v.Game)
	}
	command(t, s, back, "look")
	if count(back, "draining", "progress is lost") != 1 {
		t.Fatal("a reconnecting player was not told about the restart")
	}
	// Someone without a seat can't use the same door.
	_ = lobby.Close()
	stranger, err := client.Dial(s.Context, s.Process.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stranger.Close()
	_, err = stranger.Resume(s.Context, lobbyLogin.Token)
	code(t, err, "DRAINING")
	select {
	case <-s.Process.Exited():
		t.Fatal("server stopped while players were still connected")
	default:
	}
}

func TestDrainGivesUpAfterTimeout(t *testing.T) {
	s := harness.New(t, "")
	a, _ := party(t, s, "linger", 1)
	s.Process.Drain(t, 300)
	select {
	case <-s.Process.Exited():
	case <-time.After(10 * time.Second):
		t.Fatal("server waited past the drain timeout")
	}
	if _, err := a[0].Sync(s.Context); err == nil {
		t.Fatal("player stayed connected after the server stopped")
	}
}

func TestShippingHotelContent(t *testing.T) {
	s := harness.New(t, filepath.Join(harness.WorldDirectory(), "../../../worlds/hotel"))
	a, _ := party(t, s, "hotel", 2)
	b, _ := party(t, s, "other-hotel", 1)
	says(t, s, a[0], "open glove compartment", "")
	command(t, s, a[0], "start")
	command(t, s, b[0], "start")
	// The hotel paces its arrival; let it play out.
	s.Process.Advance(t, 20_000)
	flush(t, s, a[0], a[1], b[0])
	// The clerk answers by topic: a line heard before is said differently,
	// and a topic he has nothing on gets his line for anything.
	says(t, s, a[0], "talk clerk", "Go ahead and ask.")
	says(t, s, a[0], "ask clerk about the key", "beside the cold tea")
	says(t, s, a[0], "ask clerk where did you leave the brass key?", "as I said")
	says(t, s, a[0], "ask clerk what does the bell do?", "It calls me to the desk.")
	says(t, s, a[0], "ask clerk do you sell pizza", "Couldn't say.")
	flush(t, s, a...)
	// The others in the foyer hear the questions and the clerk's replies.
	for _, reply := range []string{"turns to the clerk", "Go ahead and ask.", "beside the cold tea", "as I said", "It calls me to the desk.", "Couldn't say.", "do you sell pizza"} {
		if heard(a[1], "world", reply) != 1 {
			t.Fatalf("the foyer heard %q %d times, want once", reply, heard(a[1], "world", reply))
		}
	}
	// Her friend goes upstairs to the hallway.
	command(t, s, a[1], "north")
	command(t, s, a[1], "up")
	command(t, s, a[1], "west")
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
	// Each party's clerk answers from his own party's hotel, to the asker
	// and their room: Alice heard "It calls me" once, before the bell, and
	// her friend, gone upstairs, heard that from the foyer and nothing since.
	if heard(a[1], "world", "door appears") != 1 ||
		heard(a[0], "command", "Something answered from the") != 1 ||
		anywhere(a[0], "It calls me to the desk.") != 1 ||
		anywhere(a[1], "Something answered from the") != 0 || anywhere(a[1], "It calls me to the desk.") != 1 ||
		heard(b[0], "command", "It calls me to the desk.") != 1 ||
		anywhere(b[0], "Something answered from the")+anywhere(b[0], "door appears") != 0 {
		t.Fatal("hotel event or dialogue crossed party boundaries")
	}
	command(t, s, a[1], "south")
	if syncClient(t, s, a[1]).Game.Room.ID != "hidden-room" {
		t.Fatal("hotel door")
	}
}

func TestScriptedDialogueUsesTheAddressedNPC(t *testing.T) {
	s := harness.New(t, "")
	players, _ := party(t, s, "dialogue", 1)
	p := players[0]
	command(t, s, p, "start")
	says(t, s, p, "ask keeper where is the lens?", "TEST CLUE: the lens is in the shuttle case.")
	says(t, s, p, "ask attendant where is the lens?", "TEST ATTENDANT CLUE:")
	command(t, s, p, "north")
	before := heard(p, "command", "CLUE")
	command(t, s, p, "ask attendant where is the lens?")
	flush(t, s, p)
	if heard(p, "command", "CLUE") != before {
		t.Fatal("an NPC in another room answered")
	}
}
