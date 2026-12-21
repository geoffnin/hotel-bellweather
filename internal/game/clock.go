package game

// DefaultWaitingMS is the shortest time between waiting lines when the
// world doesn't say. The gap is drawn at random up to twice as long.
const DefaultWaitingMS int64 = 20_000

func seed(code string) uint64 {
	h := uint64(14695981039346656037)
	for _, b := range []byte(code) {
		h = (h ^ uint64(b)) * 1099511628211
	}
	return h
}

// random returns a number in [0, n) from the game's own generator
// (splitmix64), kept in State so clones replay it the same way.
func (s *State) random(n int64) int64 {
	s.rng += 0x9e3779b97f4a7c15
	z := s.rng
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z ^= z >> 31
	return int64(z % uint64(n))
}

// waitingGap is the time until the next waiting line: between the world's
// waiting_ms and twice that, so the details drip in at uneven intervals.
func (s *State) waitingGap() int64 {
	base := s.manifest.WaitingMS
	if base <= 0 {
		base = DefaultWaitingMS
	}
	return base + s.random(base+1)
}

// waitingLine picks a waiting line at random, never the one just shown.
func (s *State) waitingLine() string {
	lines := s.manifest.Waiting
	i := int(s.random(int64(len(lines))))
	if len(lines) > 1 && i == s.waitingLast {
		i = (i + 1 + int(s.random(int64(len(lines)-1)))) % len(lines)
	}
	s.waitingLast = i
	return lines[i]
}

// everyone is every player in the game, connected or not.
func (s *State) everyone() []string {
	ids := []string{}
	for _, e := range s.party {
		ids = append(ids, e.clientID())
	}
	return ids
}

// Advance coalesces overdue chimes after a stall and pauses empty games after
// grace. It also narrates the wait while the party is in the lobby, and
// plays out a paced opening after the host starts.
func (s *State) Advance(now int64) ([]Delivery, bool) {
	if s.play != nil {
		return s.coreAdvance(now)
	}
	if now < s.LastTime {
		now = s.LastTime
	}
	end := now
	if s.EmptySince != nil {
		end = min(end, *s.EmptySince+GraceMS)
	}
	previous := s.ElapsedMS
	if s.started && !s.Paused && s.ending == "" {
		s.ElapsedMS += max(int64(0), end-s.LastTime)
	}
	s.LastTime = now
	changed := false
	if s.EmptySince != nil && now >= *s.EmptySince+GraceMS && !s.Paused {
		s.Paused = true
		changed = true
	}
	if s.ending != "" {
		return nil, changed
	}
	var out []Delivery
	if len(s.pending) > 0 && s.pending[0].at <= now {
		out = append(out, s.due(now)...)
		changed = true
	}
	if lines := s.manifest.Waiting; !s.started && len(lines) > 0 && s.EmptySince == nil && now >= s.waitingAt {
		// One line per tick, however long the stall: the wait doesn't catch up.
		line := s.waitingLine()
		s.waitingAt = now + s.waitingGap()
		out = append(out, s.Event(s.everyone(), "world", "travel", line, nil))
		changed = true
	}
	for s.openingNext >= 0 && now >= s.openingAt {
		out = append(out, s.open()...)
		s.openingAt += s.manifest.OpeningPaceMS
		changed = true
	}
	// Count boundaries crossed rather than keeping one mutable timer per clock.
	for _, e := range s.clockOrder {
		clock := s.clocks[e]
		due := s.ElapsedMS / clock.IntervalMS
		if due == previous/clock.IntervalMS || !s.matches(clock.Conditions) {
			continue
		}
		room := e
		for room != (entity("")) {
			if _, ok := s.rooms[room]; ok {
				break
			}
			room = s.parent(room)
		}
		if room == (entity("")) {
			continue
		}
		var heard map[entity]bool
		if !clock.Broadcast {
			heard = s.audible(room, clock.SoundHops)
		}
		changed = true
		for _, p := range s.party {
			if heard != nil && !heard[s.parent(p)] {
				continue
			}
			near := s.parent(p) == room
			text, style := clock.Far, "chime.distant"
			if near {
				text, style = clock.Near, "chime.near"
			}
			d := s.Event([]string{p.clientID()}, "world", "chime", text, map[string]any{"clock": e.clientID(), "number": due, "elapsedMs": due * clock.IntervalMS, "near": near})
			d.Message.Style = style
			out = append(out, d)
		}
	}
	return out, changed
}

// open plays the next opening line. After the last one it moves the party
// to the entry room, if the world names one and doesn't keep positions, or
// else shows each player the room they are in, now that ways out of the
// lobby are open.
func (s *State) open() []Delivery {
	lines := s.manifest.Opening
	if s.openingNext < len(lines) {
		line := lines[s.openingNext]
		s.openingNext++
		return []Delivery{s.Event(s.everyone(), "world", "travel", line, nil)}
	}
	s.openingNext = -1
	var out []Delivery
	for _, e := range s.party {
		if s.manifest.Entry != "" && !s.manifest.KeepPositions {
			out = append(out, s.enter(e, entity(s.manifest.Entry), "arrived")...)
			continue
		}
		room := s.parent(e)
		out = append(out, s.Event([]string{e.clientID()}, "command", "arrived", s.lookText(e, room), map[string]any{"room": room.clientID()}))
		s.see(e, room)
	}
	return out
}
