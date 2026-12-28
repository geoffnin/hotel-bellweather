package core

import (
	"crypto/rand"
	"encoding/binary"
)

// The game's random numbers come from its own generator, splitmix64,
// whose whole state is one number. A game plays the same from its seed
// and its commands, and the undo journal keeps the state, so a command
// that is rolled back takes its rolls back too. Scripts use it through
// the "bellweather/rng" module.

// seedRNG starts the generator: from the World's seed if it has one, as
// tests do, or else from a seed drawn for this game.
func (g *Game) seedRNG() {
	if w := g.worldEntity(); w != "" {
		if s, _ := g.raw(w, cWorld, "seed").(int64); s != 0 {
			g.rng = uint64(s)
			return
		}
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	g.rng = binary.LittleEndian.Uint64(b[:])
}

// random is the next number in [0, 1).
func (g *Game) random() float64 {
	g.rng += 0x9e3779b97f4a7c15
	z := g.rng
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z ^= z >> 31
	return float64(z>>11) / (1 << 53)
}
