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
	reply chan result
}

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
				if err == nil && (changed || mutated) {
					err = save(candidate)
				}
				if err == nil {
					state = candidate
					publish(append(out, events...))
				}
				j.reply <- result{value, err}
			}
		}
	}()
	return s
}
func (s *Session) Do(ctx context.Context, op Operation) (any, error) {
	j := job{ctx, op, make(chan result, 1)}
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
