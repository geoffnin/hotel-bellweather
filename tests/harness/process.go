// Package harness starts a real server process and controls time through a private pipe.
package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"hotel-bellweather/internal/app"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/tests/client"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type ManualClock struct{ milliseconds atomic.Int64 }

func (c *ManualClock) Now() time.Time   { return time.UnixMilli(c.milliseconds.Load()) }
func (c *ManualClock) Advance(ms int64) { c.milliseconds.Add(ms) }

type control struct {
	Op string `json:"op"`
	MS int64  `json:"ms,omitempty"`
}
type status struct {
	Type  string `json:"type"`
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"`
}

// Serve is called only by the E2E test binary's subprocess entry point.
// Normal cmd/server does not contain this pipe protocol or a clock-control endpoint.
func Serve() {
	clock := &ManualClock{}
	clock.milliseconds.Store(time.Now().UnixMilli())
	s, err := app.Start(app.Config{WorldDirectory: os.Getenv("HOTEL_TEST_WORLD"), Address: "127.0.0.1:0", Clock: clock, DisableTicker: true})
	encoder := json.NewEncoder(os.Stdout)
	if err != nil {
		_ = encoder.Encode(status{Type: "failed", Error: err.Error()})
		os.Exit(1)
	}
	_ = encoder.Encode(status{Type: "ready", URL: s.URL})
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var message control
		if err := json.Unmarshal(scanner.Bytes(), &message); err != nil {
			_ = encoder.Encode(status{Type: "failed", Error: err.Error()})
			continue
		}
		if message.Op == "stop" {
			break
		}
		if message.Op == "drain" && message.MS >= 0 {
			// Like cmd/server: refuse new players, wait for the connected ones or the
			// timeout, then close and exit.
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(message.MS)*time.Millisecond)
			deadline, _ := ctx.Deadline()
			s.BeginDrain(deadline)
			go func() {
				defer cancel()
				_ = s.Drain(ctx)
				s.Close()
				os.Exit(0)
			}()
			_ = encoder.Encode(status{Type: "done"})
			continue
		}
		if message.Op != "advance" || message.MS < 0 {
			_ = encoder.Encode(status{Type: "failed", Error: "invalid control message"})
			continue
		}
		clock.Advance(message.MS)
		if err := s.Tick(context.Background()); err != nil {
			_ = encoder.Encode(status{Type: "failed", Error: err.Error()})
		} else {
			_ = encoder.Encode(status{Type: "done"})
		}
	}
	s.Close()
	os.Exit(0)
}

type Process struct {
	URL      string
	cmd      *exec.Cmd
	input    io.WriteCloser
	messages chan status
	exited   chan struct{}
	err      error
	stderr   bytes.Buffer
	mu       sync.Mutex
}

func Start(t *testing.T, world string) *Process {
	t.Helper()
	p := &Process{messages: make(chan status, 16), exited: make(chan struct{})}
	p.cmd = exec.Command(os.Args[0], "-test.run=^TestServerProcess$", "-test.timeout=60s")
	p.cmd.Env = append(os.Environ(), "HOTEL_TEST_CHILD=1", "HOTEL_TEST_WORLD="+world)
	var err error
	p.input, err = p.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := p.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	p.cmd.Stderr = &p.stderr
	if err = p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		scanner := bufio.NewScanner(output)
		for scanner.Scan() {
			var message status
			if json.Unmarshal(scanner.Bytes(), &message) == nil {
				p.messages <- message
			}
		}
		p.err = p.cmd.Wait()
		close(p.exited)
	}()
	select {
	case ready := <-p.messages:
		if ready.Type != "ready" {
			p.Stop(true)
			t.Fatalf("server startup: %+v", ready)
		}
		p.URL = ready.URL
	case <-p.exited:
		t.Fatalf("server exited: %v\n%s", p.err, p.stderr.String())
	case <-time.After(10 * time.Second):
		p.Stop(true)
		t.Fatalf("server startup timeout\n%s", p.stderr.String())
	}
	return p
}
func (p *Process) Advance(t *testing.T, ms int64) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := json.NewEncoder(p.input).Encode(control{Op: "advance", MS: ms}); err != nil {
		t.Fatal(err)
	}
	select {
	case reply := <-p.messages:
		if reply.Type != "done" {
			t.Fatalf("clock: %+v", reply)
		}
	case <-p.exited:
		t.Fatalf("server exited: %v\n%s", p.err, p.stderr.String())
	case <-time.After(5 * time.Second):
		t.Fatal("clock timeout")
	}
}

// Drain starts a graceful shutdown that waits up to ms for connected players to leave.
func (p *Process) Drain(t *testing.T, ms int64) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := json.NewEncoder(p.input).Encode(control{Op: "drain", MS: ms}); err != nil {
		t.Fatal(err)
	}
	select {
	case reply := <-p.messages:
		if reply.Type != "done" {
			t.Fatalf("drain: %+v", reply)
		}
	case <-p.exited:
		t.Fatalf("server exited: %v\n%s", p.err, p.stderr.String())
	case <-time.After(5 * time.Second):
		t.Fatal("drain timeout")
	}
}

// Exited is closed when the server process ends.
func (p *Process) Exited() <-chan struct{} { return p.exited }

func (p *Process) Stop(crash bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.exited:
		return
	default:
	}
	if crash {
		_ = p.cmd.Process.Kill()
	} else {
		_ = json.NewEncoder(p.input).Encode(control{Op: "stop"})
	}
	select {
	case <-p.exited:
	case <-time.After(5 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.exited
	}
	_ = p.input.Close()
}
func (p *Process) Check(t *testing.T) {
	t.Helper()
	select {
	case <-p.exited:
		if p.err != nil {
			t.Errorf("server exited: %v\n%s", p.err, p.stderr.String())
		}
	default:
	}
}

type Suite struct {
	Process *Process
	World   string
	Clients []*client.Client
	Context context.Context
}

func WorldDirectory() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "../worlds/observatory")
}
func New(t *testing.T, world string) *Suite {
	t.Helper()
	if world == "" {
		world = WorldDirectory()
	}
	absolute, err := filepath.Abs(world)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	s := &Suite{World: absolute, Context: ctx}
	s.Process = Start(t, s.World)
	t.Cleanup(func() {
		for _, c := range s.Clients {
			_ = c.Close()
		}
		s.Process.Stop(false)
		s.Process.Check(t)
		cancel()
	})
	return s
}
func (s *Suite) Client(t *testing.T, name string) (*client.Client, protocol.SessionView) {
	t.Helper()
	c, err := client.Dial(s.Context, s.Process.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.Clients = append(s.Clients, c)
	if name == "" {
		return c, protocol.SessionView{}
	}
	v, err := c.Login(s.Context, name)
	if err != nil {
		t.Fatal(err)
	}
	return c, v
}
func (s *Suite) Restart(t *testing.T, crash bool) {
	t.Helper()
	old := s.Process
	old.Stop(crash)
	// Cleanup checks only the replacement, so check the old child here. A kill replaces the
	// race detector's exit status, so look for its report on stderr as well.
	if bytes.Contains(old.stderr.Bytes(), []byte("WARNING: DATA RACE")) {
		t.Errorf("server reported a data race before restart:\n%s", old.stderr.String())
	}
	if !crash {
		old.Check(t)
	}
	s.Process = Start(t, s.World)
}
