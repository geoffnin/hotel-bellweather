// Package relay puts a game hosted on this computer online through the
// relay Worker (relay/ in this repository). Everything dials out, so no port
// is opened here: the server registers a game, keeps a control WebSocket
// open, and dials one pipe WebSocket back for each guest the relay announces.
package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	ws "github.com/gorilla/websocket"
)

// Timing for the control socket; tests shorten them.
var (
	// Ping is how often the control socket says "ping". The relay answers
	// "pong" without waking, and a quiet socket would be closed.
	Ping = 30 * time.Second
	// Retry is the first wait before redialing a dropped control socket; it
	// doubles up to MaxRetry.
	Retry    = time.Second
	MaxRetry = 30 * time.Second
)

// Client talks to one relay.
type Client struct {
	// URL is the relay's base address, such as https://relay.example.com.
	URL string
	// Serve takes over each guest's pipe until it closes (the transport's
	// ServeConn, marking it remote). It runs in its own goroutine.
	Serve func(ctx context.Context, conn *ws.Conn)
	// Gone, if set, is told when the relay has forgotten a hosted game (its
	// host was away too long), so its code no longer works.
	Gone func(h *Hosted)
	HTTP *http.Client
}

// Hosted is a game registered with the relay.
type Hosted struct {
	// Code is the online code guests join with.
	Code   string
	token  string
	client *Client
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Host registers a game and keeps it reachable until Close or ctx ends.
func (c *Client) Host(ctx context.Context) (*Hosted, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("http", "/v1/games"), nil)
	if err != nil {
		return nil, err
	}
	res, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return nil, fmt.Errorf("relay answered %s: %s", res.Status, strings.TrimSpace(string(body)))
	}
	var got struct{ Code, Token string }
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil || got.Code == "" || got.Token == "" {
		return nil, fmt.Errorf("relay sent an unexpected reply")
	}
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	h := &Hosted{Code: got.Code, token: got.Token, client: c, cancel: cancel}
	// Connect once before returning, so a relay that refuses the host fails
	// the share instead of failing quietly later. This dial still belongs to
	// the caller (its deadline or a shutdown stops it); only the running game
	// lives on its own.
	conn, err := h.dial(ctx, "/v1/host/"+h.Code)
	if err != nil {
		cancel()
		h.forget()
		return nil, err
	}
	h.wg.Add(1)
	go h.run(life, conn)
	return h, nil
}

// Close takes the game offline: guests are disconnected and the code stops working.
func (h *Hosted) Close() {
	h.cancel()
	h.wg.Wait()
	h.forget()
}

func (h *Hosted) forget() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, h.client.endpoint("http", "/v1/games/"+h.Code), nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+h.token)
	if res, err := h.client.http().Do(req); err == nil {
		_ = res.Body.Close()
	}
}

// run keeps the control socket open, redialing after drops, and dials a
// pipe for each guest the relay announces.
func (h *Hosted) run(ctx context.Context, conn *ws.Conn) {
	defer h.wg.Done()
	wait := Retry
	for {
		if conn != nil {
			// Back to a quick redial only after a session that lasted: a
			// relay that accepts and drops at once still gets backoff.
			began := time.Now()
			h.control(ctx, conn)
			if time.Since(began) > MaxRetry {
				wait = Retry
			}
		}
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, MaxRetry)
		var err error
		if conn, err = h.dial(ctx, "/v1/host/"+h.Code); err != nil {
			if errors.Is(err, errGone) {
				log.Printf("relay: game %s is gone; it is offline now", h.Code)
				if h.client.Gone != nil {
					go h.client.Gone(h)
				}
				return
			}
			log.Printf("relay: reconnecting game %s: %v", h.Code, err)
			conn = nil
		}
	}
}

// control serves one control connection until it drops or ctx ends.
func (h *Hosted) control(ctx context.Context, conn *ws.Conn) {
	done := make(chan struct{})
	defer close(done)
	go func() {
		ping := time.NewTicker(Ping)
		defer ping.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				_ = conn.WriteControl(ws.CloseMessage, ws.FormatCloseMessage(ws.CloseNormalClosure, "host closing"), time.Now().Add(time.Second))
				_ = conn.Close()
				return
			case <-ping.C:
				_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if conn.WriteMessage(ws.TextMessage, []byte("ping")) != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	defer conn.Close()
	for {
		_ = conn.SetReadDeadline(time.Now().Add(3 * Ping))
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if bytes.Equal(data, []byte("pong")) {
			continue
		}
		var m struct{ Type, ID string }
		if json.Unmarshal(data, &m) != nil || m.Type != "open" || m.ID == "" {
			continue
		}
		h.wg.Add(1)
		go func() {
			defer h.wg.Done()
			pipe, err := h.dial(ctx, "/v1/host/"+h.Code+"/pipe/"+url.PathEscape(m.ID))
			if err != nil {
				log.Printf("relay: guest %s: %v", m.ID, err)
				return
			}
			// Close the pipe when ctx ends, and in any case once Serve is done:
			// Serve can see ctx end and return before the AfterFunc runs, and
			// stop would then cancel it and leave the guest connected.
			stop := context.AfterFunc(ctx, func() { _ = pipe.Close() })
			defer func() {
				stop()
				_ = pipe.Close()
			}()
			h.client.Serve(ctx, pipe)
		}()
	}
}

// defaultHTTP bounds each relay call, so a relay that never answers can't
// hold up a share or a shutdown.
var defaultHTTP = &http.Client{Timeout: 15 * time.Second}

var errGone = errors.New("the relay no longer knows this game")

func (h *Hosted) dial(ctx context.Context, path string) (*ws.Conn, error) {
	header := http.Header{"Authorization": {"Bearer " + h.token}}
	dialer := ws.Dialer{HandshakeTimeout: 10 * time.Second, Proxy: http.ProxyFromEnvironment}
	// The dialer stops a handshake only at a deadline, not when ctx is
	// cancelled, so close the socket ourselves if ctx ends mid-handshake.
	var stop func() bool
	dialer.NetDialContext = func(dctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(dctx, network, addr)
		if err == nil {
			stop = context.AfterFunc(ctx, func() { _ = c.Close() })
		}
		return c, err
	}
	conn, res, err := dialer.DialContext(ctx, h.client.endpoint("ws", path), header)
	if stop != nil && !stop() && err == nil {
		// ctx ended just as the handshake finished: the socket is closed.
		err = ctx.Err()
		conn = nil
	}
	if res != nil && res.Body != nil {
		_ = res.Body.Close()
	}
	if err != nil && res != nil && res.StatusCode == http.StatusNotFound {
		return nil, errGone
	}
	return conn, err
}

// endpoint turns the relay's base URL into an http(s) or ws(s) URL for path.
func (c *Client) endpoint(scheme, path string) string {
	base := strings.TrimRight(c.URL, "/")
	// TLS unless plain http:// or ws:// is asked for, as the client treats
	// a bare host.
	secure := !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "ws://")
	if i := strings.Index(base, "://"); i >= 0 {
		base = base[i+3:]
	}
	if secure {
		scheme += "s"
	}
	return scheme + "://" + base + path
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return defaultHTTP
}
