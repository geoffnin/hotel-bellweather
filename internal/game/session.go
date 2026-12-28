package game

import (
	"context"
	"hotel-bellweather/internal/protocol"
	"sync"
	"time"
)

type Clock interface{ Now() time.Time }
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now() }

// Operation runs inside a game's goroutine on a candidate copy of its state. The copy
// replaces the game's state, and its deliveries are published, only if it returns no error.
type Operation func(*State, int64) (any, []Delivery, error)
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
	queue   chan job
	done    chan struct{}
	stopped chan struct{}
	once    sync.Once
}

// NewSession starts a game. Its state lives only in memory: a server restart ends it.
func NewSession(initial *State, clock Clock, publish func([]Delivery)) *Session {
	s := &Session{queue: make(chan job, 128), done: make(chan struct{}), stopped: make(chan struct{})}
	go func() {
		defer close(s.stopped)
		state := initial.Clone()
		for {
			select {
			case <-s.done:
				state.closeLog()
				return
			case j := <-s.queue:
				if err := j.ctx.Err(); err != nil {
					j.reply <- result{err: err}
					continue
				}
				candidate := state.Clone()
				now := clock.Now().UnixMilli()
				out, _ := candidate.Advance(now)
				candidate.begin()
				value, events, err := j.op(candidate, now)
				candidate.settle(err == nil)
				if err == nil {
					state = candidate
					publish(append(append(out, events...), state.Refresh()...))
				}
				state.writeLog(err)
				j.reply <- result{value, err}
			}
		}
	}()
	return s
}

// Do runs op in the game's goroutine and returns its value.
func (s *Session) Do(ctx context.Context, op Operation) (any, error) {
	return s.run(ctx, op)
}
func (s *Session) run(ctx context.Context, op Operation) (any, error) {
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
		// An operation already in progress can finish during shutdown.
		select {
		case r := <-j.reply:
			return r.value, r.err
		default:
		}
		return nil, protocol.Fail("GAME_CLOSED", "This game is closed.")
	}
}

func (s *Session) Stop() { s.once.Do(func() { close(s.done) }); <-s.stopped }
