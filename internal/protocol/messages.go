// Package protocol defines the versioned JSON wire contract shared with clients.
package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const Version = 1

type Request struct {
	ID      string `json:"id"`
	Op      string `json:"op"`
	Version int    `json:"version,omitempty"`
	Name    string `json:"name,omitempty"`
	Token   string `json:"token,omitempty"`
	Code    string `json:"code,omitempty"`
	Text    string `json:"text,omitempty"`
}
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string        { return e.Code + ": " + e.Message }
func Fail(code, message string) error { return &Error{code, message} }

type Message struct {
	Type   string `json:"type"`
	ID     string `json:"id,omitempty"`
	OK     bool   `json:"ok,omitempty"`
	Error  *Error `json:"error,omitempty"`
	Data   any    `json:"data,omitempty"`
	Stream string `json:"stream,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Text   string `json:"text,omitempty"`
	Game   string `json:"game,omitempty"`
	// Deadline is when a draining server stops, in Unix milliseconds (draining events only).
	Deadline int64 `json:"deadline,omitempty"`
	// Reconnect is the path on the same host to use for a new connection after a drop
	// while draining (draining events only; absent means the usual /ws).
	Reconnect string `json:"reconnect,omitempty"`
}
type PlayerView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Seat      string `json:"seat"`
	Connected bool   `json:"connected"`
	Room      string `json:"room,omitempty"`
}
type ItemView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type RoomView struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}
type GameView struct {
	AcceptingPlayers bool         `json:"acceptingPlayers"`
	Code             string       `json:"code"`
	Phase            string       `json:"phase"`
	Host             string       `json:"host"`
	ElapsedMS        int64        `json:"elapsedMs"`
	Paused           bool         `json:"paused"`
	Self             PlayerView   `json:"self"`
	Players          []PlayerView `json:"players"`
	Room             RoomView     `json:"room"`
	Items            []ItemView   `json:"items"`
	Inventory        []ItemView   `json:"inventory"`
}
type SessionView struct {
	Version  int       `json:"version"`
	PlayerID string    `json:"playerId"`
	Name     string    `json:"name"`
	Token    string    `json:"token,omitempty"`
	Game     *GameView `json:"game"`
}

func Decode(data []byte) (Request, error) {
	var r Request
	if !utf8.Valid(data) || json.Unmarshal(data, &r) != nil {
		return r, Fail("BAD_REQUEST", "Expected a JSON request object.")
	}
	if !validText(r.ID, 80) {
		// Keep a supplied ID so the client can still match this rejection to its request.
		return r, Fail("BAD_REQUEST", "Request id must contain 1–80 printable characters.")
	}
	r.Name = strings.TrimSpace(r.Name)
	r.Text = strings.TrimSpace(r.Text)
	r.Code = strings.ToUpper(strings.TrimSpace(r.Code))
	switch r.Op {
	case "login", "resume":
		if r.Version != Version {
			return r, Fail("VERSION", fmt.Sprintf("Use protocol version %d.", Version))
		}
		if r.Op == "login" && !validText(r.Name, 32) {
			return r, Fail("BAD_REQUEST", "Display name must contain 1–32 printable characters.")
		}
		if r.Op == "resume" && !hexString(r.Token, 64) {
			return r, Fail("BAD_REQUEST", "Invalid reconnect token format.")
		}
	case "create", "sync":
	case "join":
		if !hexString(r.Code, 8) {
			return r, Fail("BAD_REQUEST", "Expected an eight-character invite code.")
		}
	case "command":
		if !validText(r.Text, 1000) {
			return r, Fail("BAD_REQUEST", "Command must contain 1–1000 printable characters.")
		}
	default:
		return r, Fail("UNKNOWN_OPERATION", "Unsupported operation.")
	}
	return r, nil
}
func validText(s string, limit int) bool {
	if strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > limit {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func hexString(s string, length int) bool {
	if len(s) != length {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}
