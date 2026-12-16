// Package client is the test-owned headless client. It knows only the public wire contract.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"hotel-bellweather/internal/protocol"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type response struct {
	message protocol.Message
	err     error
}
type Entry struct {
	Kind string
	Text string
}
type Client struct {
	conn                 *websocket.Conn
	writeMu              sync.Mutex
	mu                   sync.Mutex
	pending              map[string]chan response
	events               []protocol.Message
	commandLog, worldLog []Entry
	done                 chan struct{}
	closeOnce            sync.Once
	counter              atomic.Uint64
}

func Dial(ctx context.Context, url string) (*Client, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second, Proxy: http.ProxyFromEnvironment}
	conn, res, err := dialer.DialContext(ctx, url, nil)
	if res != nil && res.Body != nil {
		_ = res.Body.Close()
	}
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, pending: map[string]chan response{}, done: make(chan struct{})}
	conn.SetReadLimit(1 << 20)
	go c.read()
	return c, nil
}
func (c *Client) read() {
	defer c.Close()
	for {
		var message protocol.Message
		if err := c.conn.ReadJSON(&message); err != nil {
			return
		}
		c.mu.Lock()
		if message.Type == "event" {
			c.events = append(c.events, message)
			if len(c.events) > 10000 {
				c.events = c.events[1:]
			}
			entry := Entry{message.Kind, message.Text}
			if message.Stream == "world" {
				c.worldLog = append(c.worldLog, entry)
				if len(c.worldLog) > 10000 {
					c.worldLog = c.worldLog[1:]
				}
			} else {
				c.commandLog = append(c.commandLog, entry)
				if len(c.commandLog) > 10000 {
					c.commandLog = c.commandLog[1:]
				}
			}
		} else if pending := c.pending[message.ID]; pending != nil {
			delete(c.pending, message.ID)
			pending <- response{message: message}
		}
		c.mu.Unlock()
	}
}
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.conn.Close()
		c.mu.Lock()
		defer c.mu.Unlock()
		for id, ch := range c.pending {
			ch <- response{err: fmt.Errorf("connection closed")}
			delete(c.pending, id)
		}
	})
	return nil
}
func (c *Client) Request(ctx context.Context, r protocol.Request) (protocol.SessionView, error) {
	if r.ID == "" {
		r.ID = fmt.Sprintf("request-%d", c.counter.Add(1))
	}
	pending := make(chan response, 1)
	c.mu.Lock()
	select {
	case <-c.done:
		c.mu.Unlock()
		return protocol.SessionView{}, fmt.Errorf("connection closed")
	default:
	}
	if _, ok := c.pending[r.ID]; ok {
		c.mu.Unlock()
		return protocol.SessionView{}, fmt.Errorf("duplicate pending request ID")
	}
	c.pending[r.ID] = pending
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, r.ID); c.mu.Unlock() }()
	c.writeMu.Lock()
	_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	err := c.conn.WriteJSON(r)
	c.writeMu.Unlock()
	if err != nil {
		return protocol.SessionView{}, err
	}
	select {
	case <-ctx.Done():
		return protocol.SessionView{}, ctx.Err()
	case reply := <-pending:
		if reply.err != nil {
			return protocol.SessionView{}, reply.err
		}
		if !reply.message.OK {
			c.mu.Lock()
			c.commandLog = append(c.commandLog, Entry{"error", reply.message.Error.Message})
			c.mu.Unlock()
			return protocol.SessionView{}, reply.message.Error
		}
		data, err := json.Marshal(reply.message.Data)
		if err != nil {
			return protocol.SessionView{}, err
		}
		var state protocol.SessionView
		err = json.Unmarshal(data, &state)
		return state, err
	}
}
func (c *Client) Login(ctx context.Context, name string) (protocol.SessionView, error) {
	return c.Request(ctx, protocol.Request{Op: "login", Name: name, Version: protocol.Version})
}
func (c *Client) Resume(ctx context.Context, token string) (protocol.SessionView, error) {
	return c.Request(ctx, protocol.Request{Op: "resume", Token: token, Version: protocol.Version})
}
func (c *Client) Create(ctx context.Context) (protocol.SessionView, error) {
	return c.Request(ctx, protocol.Request{Op: "create"})
}

// CreateIn starts a game in the named world.
func (c *Client) CreateIn(ctx context.Context, world string) (protocol.SessionView, error) {
	return c.Request(ctx, protocol.Request{Op: "create", World: world})
}
func (c *Client) Join(ctx context.Context, code string) (protocol.SessionView, error) {
	return c.Request(ctx, protocol.Request{Op: "join", Code: code})
}
func (c *Client) Sync(ctx context.Context) (protocol.SessionView, error) {
	return c.Request(ctx, protocol.Request{Op: "sync"})
}
func (c *Client) Command(ctx context.Context, text string) (protocol.SessionView, error) {
	c.mu.Lock()
	c.commandLog = append(c.commandLog, Entry{"input", text})
	if len(c.commandLog) > 10000 {
		c.commandLog = c.commandLog[1:]
	}
	c.mu.Unlock()
	return c.Request(ctx, protocol.Request{Op: "command", Text: text})
}
func (c *Client) Events() []protocol.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]protocol.Message(nil), c.events...)
}

// DrainEvents is useful for the terminal runner; E2E assertions retain Events instead.
func (c *Client) DrainEvents() []protocol.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	events := c.events
	c.events = nil
	return events
}
func (c *Client) Logs() (command, world []Entry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Entry(nil), c.commandLog...), append([]Entry(nil), c.worldLog...)
}

// Done is closed once the connection has closed.
func (c *Client) Done() <-chan struct{} { return c.done }
