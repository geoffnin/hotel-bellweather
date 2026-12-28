package game

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hotel-bellweather/internal/telemetry"
	"hotel-bellweather/internal/telemetry/telemetrypb"
)

// A game with a log directory writes everything that happens to a file
// of its own: who joined, what they typed, the signals, the systems that
// ran, the changes and the lines told. A refused command is a problem,
// and its own changes, undone, are not in the log.
func TestGameWritesItsLog(t *testing.T) {
	d, _, err := Compile("../../worlds/playground")
	if err != nil {
		t.Fatal(err)
	}
	d.LogDir = t.TempDir()
	s, err := d.NewLogged("GAME", "ann", "Ann", 1000)
	if err != nil {
		t.Fatal(err)
	}
	session := NewSession(s, fixedClock{}, func([]Delivery) {})
	ctx := context.Background()
	for _, line := range []string{"ring bell", "north"} {
		if _, err := session.Do(ctx, func(s *State, now int64) (any, []Delivery, error) {
			out, err := s.Apply("ann", line, now)
			return nil, out, err
		}); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
	}
	if _, err := session.Do(ctx, func(s *State, now int64) (any, []Delivery, error) {
		_, err := s.Apply("nobody", "look", now)
		return nil, nil, err
	}); err == nil {
		t.Fatal("a command from nobody worked")
	}
	// An operation that fails after a command is undone, trace and all.
	if _, err := session.Do(ctx, func(s *State, now int64) (any, []Delivery, error) {
		if _, err := s.Apply("ann", "south", now); err != nil {
			return nil, nil, err
		}
		return nil, nil, errors.New("undone")
	}); err == nil {
		t.Fatal("the failing operation worked")
	}
	if keep := os.Getenv("BELLWEATHER_KEEP_LOG"); keep != "" {
		defer func() {
			files, _ := filepath.Glob(filepath.Join(d.LogDir, "*.binpb"))
			b, _ := os.ReadFile(files[0])
			_ = os.WriteFile(keep, b, 0o644)
		}()
	}
	session.Stop()

	files, _ := filepath.Glob(filepath.Join(d.LogDir, "playground-*-GAME.binpb"))
	if len(files) != 1 {
		entries, _ := os.ReadDir(d.LogDir)
		t.Fatalf("log files %v in %v", files, entries)
	}
	var kinds []string
	var commands, problems []string
	moved := false
	err = telemetry.ReadFile(files[0], func(e *telemetrypb.Event) error {
		if e.GetGame() != "GAME" {
			t.Errorf("event of game %q", e.GetGame())
		}
		switch p := e.GetPayload().(type) {
		case *telemetrypb.Event_GameStarted:
			kinds = append(kinds, "started:"+p.GameStarted.GetWorld())
		case *telemetrypb.Event_PlayerJoined:
			kinds = append(kinds, "joined:"+p.PlayerJoined.GetName())
		case *telemetrypb.Event_Command:
			commands = append(commands, p.Command.GetText())
		case *telemetrypb.Event_Change:
			c := p.Change
			if c.GetOp() == telemetrypb.Op_OP_MOVE && c.GetValue() == "corridor" && c.GetVia() != "" {
				moved = true
			}
		case *telemetrypb.Event_Problem:
			problems = append(problems, p.Problem.GetText())
		case *telemetrypb.Event_GameEnded:
			kinds = append(kinds, "ended")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(kinds, " ") != "started:playground joined:Ann ended" {
		t.Errorf("game events %v", kinds)
	}
	if strings.Join(commands, "|") != "ring bell|north" {
		t.Errorf("commands %v", commands)
	}
	if !moved {
		t.Error("the walk north isn't in the log")
	}
	if len(problems) != 2 || !strings.Contains(problems[0], "refused") || !strings.Contains(problems[1], "undone") {
		t.Errorf("problems %v", problems)
	}
}
