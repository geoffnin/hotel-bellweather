package game

// DefaultRideMS is the shortest time between ride lines when the world
// doesn't say. The gap is drawn at random up to twice as long.
const DefaultRideMS int64 = 20_000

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

// rideGap is the time until the next ride line: between the world's
// ride_ms and twice that, so the details drip in at uneven intervals.
func (s *State) rideGap() int64 {
	base := s.manifest.RideMS
	if base <= 0 {
		base = DefaultRideMS
	}
	return base + s.random(base+1)
}

// rideLine picks a ride line at random, never the one just shown.
func (s *State) rideLine() string {
	ride := s.manifest.Ride
	i := int(s.random(int64(len(ride))))
	if len(ride) > 1 && i == s.rideLast {
		i = (i + 1 + int(s.random(int64(len(ride)-1)))) % len(ride)
	}
	s.rideLast = i
	return ride[i]
}

// Advance coalesces overdue chimes after a stall and pauses empty games after
// grace. It also narrates the ride while the party waits, and plays out a
// paced arrival after the host starts.
func (s *State) Advance(now int64) ([]Delivery, bool) {
	if now < s.LastTime {
		now = s.LastTime
	}
	end := now
	if s.EmptySince != nil {
		end = min(end, *s.EmptySince+GraceMS)
	}
	previous := s.ElapsedMS
	if s.started && !s.Paused {
		s.ElapsedMS += max(int64(0), end-s.LastTime)
	}
	s.LastTime = now
	changed := false
	if s.EmptySince != nil && now >= *s.EmptySince+GraceMS && !s.Paused {
		s.Paused = true
		changed = true
	}
	var out []Delivery
	if ride := s.manifest.Ride; !s.started && len(ride) > 0 && s.EmptySince == nil && now >= s.rideAt {
		// One line per tick, however long the stall: a ride doesn't catch up.
		line := s.rideLine()
		s.rideAt = now + s.rideGap()
		out = append(out, s.Event(s.partyIDs(), "world", "travel", line, nil))
		changed = true
	}
	for s.arrivalNext >= 0 && now >= s.arrivalAt {
		out = append(out, s.arrive()...)
		s.arrivalAt += s.manifest.ArrivalPaceMS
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
		for room != (entity{}) {
			if _, ok := s.rooms[room]; ok {
				break
			}
			room = s.parent(room)
		}
		if room == (entity{}) {
			continue
		}
		var heard map[entity]bool
		if clock.SoundHops != 0 {
			heard = s.audible(room, clock.SoundHops)
		}
		changed = true
		for _, p := range s.seatOrder {
			if heard != nil && !heard[s.parent(p)] {
				continue
			}
			text := clock.Far
			if s.parent(p) == room {
				text = clock.Near
			}
			out = append(out, s.Event([]string{p.id}, "world", "chime", text, map[string]any{"clock": e.id, "number": due, "elapsedMs": due * clock.IntervalMS}))
		}
	}
	return out, changed
}

// arrive plays the next arrival line, or, after the last one, takes the
// party into the entry room.
func (s *State) arrive() []Delivery {
	lines := s.manifest.Arrival
	if s.arrivalNext < len(lines) {
		line := lines[s.arrivalNext]
		s.arrivalNext++
		return []Delivery{s.Event(s.partyIDs(), "world", "travel", line, nil)}
	}
	s.arrivalNext = -1
	var out []Delivery
	for _, e := range s.seatOrder {
		entry := roomID(s.manifest.Entry)
		if s.manifest.KeepPositions {
			entry = s.parent(e)
		}
		out = append(out, s.enter(e, entry, "arrived")...)
	}
	return out
}

func (s *State) partyIDs() []string {
	ids := make([]string, 0, len(s.seatOrder))
	for _, p := range s.seatOrder {
		ids = append(ids, p.id)
	}
	return ids
}
