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
		out = append(out, s.Event(s.audience(roomID(s.manifest.StartingRoom), entity{}), "world", "travel", line, nil))
		changed = true
	}
	for s.arrivalNext >= 0 && now >= s.arrivalAt {
		out = append(out, s.arrive()...)
		s.arrivalAt += s.manifest.ArrivalPaceMS
		changed = true
	}
	due := s.ElapsedMS / ChimeMS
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

// arrive plays the next arrival line, or, after the last one, takes the
// party into the entry room.
func (s *State) arrive() []Delivery {
	lines := s.manifest.Arrival
	if s.arrivalNext < len(lines) {
		line := lines[s.arrivalNext]
		s.arrivalNext++
		return []Delivery{s.Event(s.audience(roomID(s.manifest.StartingRoom), entity{}), "world", "travel", line, nil)}
	}
	s.arrivalNext = -1
	var out []Delivery
	entry := roomID(s.manifest.Entry)
	for _, e := range s.seatOrder {
		out = append(out, s.enter(e, entry, "arrived")...)
	}
	return out
}
