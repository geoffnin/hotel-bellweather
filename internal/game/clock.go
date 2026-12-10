package game

import "hotel-bellweather/internal/world"

// Advance coalesces overdue chimes after a stall and pauses empty games after grace.
// Time progression itself stays in memory; chimes and pause transitions are checkpoints.
func Advance(w *world.World, s *State, now int64) ([]Delivery, bool) {
	if now < s.LastTime {
		now = s.LastTime
	}
	end := now
	if s.EmptySince != nil {
		end = min(end, *s.EmptySince+GraceMS)
	}
	if s.Phase == "hotel" && !s.Paused {
		s.ElapsedMS += max(int64(0), end-s.LastTime)
	}
	s.LastTime = now
	changed := false
	if s.EmptySince != nil && now >= *s.EmptySince+GraceMS && !s.Paused {
		s.Paused = true
		changed = true
	}
	due := s.ElapsedMS / ChimeMS
	var out []Delivery
	if due > s.Chimes {
		s.Chimes = due
		changed = true
		for _, p := range s.Players {
			text := w.Clock.Far
			if p.Room == w.Clock.Room {
				text = w.Clock.Near
			}
			out = append(out, s.Event([]string{p.ID}, "world", "chime", text, map[string]int64{"number": due, "elapsedMs": due * ChimeMS}))
		}
	}
	return out, changed
}
