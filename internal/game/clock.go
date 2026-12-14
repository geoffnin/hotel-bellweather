package game

// Advance coalesces overdue chimes after a stall and pauses empty games after grace.
func (s *State) Advance(now int64) ([]Delivery, bool) {
	if now < s.LastTime {
		now = s.LastTime
	}
	end := now
	if s.EmptySince != nil {
		end = min(end, *s.EmptySince+GraceMS)
	}
	if s.started && !s.Paused {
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
		for _, p := range s.seatOrder {
			text := s.manifest.Clock.Far
			if s.parent(p) == roomID(s.manifest.Clock.Room) {
				text = s.manifest.Clock.Near
			}
			out = append(out, s.Event([]string{p.id}, "world", "chime", text, map[string]int64{"number": due, "elapsedMs": due * ChimeMS}))
		}
	}
	return out, changed
}
