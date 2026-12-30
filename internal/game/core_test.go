package game

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/protocol"
)

func TestCoreWorldPlaysThroughTheSession(t *testing.T) {
	if !IsWorld("../../worlds/playground") || IsWorld(t.TempDir()) {
		t.Fatal("IsWorld can't tell the playground from the hotel")
	}
	d, _, err := Compile("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	if w := d.World(); w.ID != "playground" || w.Name != "The Bellweather Annex" {
		t.Fatalf("world %+v", w)
	}
	s, err := d.New("GAME", "ann", "Ann", 1000)
	if err != nil {
		t.Fatal(err)
	}
	first := s.Refresh()
	if len(first) == 0 || first[0].Message.Stream != "command" || !strings.Contains(first[0].Message.Text, "side door") {
		t.Fatalf("arrival %+v", first)
	}
	panes := map[string]any{}
	for _, d := range first {
		panes[d.Message.Type] = d.Message.Pane
	}
	room, _ := panes["room"].(*protocol.RoomPane)
	if room == nil || room.Name != "The Lobby" || len(room.Exits) != 3 {
		t.Fatalf("room pane %+v", panes["room"])
	}
	m, _ := panes["map"].(*protocol.MapPane)
	if m == nil || m.Map != "floor-g" || m.Zone == nil || len(m.Zone.Floors) != 3 || m.Nodes["lobby"].State != "visited" || m.Nodes["corridor"].State != "remembered" {
		raw, _ := json.Marshal(panes["map"])
		t.Fatalf("map pane %s", raw)
	}
	if v, _ := panes["vocab"].(*protocol.VocabPane); v == nil || v.Verbs["ring"] == "" || v.Targets["bell"] != "item.usable" {
		t.Fatalf("vocab pane %+v", panes["vocab"])
	}
	if s.Refresh() != nil {
		t.Error("unchanged panes were sent again")
	}

	if _, err = s.Apply("ann", "north", 2000); err != nil {
		t.Fatalf("north: %v", err)
	}
	after := s.Refresh()
	if len(after) == 0 || after[0].Message.Type != "event" {
		t.Fatalf("north told nothing before the panes: %+v", after)
	}
	raw, _ := json.Marshal(after)
	t.Logf("after north: %s", raw)
	if v := s.View("ann"); v.Room.ID != "corridor" || v.Phase != "playing" || v.Self.Name != "Ann" {
		t.Fatalf("view %+v", v)
	}
	if err := s.Add("bo", "Bo"); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(s.Refresh(), func(d Delivery) bool {
		return d.Recipients[0] == "bo" && strings.Contains(d.Message.Text, "side door")
	}) {
		t.Fatal("Bo arrived without a word")
	}
	out, _ := s.Apply("ann", "help", 3000)
	if len(out) != 1 || out[0].Message.Kind != "help" {
		t.Fatalf("help %+v", out)
	}
}

// A failed operation's candidate state is thrown away, but the core game
// it shares has run its timers: what they told must still reach the
// players.
func TestFailedOperationKeepsTimerOutput(t *testing.T) {
	d, _, err := Compile("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	// The clock strikes 90 s into play; Ann is in the lobby, out of earshot,
	// so she goes up to the gallery first.
	for _, step := range []string{"north", "up"} {
		if _, err := s.Apply("ann", step, 0); err != nil {
			t.Fatal(err)
		}
	}
	s.Refresh()
	failed := s.Clone()
	failed.Advance(90000)
	if err := failed.Add("ann", "Ann"); err == nil {
		t.Fatal("Ann joined twice")
	}
	s.Advance(90001)
	var told []string
	for _, d := range s.Refresh() {
		told = append(told, d.Message.Text)
	}
	if !slices.ContainsFunc(told, func(t string) bool { return strings.Contains(t, "strikes 12") }) {
		t.Fatalf("the strike was lost with the failed operation: %q", told)
	}
}

// An operation that applies a command and then fails is thrown away
// whole, in the core game too: the bell was never rung.
func TestSessionRollsBackAFailedOperation(t *testing.T) {
	d, _, err := Compile("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	var published []string
	var mu sync.Mutex
	session := NewSession(s, fixedClock{}, func(out []Delivery) {
		mu.Lock()
		defer mu.Unlock()
		for _, d := range out {
			published = append(published, d.Message.Text)
		}
	})
	defer session.Stop()
	ctx := context.Background()
	if _, err := session.Do(ctx, func(s *State, now int64) (any, []Delivery, error) {
		out, _ := s.Apply("ann", "ring bell", now)
		return nil, out, errors.New("refused after the command ran")
	}); err == nil {
		t.Fatal("the operation didn't fail")
	}
	rings, err := session.Do(ctx, func(s *State, _ int64) (any, []Delivery, error) {
		return s.play.game.Get("bell", "Bell", "rings"), nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if rings != int64(0) {
		t.Errorf("the failed ring counted: rings = %v", rings)
	}
	mu.Lock()
	defer mu.Unlock()
	if slices.ContainsFunc(published, func(t string) bool { return strings.Contains(t, "Ding.") }) {
		t.Fatalf("the failed operation's bell was told: %q", published)
	}
}

// stepClock is a clock a test moves by hand.
type stepClock struct{ ms atomic.Int64 }

func (c *stepClock) Now() time.Time { return time.UnixMilli(c.ms.Load()) }

// A join that seats and greets a player and then fails is thrown away
// whole: the player never arrives, and the timer output that came due
// meanwhile reaches the players with the next operation that succeeds.
func TestSessionKeepsTimerOutputOfAFailedArrival(t *testing.T) {
	d, _, err := Compile("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	// The clock strikes 90 s into play, heard only in the gallery.
	for _, step := range []string{"north", "up"} {
		if _, err := s.Apply("ann", step, 0); err != nil {
			t.Fatal(err)
		}
	}
	s.Refresh()
	var published []string
	var mu sync.Mutex
	clock := &stepClock{}
	session := NewSession(s, clock, func(out []Delivery) {
		mu.Lock()
		defer mu.Unlock()
		for _, d := range out {
			published = append(published, d.Message.Text)
		}
	})
	defer session.Stop()
	ctx := context.Background()
	clock.ms.Store(90001)
	if _, err := session.Do(ctx, func(s *State, now int64) (any, []Delivery, error) {
		if err := s.Add("bo", "Bo"); err != nil {
			return nil, nil, err
		}
		return nil, nil, errors.New("refused after Bo arrived")
	}); err == nil {
		t.Fatal("the join didn't fail")
	}
	if _, err := session.Do(ctx, func(*State, int64) (any, []Delivery, error) { return nil, nil, nil }); err != nil {
		t.Fatal(err)
	}
	// Bo isn't in the core game either: not a player, not in Ann's party.
	party, err := session.Do(ctx, func(s *State, _ int64) (any, []Delivery, error) {
		var names []string
		for _, p := range s.play.game.With("Player") {
			names = append(names, s.play.game.Name(p))
		}
		for _, m := range s.play.game.RoomPane(s.play.entity["ann"]).Party {
			names = append(names, m.Name)
		}
		return names, nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.ContainsFunc(published, func(t string) bool { return strings.Contains(t, "strikes 12") }) {
		t.Fatalf("the strike was lost with the failed join: %q", published)
	}
	if slices.ContainsFunc(published, func(t string) bool { return strings.Contains(t, "Bo") }) {
		t.Fatalf("the failed join was told: %q", published)
	}
	if slices.Contains(party.([]string), "Bo") {
		t.Fatalf("the failed join left Bo in the game: %q", party)
	}
}

// A view whose component a system detaches is cleared on the client, and
// sent whole again when the component comes back.
func TestDetachedViewIsCleared(t *testing.T) {
	d, _, err := Compile("testdata/blindfold")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	room := func(command string) []string {
		t.Helper()
		if _, err := s.Apply("ann", command, 0); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range s.Refresh() {
			if d.Message.Type == "room" {
				raw, _ := json.Marshal(d.Message)
				out = append(out, string(raw))
			}
		}
		return out
	}
	if got := room("wear blindfold"); !slices.Equal(got, []string{`{"type":"room"}`}) {
		t.Fatalf("after detaching RoomView: %q", got)
	}
	if got := room("look"); len(got) != 0 {
		t.Fatalf("the clear was sent twice: %q", got)
	}
	if got := room("unwear blindfold"); len(got) != 1 || !strings.Contains(got[0], "The Parlour") {
		t.Fatalf("after attaching RoomView again: %q", got)
	}
}

// A system that waits carries on in a later operation: the session's
// journal keeps the live game, so the paused script is still there.
func TestSessionResumesAWait(t *testing.T) {
	d, _, err := Compile("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	var published []string
	var mu sync.Mutex
	clock := &stepClock{}
	session := NewSession(s, clock, func(out []Delivery) {
		mu.Lock()
		defer mu.Unlock()
		for _, d := range out {
			published = append(published, d.Message.Text)
		}
	})
	defer session.Stop()
	ctx := context.Background()
	for _, line := range []string{"east", "press 1"} {
		if _, err := session.Do(ctx, func(s *State, now int64) (any, []Delivery, error) {
			out, err := s.Apply("ann", line, now)
			return nil, out, err
		}); err != nil {
			t.Fatal(err)
		}
	}
	clock.ms.Store(3000)
	if _, err := session.Do(ctx, func(*State, int64) (any, []Delivery, error) { return nil, nil, nil }); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.ContainsFunc(published, func(t string) bool { return strings.Contains(t, "rattles open on the First-Floor Landing") }) {
		t.Fatalf("the car never arrived: %q", published)
	}
}

// TestCorePhases plays a core world with a lobby: only the host starts
// it, the opening moves the party on, and once a system ends the game the
// server sends the final report and takes only commands that change
// nothing.
func TestCorePhases(t *testing.T) {
	d, _, err := Compile("testdata/finale")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add("bo", "Bo"); err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	if v := s.View("ann"); v.Phase != "lobby" || v.Room.ID != "hall" || v.ElapsedMS != 0 {
		t.Fatalf("in the lobby: %+v", v)
	}
	if n := s.Notice("ann", true, false); !strings.Contains(n, "Type start when everyone's in.") {
		t.Errorf("host's notice %q", n)
	}
	if _, err := s.Apply("bo", "start", 2000); !isCode(err, "HOST_ONLY") {
		t.Fatalf("Bo started the game: %v", err)
	}
	if _, err := s.Apply("ann", "start", 2000); err != nil {
		t.Fatal(err)
	}
	out := s.Refresh()
	if !slices.ContainsFunc(out, func(d Delivery) bool { return d.Recipients[0] == "ann" && d.Message.Text == "Off we go." }) {
		t.Errorf("start told Ann %+v", out)
	}
	if _, err := s.Apply("ann", "start", 2500); !isCode(err, "ALREADY_STARTED") {
		t.Errorf("started twice: %v", err)
	}
	s.Advance(4000)
	s.Refresh()
	if v := s.View("bo"); v.Phase != "playing" || v.Room.ID != "stage" {
		t.Fatalf("after the opening: %+v", v)
	}
	if err := s.Add("cy", "Cy"); !isCode(err, "STARTED") {
		t.Errorf("Cy joined a started game: %v", err)
	}
	if _, err := s.Apply("bo", "take trophy", 5000); err != nil {
		t.Fatal(err)
	}
	var report *protocol.ReportPane
	for _, d := range s.Refresh() {
		if d.Message.Type == "report" && d.Recipients[0] == "bo" {
			report, _ = d.Message.Pane.(*protocol.ReportPane)
		}
	}
	if report == nil || !report.Won || report.Title != "Victory" || report.Summary != "Bo lifts the trophy." ||
		!slices.Equal(report.Stats, []string{"Party size   2", "Time   00:03", "Rooms on your map   2", "Items carried   1"}) {
		t.Fatalf("report %+v", report)
	}
	if v := s.View("ann"); v.Phase != "finished" {
		t.Errorf("phase %q", v.Phase)
	}
	if _, err := s.Apply("ann", "drop trophy", 6000); !isCode(err, "FINISHED") {
		t.Errorf("a finished game took drop: %v", err)
	}
	// A finished game's clock stops: Apply doesn't move it, so advance.
	before := s.View("ann").ElapsedMS
	s.Advance(9000)
	if _, err := s.Apply("ann", "look", 9000); err != nil {
		t.Errorf("look after the end: %v", err)
	}
	if after := s.View("ann").ElapsedMS; after != before {
		t.Errorf("the game's time moved after the end: %d, then %d", before, after)
	}
}

// TestHostLeaves: a guest who leaves early is gone and the game goes on;
// the host leaving early ends it for everyone, who read a report.
func TestHostLeaves(t *testing.T) {
	d, _, err := Compile("testdata/finale")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct{ id, name string }{{"bo", "Bo"}, {"cy", "Cy"}} {
		if err := s.Add(p.id, p.name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Apply("ann", "start", 2000); err != nil {
		t.Fatal(err)
	}
	s.Advance(4000)
	s.Refresh()
	s.Leave("cy", 4500)
	out := s.Refresh()
	if !slices.ContainsFunc(out, func(d Delivery) bool { return d.Recipients[0] == "bo" && d.Message.Text == "Cy has left the game." }) {
		t.Errorf("Cy's leaving told Bo %+v", out)
	}
	if s.Finished() {
		t.Fatal("a guest's leaving ended the game")
	}
	s.Leave("ann", 5000)
	if !s.Finished() {
		t.Fatal("the host left and the game went on")
	}
	var report *protocol.ReportPane
	for _, d := range s.Refresh() {
		if d.Message.Type == "report" && d.Recipients[0] == "bo" {
			report, _ = d.Message.Pane.(*protocol.ReportPane)
		}
	}
	if report == nil || report.Won || report.Title != "Game over" || report.Summary != "Ann left, so the game is over." {
		t.Fatalf("report %+v", report)
	}
}

func isCode(err error, code string) bool {
	var e *protocol.Error
	return errors.As(err, &e) && e.Code == code
}

type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.UnixMilli(0) }

// The hotel's rain and wipers reach a player in the car as sound
// messages, after the lines, as JSON a client reads.
func TestSoundCuesReachTheClient(t *testing.T) {
	d, _, err := Compile("../../worlds/hotel")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 1000)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range s.Refresh() {
		if d.Message.Type == "sound" {
			raw, _ := json.Marshal(d.Message)
			got = append(got, string(raw))
		}
	}
	want := []string{
		`{"type":"sound","sound":"rain-roof","loop":true}`,
		`{"type":"sound","sound":"wipers","volume_db":-2,"loop":true}`,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("sounds %q, want %q", got, want)
	}
}

// The clock ticks every second. While nothing in the game changes, a
// refresh doesn't draw the panes again (drawing raises draw_room, which
// would fill the game's log); a player who has been sent none, as after
// Forget, still gets them.
func TestQuietTickDrawsNoPanes(t *testing.T) {
	d, _, err := Compile("testdata/blindfold")
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.New("GAME", "ann", "Ann", 0)
	if err != nil {
		t.Fatal(err)
	}
	g := s.play.game
	g.SetTracing(true)
	s.Refresh()
	draws := func() int {
		n := 0
		for _, tr := range g.TakeTrace() {
			if tr.Signal == "draw_room" && tr.Kind == core.TraceSignal {
				n++
			}
		}
		return n
	}
	if draws() == 0 {
		t.Fatal("the first refresh drew no room pane")
	}
	s.Advance(1000)
	s.Refresh()
	if n := draws(); n != 0 {
		t.Errorf("a quiet tick drew the room %d times", n)
	}
	s.Forget("ann")
	if got := s.Refresh(); !slices.ContainsFunc(got, func(d Delivery) bool { return d.Message.Type == "room" }) {
		t.Errorf("after Forget the room pane wasn't sent: %+v", got)
	}
	draws() // what the refresh after Forget drew
	if _, err := s.Apply("ann", "look", 0); err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	if draws() == 0 {
		t.Error("a command that told Ann something didn't draw the panes")
	}
}
