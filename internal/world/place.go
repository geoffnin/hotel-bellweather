package world

import (
	"cmp"
	"math"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Steps maps compass directions to grid steps on a map: east is +x, south
// is +y. Exits in other directions (up, down, named ones) don't say where
// the next room sits.
var Steps = map[string][2]int{
	"north": {0, -1}, "south": {0, 1}, "east": {1, 0}, "west": {-1, 0},
	"northeast": {1, -1}, "northwest": {-1, -1}, "southeast": {1, 1}, "southwest": {-1, 1},
}

// Place gives every unplotted room a plot, from the compass directions of
// its exits: a room north of a placed room goes on the cell above it, or the
// nearest free cell when that one is taken. Rooms that no compass exit
// reaches start a new group to the east of the rest of their map. Rooms that
// already have a plot never move. It returns the ids of the rooms it placed,
// in file order.
func Place(c *worldpb.Collection) []string {
	byID := map[string]*worldpb.Entity{}
	// A room may get its Room component from a prototype; prototypes
	// themselves are never placed.
	rooms, docks := map[*worldpb.Entity]bool{}, map[string]bool{}
	resolved, err := Resolve(c.GetEntities())
	if err != nil {
		resolved = c.GetEntities()
	}
	for i, e := range c.GetEntities() {
		byID[e.GetId()] = e
		live := resolved[i].GetPrototype() == nil
		rooms[e] = live && resolved[i].GetRoom() != nil
		docks[e.GetId()] = live && resolved[i].GetDock() != nil
	}
	// The map a room is on: its floor, or its zone when it has no floor.
	mapOf := func(e *worldpb.Entity) string { return e.GetLocation().GetIn() }
	// A room that docks is drawn at its dock, so it never gets a plot.
	placeable := func(e *worldpb.Entity) bool {
		return rooms[e] && !docks[e.GetLocation().GetIn()]
	}

	type link struct {
		to   string
		step [2]int
	}
	links := map[string][]link{}
	// Follow the exits the game uses: inherited and overridden ones, never
	// a prototype's own.
	for _, e := range resolved {
		x := e.GetExit()
		if x == nil || e.GetPrototype() != nil {
			continue
		}
		if s, ok := Steps[x.GetDirection()]; ok {
			links[x.GetFrom()] = append(links[x.GetFrom()], link{x.GetTo(), s})
		}
		if s, ok := Steps[x.GetBack()]; ok {
			links[x.GetTo()] = append(links[x.GetTo()], link{x.GetFrom(), s})
		}
	}

	taken := map[string]map[[2]int]bool{}
	cell := func(m string) map[[2]int]bool {
		if taken[m] == nil {
			taken[m] = map[[2]int]bool{}
		}
		return taken[m]
	}
	var queue []string
	before := map[string]bool{}
	for _, e := range c.GetEntities() {
		if p := e.GetPlot(); (rooms[e] || docks[e.GetId()]) && p != nil {
			cell(mapOf(e))[[2]int{int(p.GetX()), int(p.GetY())}] = true
			if e.GetRoom() != nil {
				queue = append(queue, e.GetId())
			}
			before[e.GetId()] = true
		}
	}
	set := func(e *worldpb.Entity, at [2]int) {
		cell(mapOf(e))[at] = true
		e.Plot = &worldpb.Plot{X: int32(at[0]), Y: int32(at[1])}
	}
	// spread walks out from the queue, placing each unplotted neighbour on
	// the same map.
	spread := func() {
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			from := byID[id]
			for _, l := range links[id] {
				to := byID[l.to]
				if to == nil || !placeable(to) || to.GetPlot() != nil || mapOf(to) != mapOf(from) {
					continue
				}
				want := [2]int{int(from.GetPlot().GetX()) + l.step[0], int(from.GetPlot().GetY()) + l.step[1]}
				set(to, nearestFree(cell(mapOf(to)), want))
				queue = append(queue, l.to)
			}
		}
	}
	spread()
	for _, e := range c.GetEntities() {
		if placeable(e) && e.GetPlot() == nil {
			// A new group starts two cells east of everything on its map.
			at, cells := [2]int{0, 0}, cell(mapOf(e))
			if len(cells) > 0 {
				right := -1 << 31
				for c := range cells {
					right = max(right, c[0])
				}
				at = [2]int{min(right+2, math.MaxInt32), 0}
			}
			set(e, nearestFree(cells, at))
			queue = append(queue, e.GetId())
			spread()
		}
	}
	var placed []string
	for _, e := range c.GetEntities() {
		if placeable(e) && !before[e.GetId()] {
			placed = append(placed, e.GetId())
		}
	}
	return placed
}

// nearestFree is want if it is free, else the free cell closest to it
// (straight-line distance, then reading order). Cells outside the int32
// range a plot can hold are never chosen.
func nearestFree(taken map[[2]int]bool, want [2]int) [2]int {
	best, found := [2]int{}, false
	// Every cell of square ring r is at least r away, so once r*r passes the
	// best distance so far no later ring can do better.
	for r := 0; !found || r*r <= dist(best, want); r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if max(abs(dx), abs(dy)) != r {
					continue
				}
				c := [2]int{want[0] + dx, want[1] + dy}
				if taken[c] || !plottable(c) {
					continue
				}
				if !found || closer(c, best, want) {
					best, found = c, true
				}
			}
		}
	}
	return best
}

func plottable(c [2]int) bool {
	return c[0] >= math.MinInt32 && c[0] <= math.MaxInt32 && c[1] >= math.MinInt32 && c[1] <= math.MaxInt32
}

func dist(a, b [2]int) int { return (a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) }

// closer prefers the smaller straight-line distance, then reading order.
func closer(a, b, want [2]int) bool {
	return cmp.Or(cmp.Compare(dist(a, want), dist(b, want)), cmp.Compare(a[1], b[1]), cmp.Compare(a[0], b[0])) < 0
}

func abs(n int) int { return max(n, -n) }
