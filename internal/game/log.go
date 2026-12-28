package game

import (
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"

	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/telemetry"
	"hotel-bellweather/internal/telemetry/telemetrypb"
)

// A game can write everything that happens in it to a log file of its own
// (see Definitions.LogDir): what players typed, every signal, every system
// that ran, every change and every line told, in order. It is for reading
// a game back afterwards: `bellweather-server -read-log FILE` prints one.

// ServerVersion names the server's build in game logs. Release builds
// set it.
var ServerVersion = "dev"

// gameLog is a game's open log file. A State's clones share it.
type gameLog struct {
	file  *telemetry.File
	code  string
	world string
	// ended is whether GameEnded has been written.
	ended bool
}

// openLog starts the game's log file, if its world has a LogDir, and
// turns on the game's trace.
func (s *State) openLog(now int64) {
	if s.LogDir == "" {
		return
	}
	at := time.UnixMilli(now).UTC().Format("20060102-150405")
	path := filepath.Join(s.LogDir, fmt.Sprintf("%s-%s-%s.binpb", s.world.ID, at, s.Code))
	f, err := telemetry.CreateFile(path)
	if err != nil {
		log.Printf("game %s: no log: %v", s.Code, err)
		return
	}
	s.log = &gameLog{file: f, code: s.Code, world: s.Fingerprint()}
	s.play.game.SetTracing(true)
	s.logEvent(&telemetrypb.Event{Payload: &telemetrypb.Event_GameStarted{GameStarted: &telemetrypb.GameStarted{
		World: s.world.ID, WorldName: s.world.Name, ServerVersion: ServerVersion,
	}}})
}

// LogPath is the game's log file, or "" if it has none.
func (s *State) LogPath() string {
	if s.log == nil {
		return ""
	}
	return s.log.file.Path
}

func (s *State) logEvent(e *telemetrypb.Event) {
	if s.log == nil {
		return
	}
	e.TimeMs = time.Now().UnixMilli()
	e.Game = s.log.code
	e.WorldFingerprint = s.log.world
	if e.GameMs == 0 {
		e.GameMs = s.ElapsedMS
	}
	if err := s.log.file.Write(e); err != nil {
		log.Printf("game %s: writing its log: %v", s.log.code, err)
	}
}

// writeLog writes what the game traced since the last call, and that the
// game ended if it has. failed is the error that undid an operation, if
// one did.
func (s *State) writeLog(failed error) {
	if s.log == nil {
		return
	}
	g := s.play.game
	if failed != nil {
		g.Problem("refused: " + failed.Error())
	}
	for _, t := range g.TakeTrace() {
		s.logEvent(traceEvent(t))
	}
	if !s.log.ended && s.Finished() {
		s.endLog()
	}
}

// closeLog writes that the game ended, if it hasn't yet, and closes the
// file.
func (s *State) closeLog() {
	if s.log == nil {
		return
	}
	s.writeLog(nil)
	if !s.log.ended {
		s.endLog()
	}
	if err := s.log.file.Close(); err != nil {
		log.Printf("game %s: closing its log: %v", s.log.code, err)
	}
	s.log = nil
}

func (s *State) endLog() {
	s.log.ended = true
	g := s.play.game
	w := g.WorldEntity()
	won, _ := g.Get(w, "World", "won").(bool)
	outcome, _ := g.Get(w, "World", "outcome").(string)
	s.logEvent(&telemetrypb.Event{Payload: &telemetrypb.Event_GameEnded{GameEnded: &telemetrypb.GameEnded{
		Phase: corePhase(g), Outcome: outcome, Won: won,
	}}})
}

// traceEvent is a trace record as a log event.
func traceEvent(t core.Trace) *telemetrypb.Event {
	e := &telemetrypb.Event{GameMs: t.At}
	switch t.Kind {
	case core.TraceCommand:
		e.Payload = &telemetrypb.Event_Command{Command: &telemetrypb.Command{Entity: t.Entity, Text: t.Text}}
	case core.TraceSignal:
		e.Payload = &telemetrypb.Event_Signal{Signal: &telemetrypb.Signal{Name: t.Signal, From: t.Entity, By: t.By, Depth: int32(t.Depth), Args: t.Args}}
	case core.TraceSystem:
		e.Payload = &telemetrypb.Event_SystemRun{SystemRun: &telemetrypb.SystemRun{System: t.System, Package: t.Package, Signal: t.Signal, Entity: t.Entity, Note: t.Text}}
	case core.TraceMove:
		e.Payload = change(telemetrypb.Op_OP_MOVE, t)
	case core.TraceAttach:
		e.Payload = change(telemetrypb.Op_OP_ATTACH, t)
	case core.TraceDetach:
		e.Payload = change(telemetrypb.Op_OP_DETACH, t)
	case core.TraceSet:
		e.Payload = change(telemetrypb.Op_OP_SET, t)
	case core.TraceJoin:
		e.Payload = &telemetrypb.Event_PlayerJoined{PlayerJoined: &telemetrypb.PlayerJoined{Entity: t.Entity, Name: t.Text}}
	case core.TraceLine:
		e.Payload = &telemetrypb.Event_Output{Output: &telemetrypb.Output{Entity: t.Entity, Stream: t.Stream, Text: t.Text, Style: t.Style}}
	default:
		e.Payload = &telemetrypb.Event_Problem{Problem: &telemetrypb.Problem{Text: strings.TrimSpace(t.Text), System: t.System, Signal: t.Signal, Entity: t.Entity}}
	}
	return e
}

func change(op telemetrypb.Op, t core.Trace) *telemetrypb.Event_Change {
	return &telemetrypb.Event_Change{Change: &telemetrypb.Change{
		Op: op, Entity: t.Entity, Component: t.Component, Field: t.Field, Was: t.Was, Value: t.Value, Via: t.Via,
	}}
}
