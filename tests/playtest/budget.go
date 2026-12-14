package playtest

import (
	"context"
	"hotel-bellweather/tests/playtest/playtestpb"
	"sync"
	"time"
)

// Budget tracks spend across every bot in a run. A call reserves its worst
// case first and settles at its real cost, so concurrent bots can't overshoot.
type Budget struct {
	mu                    sync.Mutex
	limit, spent, pending float64
}

func NewBudget(limitUSD float64) *Budget { return &Budget{limit: limitUSD} }

// Reserve holds amount for one call, or reports that it no longer fits.
func (b *Budget) Reserve(amount float64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.spent+b.pending+amount > b.limit {
		return false
	}
	b.pending += amount
	return true
}

// Settle releases a reservation and records what the call really cost.
func (b *Budget) Settle(reserved, actual float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pending -= reserved
	b.spent += actual
}

// Spent is the total recorded so far.
func (b *Budget) Spent() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.spent
}

// Cost prices one call's usage. Prompt size decides whether long-prompt rates apply.
func Cost(p *playtestpb.ModelPrice, u Usage) float64 {
	if p == nil {
		return 0
	}
	r := p.GetRates()
	if t := p.GetLongPromptTokens(); t > 0 && u.Input+u.CacheWrite+u.CacheRead > t && p.GetLongRates() != nil {
		r = p.GetLongRates()
	}
	return (float64(u.Input)*r.GetInput() + float64(u.CacheWrite)*r.GetCacheWrite() +
		float64(u.CacheRead)*r.GetCacheRead() + float64(u.Output)*r.GetOutput()) / 1e6
}

// WorstCase prices a call as if its whole prompt were uncached and written to
// the cache, and it used every output token allowed.
func WorstCase(p *playtestpb.ModelPrice, promptTokens, maxOutput int64) float64 {
	if p == nil {
		return 0
	}
	r := p.GetRates()
	if t := p.GetLongPromptTokens(); t > 0 && promptTokens > t && p.GetLongRates() != nil {
		r = p.GetLongRates()
	}
	return (float64(promptTokens)*max(r.GetInput(), r.GetCacheWrite()) + float64(maxOutput)*r.GetOutput()) / 1e6
}

// estimateTokens is a cheap upper estimate of a text's token count.
func estimateTokens(s string) int64 { return int64(len(s))/3 + 1 }

// Clock runs game time at a fixed multiple of real time. The servers in a
// run use it as their game clock, and bots use it for reading and typing
// delays, so pressure feels the same at any speed.
type Clock struct {
	start time.Time
	speed float64
}

func NewClock(speed float64) *Clock { return &Clock{start: time.Now(), speed: speed} }

// Now is the current game time.
func (c *Clock) Now() time.Time {
	return c.start.Add(time.Duration(float64(time.Since(c.start)) * c.speed))
}

// Elapsed is game time since the clock started.
func (c *Clock) Elapsed() time.Duration { return c.Now().Sub(c.start) }

// Real converts a game duration to real time.
func (c *Clock) Real(game time.Duration) time.Duration {
	return time.Duration(float64(game) / c.speed)
}

// Sleep waits for a game duration, or until ctx ends.
func (c *Clock) Sleep(ctx context.Context, game time.Duration) error {
	if game <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(c.Real(game))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
