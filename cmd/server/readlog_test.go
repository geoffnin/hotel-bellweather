package main

import (
	"path/filepath"
	"strings"
	"testing"

	"hotel-bellweather/internal/telemetry"
	"hotel-bellweather/internal/telemetry/telemetrypb"
)

// A log reads as one line per event, what a signal causes indented under
// it, and text of several lines kept in its column.
func TestPrintLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.binpb")
	f, err := telemetry.CreateFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []*telemetrypb.Event{
		{Game: "G", Payload: &telemetrypb.Event_GameStarted{GameStarted: &telemetrypb.GameStarted{World: "hotel", WorldName: "Hotel"}}},
		{GameMs: 61500, Payload: &telemetrypb.Event_Command{Command: &telemetrypb.Command{Entity: "player-1", Text: "ring bell"}}},
		{GameMs: 61500, Payload: &telemetrypb.Event_Signal{Signal: &telemetrypb.Signal{Name: "ring", From: "bell", By: "player-1"}}},
		{GameMs: 61500, Payload: &telemetrypb.Event_SystemRun{SystemRun: &telemetrypb.SystemRun{System: "ring", Package: "bell", Signal: "ring", Entity: "bell"}}},
		{GameMs: 61500, Payload: &telemetrypb.Event_Change{Change: &telemetrypb.Change{Op: telemetrypb.Op_OP_SET, Entity: "bell", Component: "Bell", Field: "rung_once", Was: "false", Value: "true"}}},
		{GameMs: 61500, Payload: &telemetrypb.Event_Output{Output: &telemetrypb.Output{Entity: "player-1", Stream: "command", Text: "Ding.\nAgain."}}},
		{GameMs: 61500, Payload: &telemetrypb.Event_Problem{Problem: &telemetrypb.Problem{Text: "refused: FINISHED"}}},
	} {
		if err := f.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := printLog(&b, path); err != nil {
		t.Fatal(err)
	}
	want := `00:00.000 game G started: world hotel (Hotel), server , content 
01:01.500 player-1> ring bell
01:01.500   signal ring at bell by player-1
01:01.500     system "ring" (bell) for bell
01:01.500       set bell Bell.rung_once: "false" -> "true"
01:01.500       tell player-1 [command] Ding.
                  Again.
01:01.500 PROBLEM: refused: FINISHED
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}
