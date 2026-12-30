package core

import (
	"maps"
	"slices"
)

// A game can keep a trace of everything that happens in it: commands,
// signals, the systems that ran, every change, every line told and every
// failure. The server writes it to the game's event log, so a run can be
// read back after the game. Tracing is off until Trace turns it on.
//
// Changes an operation makes are traced as they happen; Rollback drops
// the trace of an operation it undoes, so the trace holds only what
// really happened.

// TraceKind is what a Trace records.
type TraceKind int

const (
	// TraceCommand is a line a player typed: Entity and Text.
	TraceCommand TraceKind = iota + 1
	// TraceSignal is a signal being handled: Signal, Entity (from), By,
	// Depth and Args.
	TraceSignal
	// TraceSystem is a system running on a signal for Entity: System,
	// Package and Signal.
	TraceSystem
	// TraceMove is Entity moved from Was to Value ("" is offstage), Via an
	// exit if any.
	TraceMove
	// TraceAttach and TraceDetach are a component of Entity's added or
	// taken away.
	TraceAttach
	TraceDetach
	// TraceSet is Component.Field of Entity changed from Was to Value.
	TraceSet
	// TraceLine is a line told to the player Entity: Stream, Text, Style.
	TraceLine
	// TraceProblem is something that went wrong: Text, and System and
	// Signal when a system failed.
	TraceProblem
	// TraceJoin is a player joining: their entity, and their name in Text.
	TraceJoin
)

// Trace is one thing that happened, at game time At.
type Trace struct {
	Kind   TraceKind
	At     int64
	Entity Entity
	By     Entity
	Signal string
	Depth  int
	Args   map[string]string
	System string
	// Package is the system's component package.
	Package   string
	Component string
	Field     string
	Value     string
	Was       string
	Via       Entity
	Stream    string
	Text      string
	Style     string
}

// SetTracing turns the trace on or off.
func (g *Game) SetTracing(on bool) {
	g.tracing = on
	if !on {
		g.trace = nil
	}
}

// TakeTrace returns what happened since the last call, oldest first, and
// forgets it. Call it outside an operation: an open one could still be
// rolled back.
func (g *Game) TakeTrace() []Trace {
	t := g.trace
	g.trace = nil
	return t
}

// TraceCommand adds a line a player typed to the trace. The server calls
// it for every line, including those it answers itself, such as start.
func (g *Game) TraceCommand(player Entity, line string) {
	g.record(Trace{Kind: TraceCommand, Entity: player, Text: line})
}

// Problem adds a problem to the trace, such as a command the server
// refused.
func (g *Game) Problem(text string) {
	g.record(Trace{Kind: TraceProblem, Text: text})
}

func (g *Game) record(t Trace) {
	switch t.Kind {
	case TraceMove, TraceAttach, TraceDetach, TraceSet, TraceJoin, TraceLine:
		g.changes++
	}
	if !g.tracing {
		return
	}
	t.At = g.now
	g.trace = append(g.trace, t)
}

// Changes counts the moves, attaches, detaches, sets, joins and lines
// told so far. Panes are drawn from the game's state, so while it stays
// the same they would come out the same.
func (g *Game) Changes() uint64 { return g.changes }

// traceArgs is a signal's arguments as text.
func traceArgs(args map[string]any) map[string]string {
	if len(args) == 0 {
		return nil
	}
	out := make(map[string]string, len(args))
	for _, k := range slices.Sorted(maps.Keys(args)) {
		out[k] = traceText(args[k])
	}
	return out
}

// traceText is a value as the trace shows it: lists in brackets, so an
// empty list and an empty string differ.
func traceText(v any) string {
	if l, ok := v.([]any); ok {
		s := "["
		for i, item := range l {
			if i > 0 {
				s += ", "
			}
			s += traceText(item)
		}
		return s + "]"
	}
	return text(v)
}
