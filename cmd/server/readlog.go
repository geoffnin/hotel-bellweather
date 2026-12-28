package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"hotel-bellweather/internal/telemetry"
	"hotel-bellweather/internal/telemetry/telemetrypb"
)

// printLog prints a game's log as one line per event: the game time, then
// what happened. What a signal causes is indented under it, one step per
// signal in the chain.
func printLog(w io.Writer, path string) error {
	depth := 0
	return telemetry.ReadFile(path, func(e *telemetrypb.Event) error {
		line, indent := describe(e, &depth)
		pad := strings.Repeat("  ", indent)
		// Text of several lines keeps its place under the time.
		line = strings.ReplaceAll(line, "\n", "\n"+strings.Repeat(" ", len("00:00.000 "))+pad+"  ")
		_, err := fmt.Fprintf(w, "%s %s%s\n", clock(e.GetGameMs()), pad, line)
		return err
	})
}

// clock is game time as minutes, seconds and milliseconds.
func clock(ms int64) string {
	return fmt.Sprintf("%02d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}

// describe is an event as a line of text, and how far to indent it.
// depth is the depth of the last signal, which the events it causes sit
// under.
func describe(e *telemetrypb.Event, depth *int) (string, int) {
	switch p := e.GetPayload().(type) {
	case *telemetrypb.Event_GameStarted:
		g := p.GameStarted
		return fmt.Sprintf("game %s started: world %s (%s), server %s, content %s", e.GetGame(), g.GetWorld(), g.GetWorldName(), g.GetServerVersion(), e.GetWorldFingerprint()), 0
	case *telemetrypb.Event_PlayerJoined:
		*depth = -1
		return fmt.Sprintf("%s joins as %q", p.PlayerJoined.GetEntity(), p.PlayerJoined.GetName()), 0
	case *telemetrypb.Event_Command:
		*depth = -1
		return fmt.Sprintf("%s> %s", p.Command.GetEntity(), p.Command.GetText()), 0
	case *telemetrypb.Event_Signal:
		s := p.Signal
		*depth = int(s.GetDepth())
		return fmt.Sprintf("signal %s at %s by %s%s", s.GetName(), or(s.GetFrom(), "nobody"), or(s.GetBy(), "nobody"), args(s.GetArgs())), *depth + 1
	case *telemetrypb.Event_SystemRun:
		r := p.SystemRun
		note := ""
		if r.GetNote() != "" {
			note = ", " + r.GetNote()
		}
		return fmt.Sprintf("system %q (%s) for %s%s", r.GetSystem(), r.GetPackage(), r.GetEntity(), note), *depth + 2
	case *telemetrypb.Event_Change:
		c := p.Change
		var s string
		switch c.GetOp() {
		case telemetrypb.Op_OP_MOVE:
			s = fmt.Sprintf("move %s from %s to %s", c.GetEntity(), or(c.GetWas(), "offstage"), or(c.GetValue(), "offstage"))
			if c.GetVia() != "" {
				s += " via " + c.GetVia()
			}
		case telemetrypb.Op_OP_ATTACH:
			s = fmt.Sprintf("attach %s to %s", c.GetComponent(), c.GetEntity())
		case telemetrypb.Op_OP_DETACH:
			s = fmt.Sprintf("detach %s from %s", c.GetComponent(), c.GetEntity())
		default:
			s = fmt.Sprintf("set %s %s.%s: %q -> %q", c.GetEntity(), c.GetComponent(), c.GetField(), c.GetWas(), c.GetValue())
		}
		return s, *depth + 3
	case *telemetrypb.Event_Output:
		o := p.Output
		style := ""
		if o.GetStyle() != "" {
			style = " " + o.GetStyle()
		}
		return fmt.Sprintf("tell %s [%s%s] %s", o.GetEntity(), o.GetStream(), style, o.GetText()), *depth + 3
	case *telemetrypb.Event_Problem:
		pr := p.Problem
		where := ""
		if pr.GetSystem() != "" {
			where = fmt.Sprintf(" (system %q on %s for %s)", pr.GetSystem(), pr.GetSignal(), pr.GetEntity())
		}
		indent := 0
		if pr.GetSystem() != "" {
			indent = *depth + 3
		}
		return "PROBLEM" + where + ": " + pr.GetText(), indent
	case *telemetrypb.Event_GameEnded:
		g := p.GameEnded
		return fmt.Sprintf("game ended: %s, won %t, %s", g.GetPhase(), g.GetWon(), or(g.GetOutcome(), "no outcome")), 0
	}
	return fmt.Sprintf("other event: %v", e), 0
}

func args(a map[string]string) string {
	if len(a) == 0 {
		return ""
	}
	parts := make([]string, 0, len(a))
	for _, k := range slices.Sorted(maps.Keys(a)) {
		parts = append(parts, fmt.Sprintf("%s=%q", k, a[k]))
	}
	return " {" + strings.Join(parts, " ") + "}"
}

func or(s, otherwise string) string {
	if s == "" {
		return otherwise
	}
	return s
}
