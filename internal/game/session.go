package game

import (
	"context"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/internal/world"
	"sync"
	"time"
)

type Clock interface{ Now() time.Time }
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now() }

type Operation func(*State, int64) (any, []Delivery, bool, error)
type result struct {
	value any
	err   error
}
type job struct {
	ctx   context.Context
	op    Operation
	save  saveMode
	reply chan result
}

// SaveMS is how often a changed game is saved while it is running. Moves change only
// memory; a crash can lose up to this much play, while a graceful shutdown loses none.
const SaveMS int64 = 30_000

type saveMode int

const (
	saveLater saveMode = iota // Mark the game changed; a later checkpoint saves it.
	saveIfDue                 // Save if the game changed and SaveMS has passed since the last save.
	saveNow                   // Save if the game changed, before replying or publishing.
)

// Session is an actor: only its owning goroutine can read/write active state.
type Session struct {
	world   *world.World
	queue   chan job
	done    chan struct{}
	stopped chan struct{}
	once    sync.Once
}

func NewSession(w *world.World, initial *State, clock Clock, save func(*State) error, publish func([]Delivery)) *Session {
	s := &Session{world: w, queue: make(chan job, 128), done: make(chan struct{}), stopped: make(chan struct{})}
	go func() {
		defer close(s.stopped)
		state := initial.Clone()
		// The initial state is already in storage, or is re-derived on restore.
		dirty := false
		savedAt := clock.Now().UnixMilli()
		for {
			select {
			case <-s.done:
				return
			case j := <-s.queue:
				if err := j.ctx.Err(); err != nil {
					j.reply <- result{err: err}
					continue
				}
				candidate := state.Clone()
				now := clock.Now().UnixMilli()
				out, changed := Advance(w, candidate, now)
				value, events, mutated, err := j.op(candidate, now)
				pending := dirty || changed || mutated
				if err == nil && pending && (j.save == saveNow || j.save == saveIfDue && now-savedAt >= SaveMS) {
					// A failed save discards this job's changes, as before; earlier unsaved
					// changes stay in memory and are retried by the next checkpoint.
					if err = save(candidate); err == nil {
						pending, savedAt = false, now
					}
				}
				if err == nil {
					state, dirty = candidate, pending
					publish(append(out, events...))
				}
				j.reply <- result{value, err}
			}
		}
	}()
	return s
}

// Do runs op and keeps any change in memory until the next checkpoint.
func (s *Session) Do(ctx context.Context, op Operation) (any, error) {
	return s.run(ctx, op, saveLater)
}

// DoAndSave runs op and saves the game, with any earlier unsaved changes, before replying.
// Use it for admission, departures, and shutdown, where losing the change matters.
func (s *Session) DoAndSave(ctx context.Context, op Operation) (any, error) {
	return s.run(ctx, op, saveNow)
}

// DoAndCheckpoint runs op and saves the game if it changed and SaveMS has passed since
// the last save. The server's periodic tick uses it.
func (s *Session) DoAndCheckpoint(ctx context.Context, op Operation) (any, error) {
	return s.run(ctx, op, saveIfDue)
}
func (s *Session) run(ctx context.Context, op Operation, save saveMode) (any, error) {
	j := job{ctx, op, save, make(chan result, 1)}
	select {
	case <-s.done:
		return nil, protocol.Fail("GAME_CLOSED", "This game is closed.")
	default:
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.done:
		return nil, protocol.Fail("GAME_CLOSED", "This game is closed.")
	case s.queue <- j:
	default:
		return nil, protocol.Fail("BUSY", "This game's command queue is full. Try again shortly.")
	}
	select {
	case r := <-j.reply:
		return r.value, r.err
	case <-s.stopped:
		// An operation already in progress can finish committing during shutdown.
		select {
		case r := <-j.reply:
			return r.value, r.err
		default:
		}
		return nil, protocol.Fail("GAME_CLOSED", "This game is closed.")
	}
}

// World is the content this game runs on, which can be older than the server's current world.
func (s *Session) World() *world.World { return s.world }
func (s *Session) Stop()               { s.once.Do(func() { close(s.done) }); <-s.stopped }
