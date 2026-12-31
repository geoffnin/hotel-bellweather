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
	// World picks the world a new game plays (create only); empty means
	// the server's first.
	World string `json:"world,omitempty"`
	// Log asks for the new game to write a log of everything that happens
	// in it (create only). It fails with NO_LOGS unless the server keeps
	// game logs (its -log-dir).
	Log bool `json:"log,omitempty"`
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
	// Style names the client style rule an event is drawn in, when it is
	// not the rule for its kind.
	Style string `json:"style,omitempty"`
	// Runs is the text split into styled pieces, when parts of it differ
	// (a room's name, help headings). The runs' text joins to Text.
	Runs []Run `json:"runs,omitempty"`
	// Deadline is when a draining server stops, in Unix milliseconds (draining events only).
	Deadline int64 `json:"deadline,omitempty"`
	// Pane, when set, is the whole message instead of the fields above: a
	// MapPane or RoomPane, which carry their own type.
	Pane any `json:"-"`
}

// MarshalJSON writes a pane as itself, and any other message field by field.
func (m Message) MarshalJSON() ([]byte, error) {
	if m.Pane != nil {
		return json.Marshal(m.Pane)
	}
	type fields Message
	return json.Marshal(fields(m))
}

// Run is a piece of an event's text with its own style rule.
type Run struct {
	Text  string `json:"text"`
	Style string `json:"style,omitempty"`
}

// SoundCue is a {"type":"sound"} message: a sound for the client to
// play, by its name in the client's own library, or to stop.
type SoundCue struct {
	Type  string `json:"type"`
	Sound string `json:"sound"`
	// VolumeDB is the loudness against the recording, in decibels.
	VolumeDB float64 `json:"volume_db,omitempty"`
	// Loop plays it over and over until a cue with Stop names it.
	Loop bool `json:"loop,omitempty"`
	Stop bool `json:"stop,omitempty"`
}

// VocabPane is a {"type":"vocab"} message: the words a player can use now,
// each with the style rule the client highlights it in. Verbs are command
// words; targets are names in reach (exits, things, people); speech lists
// the verbs whose following words are the player's own.
type VocabPane struct {
	Type    string            `json:"type"`
	Verbs   map[string]string `json:"verbs"`
	Targets map[string]string `json:"targets"`
	// Names maps each target word to the name of the thing it names, so a
	// list can show one thing once.
	Names map[string]string `json:"names"`
	// Acts maps each verb to the target words it can name now: "go" to
	// the exits, "say" to the people who answer. A verb with none is
	// left out.
	Acts   map[string][]string `json:"acts"`
	Speech []string            `json:"speech"`
}

// MapPane is a {"type":"map"} message: what one player knows of the map
// they are on. Rooms they have been in are "visited"; rooms one visible exit
// away from those are "remembered" and nameless. Hidden exits and the rooms
// only they lead to are never sent.
type MapPane struct {
	Type  string             `json:"type"`
	Map   string             `json:"map"`
	Floor string             `json:"floor"`
	Here  string             `json:"here"`
	Zone  *MapZone           `json:"zone,omitempty"`
	Nodes map[string]MapNode `json:"nodes"`
	// Edges are [a, b] or [a, b, kind]: "fade" leads to a remembered room,
	// "named" joins rooms that aren't side by side on the map.
	Edges [][]string `json:"edges"`
	// Glyphs is set when the world draws its map from a glyph library:
	// each node's Glyphs say what to draw in its cell, in place of the
	// doorways, stairs, fill and icons the client works out itself.
	Glyphs bool `json:"glyphs,omitempty"`
}
type MapZone struct {
	ID     string     `json:"id"`
	Name   string     `json:"name"`
	Floors []MapFloor `json:"floors,omitempty"`
}

// MapFloor is one floor of a zone; State is "here", "visited" or "known".
type MapFloor struct {
	ID   string `json:"id"`
	Map  string `json:"map"`
	Name string `json:"name"`
	// Label is the short label for the floor list, such as "G".
	Label string `json:"label"`
	State string `json:"state"`
}
type MapNode struct {
	At        [2]int    `json:"at"`
	State     string    `json:"state"`
	Name      string    `json:"name,omitempty"`
	Fill      string    `json:"fill,omitempty"`
	Icon      []string  `json:"icon,omitempty"`
	IconColor string    `json:"icon_color,omitempty"`
	Links     []MapLink `json:"links,omitempty"`
	// Glyphs is the stack drawn in the room's cell, bottom first, when
	// the pane says it is drawn from glyphs.
	Glyphs []MapGlyph `json:"glyphs,omitempty"`
}

// MapGlyph is one glyph in a cell: Shape is what the client draws ("box",
// "doorway", "locked", "fill", "icon", "stairs_up", "stairs_down" or
// "mark"), Side is "n", "e", "s" or "w" for doorways and stairs, Symbol is
// an icon's picture and Color its colour. Glyph is the entity in the
// world's glyph library (none for the plain box of a room with no look
// that passes), Owner the entity whose look chose it.
type MapGlyph struct {
	Glyph  string `json:"glyph,omitempty"`
	Owner  string `json:"owner"`
	Shape  string `json:"shape"`
	Side   string `json:"side,omitempty"`
	Symbol string `json:"symbol,omitempty"`
	Color  string `json:"color,omitempty"`
	// Anchor is the point of the cell an icon or mark is drawn on ("c",
	// "n", "ne", "e", "se", "s", "sw", "w" or "nw"), and Offset moves it
	// from there in hundredths of a cell, x right and y down.
	Anchor string  `json:"anchor,omitempty"`
	Offset *[2]int `json:"offset,omitempty"`
}

// MapLink is a way off the map from its room: Kind is "up", "down" or
// "named". Side ("n", "e", "s" or "w") is where it leaves the room, for a
// compass exit; Seen is whether the player has been where it leads.
type MapLink struct {
	Kind   string `json:"kind"`
	Side   string `json:"side,omitempty"`
	Seen   bool   `json:"seen,omitempty"`
	Locked bool   `json:"locked,omitempty"`
}

// ReportPane is a {"type":"report"} message: the final report a player
// reads once the game is over. A {"type":"report"} message without a title
// closes it.
type ReportPane struct {
	Type    string   `json:"type"`
	World   string   `json:"world"`
	Title   string   `json:"title"`
	Won     bool     `json:"won"`
	Summary string   `json:"summary"`
	Stats   []string `json:"stats"`
}

// RoomPane is a {"type":"room"} message: the room a player is in.
type RoomPane struct {
	Type   string      `json:"type"`
	Name   string      `json:"name"`
	Exits  []RoomExit  `json:"exits"`
	People []RoomThing `json:"people"`
	Things []RoomThing `json:"things"`
	Party  []RoomMate  `json:"party"`
}

// RoomExit is a visible exit; To names its room once the player has been there.
type RoomExit struct {
	Dir string `json:"dir"`
	To  string `json:"to,omitempty"`
}
type RoomThing struct {
	Name   string `json:"name"`
	Usable bool   `json:"usable,omitempty"`
}
type RoomMate struct {
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Self   bool   `json:"self,omitempty"`
	Where  string `json:"where,omitempty"`
}
type PlayerView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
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

// WorldInfo names a world the server offers.
type WorldInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type GameView struct {
	World            WorldInfo `json:"world"`
	AcceptingPlayers bool      `json:"acceptingPlayers"`
	Code             string    `json:"code"`
	// Online is the code friends use to join over the internet, once the
	// game is shared (see the share operation).
	Online    string       `json:"online,omitempty"`
	Phase     string       `json:"phase"`
	Host      string       `json:"host"`
	ElapsedMS int64        `json:"elapsedMs"`
	Paused    bool         `json:"paused"`
	Self      PlayerView   `json:"self"`
	Players   []PlayerView `json:"players"`
	Room      RoomView     `json:"room"`
	Items     []ItemView   `json:"items"`
	Inventory []ItemView   `json:"inventory"`
}
type SessionView struct {
	Version  int       `json:"version"`
	PlayerID string    `json:"playerId"`
	Name     string    `json:"name"`
	Token    string    `json:"token,omitempty"`
	Game     *GameView `json:"game"`
	// Worlds are the worlds a new game can play, in the server's order.
	Worlds []WorldInfo `json:"worlds"`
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
	case "create":
		if r.World != "" && !validText(r.World, 64) {
			return r, Fail("BAD_REQUEST", "World must be a world id.")
		}
	case "sync", "leave", "share":
	case "join":
		// A game's own code is hex; its online code (see GameView.Online)
		// uses the relay's letters and digits.
		if !inviteCode(r.Code) {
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
func inviteCode(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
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
