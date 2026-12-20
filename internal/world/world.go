// Package world loads immutable authored content from a directory, never executable code.
package world

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hotel-bellweather/internal/dialogue"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// The types below are the engine's view of a world: one map per component,
// by entity id. Load builds them from the entity table in the typed
// textproto files described by proto/bellweather/world/v2/world.proto (see
// entities.go).
type Exit struct {
	ID          string
	Conditions  []Condition
	BeforeStart bool
	TraverseIf  []Condition
	// Blocked is shown when TraverseIf keeps the exit locked.
	Blocked  string
	To       string
	Sound    bool
	Requires string
}
type Addition struct {
	Conditions []Condition
	When       string
	Text       string
}

// Detail is something in a room's description that players can look at.
type Detail struct {
	Names []string
	Text  string
}
type Room struct {
	ForgetOnExit bool
	// Zone is the id of the zone entity the room belongs to.
	Zone string
	// Floor is the id of the floor entity the room is on, or empty in a
	// zone without floors.
	Floor string
	Exits map[string]Exit
	// Dock is the dock a moving room starts in. A room that docks has no
	// exits of its own: its ways out come from the dock it is in.
	Dock string
}

// Dock is a slot on a map that a moving room attaches to.
type Dock struct {
	Zone, Floor string
	// Exits are the ways back along the exits that lead to the dock: the
	// docked room's ways out.
	Exits map[string]Exit
	// Arrival and Departure are told to the rooms beside the dock.
	Arrival, Departure string
}

// Plot is a room's cell on its map and what is drawn in it.
type Plot struct {
	X, Y      int
	Icons     []string
	IconColor string
	Fill      string
}

// Floor is one map inside a zone.
type Floor struct {
	Zone  string
	Name  string
	Label string
	Order int
}
type Effect struct {
	Room string
	Text string
}

// Later is part of an action that happens after AfterMS.
type Later struct {
	AfterMS int64
	Changes []Change
	Effect  *Effect
}
type Condition struct {
	Entity, State, In string
	// Running, instead of Entity, holds while that entity's workflow has a
	// run under way.
	Running string
	// Value and Equals, only in a workflow, compare two values once `$name`
	// arguments are filled in.
	Value, Equals string
	// Is, with Entity, holds while that entity's state machine is in it.
	Is    string
	Unset bool
}
type Change struct {
	Entity, Set, Clear, MoveTo string
	Remove, GiveToActor        bool
}
type Action struct {
	State, RequiresItem, Blocked string
	Conditions                   []Condition
	Changes, UndoChanges         []Change
	Result                       string
	Observation                  string
	Flag                         string
	Repeat                       string
	Effect                       *Effect
	// Later happens after delays, in order.
	Later []Later
	// Send raises an event at workflows after the action's result.
	Send *Step
	// Undo makes the action a switch: while the flag or local state is set, a use clears it
	// and shows Undo (and UndoObservation to others) instead of Repeat.
	Undo, UndoObservation string
}

// Introduction is the name a thing goes by once a flag is set.
type Introduction struct {
	Name string
	When string
}

// Naming is how players refer to a thing or character besides its id.
type Naming struct {
	// Aliases are more words for it, lowercase.
	Aliases []string
	// Introduction, when set, renames it once its flag is set.
	Introduction *Introduction
}

// Description is what players see when they look at an entity.
type Description struct {
	Text string
	// Summary stands in for the text on a return visit to a room.
	Summary string
	// Details are things in a room's text that players can look at.
	Details []Detail
	// Additions follow the text while their conditions hold.
	Additions []Addition
}

// Speech is an entity players can talk to.
type Speech struct {
	PublicReplies bool
	Clarification string
	Dialogue      string
	dialogue      *npcDialogue
	// Sets are the other dialogues the NPC can switch to, by name.
	Sets map[string]*Speech
}

type Area struct {
	// Names are every named entity's names.
	Names map[string]string
	// Zones are the zone entities.
	Zones  map[string]bool
	Floors map[string]Floor
	Rooms  map[string]Room
	Docks  map[string]Dock
	// Things are the entities in the world rather than part of its layout:
	// those with components, none of them structural (world, zone, floor,
	// room, exit, dock, player).
	Things map[string]bool
	// Plots are where rooms and docks are drawn on their maps.
	Plots map[string]*Plot
	// Exits are the exit entities; rooms' Exits are the ways they open.
	Exits        map[string]bool
	Descriptions map[string]Description
	// Spawn is where each thing starts: the location of an entity that
	// isn't a room, dock or floor. A thing with none starts offstage.
	Spawn    map[string]string
	Portable map[string]bool
	Scenery  map[string]bool
	// Buttons are things players press, with the value each stands for.
	Buttons map[string]string
	// ButtonWorksIf holds the conditions under which a button works.
	ButtonWorksIf map[string][]Condition
	Speech        map[string]Speech
	Naming        map[string]Naming
}
type Clock struct {
	IntervalMS int64
	SoundHops  int
	Broadcast  bool // An omitted clock range reaches every room.
	Conditions []Condition
	Near       string
	Far        string
}
type Manifest struct {
	KeepPositions bool
	SayHops       int
	// Name is the story's title.
	Name string
	// Entry is the room players are moved to when the host starts; empty
	// leaves them where they are.
	Entry string
	// StartingRoom is the lobby room players appear in when they join. Its
	// zone is the lobby.
	StartingRoom string
	// Opening is narrated to everyone when the host starts.
	Opening []string
	// OpeningPaceMS is the time between opening lines; 0 shows them at once.
	OpeningPaceMS int64
	// Waiting is narrated while players wait in the lobby, one line every
	// WaitingMS to twice that.
	Waiting   []string
	WaitingMS int64
	// MaxPlayers is the most players in one game.
	MaxPlayers          int
	AnyoneCanStart      bool
	FullDescriptions    bool
	AllowLateJoin       bool
	StartText, JoinText string
	ShoutHops           int
	// PlayerDescription is what others see when they look at a player,
	// with {name} for the player's name. Empty uses a plain line.
	PlayerDescription string
}

// DefaultMaxPlayers is a game's player limit when the world doesn't set one.
const DefaultMaxPlayers = 4

// StartedFlag is set by the engine when the host starts the game.
const StartedFlag = "started"

// WonFlag and LostFlag, set by a successful action, end the whole party's
// game with that outcome.
const (
	WonFlag  = "game-won"
	LostFlag = "game-lost"
)

type World struct {
	// ID names the world on the server: its directory's name. Empty for a
	// world loaded from files alone.
	ID         string
	Containers map[string]bool
	Clocks     map[string]Clock
	Actions    map[string]map[string]Action
	// Workflows are behaviour owned by their entities, by entity id.
	Workflows map[string]Workflow
	// Machines are entities' state machines, by entity id.
	Machines map[string]StateMachine
	// Beats are the author's outline of the story, by entity id. The
	// engine doesn't run them; the editor and playtests read them.
	Beats map[string]Beat
	// Warnings are problems that don't stop the world loading, such as a
	// beat that links to something that isn't there.
	Warnings []string
	// talk holds the dialogue files by path, for checking links to lines.
	talk map[string]*worldpb.Dialogue
	// entities are the authored entities, read by queries, in id order.
	entities    map[string]*worldpb.Entity
	entityOrder []string
	Manifest
	Area
	Fingerprint string
}

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

func Keys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Load reads and validates a world. NPC dialogue matches authored phrasing
// patterns only; use LoadWith to match examples by meaning as well.
func Load(directory string) (*World, error) {
	return LoadWith(directory, nil)
}

// LoadWith is Load with an embedding model for dialogue examples; nil means
// patterns only.
func LoadWith(directory string, embedder dialogue.Embedder) (*World, error) {
	root, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	readFile := func(file string) ([]byte, error) {
		path, err := filepath.EvalSymlinks(filepath.Join(root, file))
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("world file escapes directory: %s", file)
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular world file: %s", file)
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		const limit = MaxFileSize
		data, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			return nil, err
		}
		if len(data) > limit {
			return nil, fmt.Errorf("world file exceeds %d bytes: %s", limit, file)
		}
		return data, nil
	}
	w, err := LoadFrom(readFile, embedder)
	if err != nil {
		return nil, err
	}
	w.ID = filepath.Base(root)
	return w, nil
}

// LoadFrom loads a world whose files come from readFile, given paths relative
// to the world directory. The world editor uses it to check unsaved edits.
func LoadFrom(readFile func(file string) ([]byte, error), embedder dialogue.Embedder) (*World, error) {
	digest := sha256.New()
	read := func(file string, into proto.Message) error {
		data, err := readFile(file)
		if err != nil {
			return err
		}
		if err := decodeWorldFile(file, data, into); err != nil {
			return err
		}
		// The fingerprint covers every file's content in load order.
		encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(into)
		if err != nil {
			return err
		}
		fmt.Fprintf(digest, "%s\x00%d\x00", file, len(encoded))
		digest.Write(encoded)
		return nil
	}
	w, err := loadEntities(read)
	if err != nil {
		return nil, err
	}
	flags := map[string]bool{}
	files, err := w.readDialogue(read, flags)
	if err != nil {
		return nil, err
	}
	if err := w.validate(flags); err != nil {
		return nil, err
	}
	if err := w.compileDialogue(files, flags, embedder); err != nil {
		return nil, err
	}
	w.Fingerprint = hex.EncodeToString(digest.Sum(nil))
	return w, nil
}

// manifestFile is the root file of every world directory.
const manifestFile = "world.textproto"

// ManifestFile is the root file of every world directory.
const ManifestFile = manifestFile

// DecodeFile parses one world file, checking its header line.
func DecodeFile(file string, data []byte, into proto.Message) error {
	return decodeWorldFile(file, data, into)
}

// extraSpace undoes the whitespace prototext randomly adds after a field
// name, so files written by different builds are byte-identical.
var extraSpace = regexp.MustCompile(`(?m)^(\s*[a-z_]+):\s+`)

// MarshalFile writes a world file the way the editor and converter do: the
// header line naming the message type, a blank line, then multiline text.
func MarshalFile(m proto.Message) ([]byte, error) {
	body, err := prototext.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(m)
	if err != nil {
		return nil, err
	}
	body = extraSpace.ReplaceAll(body, []byte("$1: "))
	var out bytes.Buffer
	fmt.Fprintf(&out, "# proto-message: %s\n\n", m.ProtoReflect().Descriptor().FullName())
	out.Write(body)
	return out.Bytes(), nil
}

// MaxFileSize is the largest world file the loader reads.
const MaxFileSize = 2 << 20

// decodeWorldFile parses one textproto file. Its first line must name the
// file's message type, as the world editor writes it.
func decodeWorldFile(file string, data []byte, into proto.Message) error {
	want := "# proto-message: " + string(into.ProtoReflect().Descriptor().FullName())
	first, _, _ := bytes.Cut(data, []byte("\n"))
	if got := strings.TrimSpace(string(first)); got != want {
		return fmt.Errorf("%s: first line must be %q, found %q", file, want, got)
	}
	// prototext skips reserved field names without a word, so an old world
	// that still includes other files would load with entities missing.
	if _, ok := into.(*worldpb.Collection); ok {
		if err := rejectInclude(data); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	if m := renamedField.FindSubmatch(stripped(data)); m != nil {
		return fmt.Errorf("%s: %s", file, renamed[string(m[1])])
	}
	if err := prototext.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

// renamed says what became of fields that were renamed or removed. prototext
// skips reserved names without a word, so a file still using one would load
// with its text or settings missing.
var renamed = map[string]string{
	"ride":    "the intro field ride is now waiting",
	"ride_ms": "the intro field ride_ms is now waiting_ms",
	"seats":   "the world field seats is gone: players have no seats; set spawn max_players for the player limit",
}

// renamedField finds a renamed field name as a whole token, before a colon
// or an opening brace (a message field's colon is optional), whatever comes
// before it.
var renamedField = regexp.MustCompile(`(?:^|[^\w.])(ride|ride_ms|seats)\s*[:{<]`)

// quotedOrComment matches a string literal or a comment in text format.
var quotedOrComment = regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|#[^\n]*`)

// stripped blanks out strings and comments, so only field names and values
// are left to search. A comment becomes a space, as it separates tokens.
func stripped(data []byte) []byte {
	return quotedOrComment.ReplaceAllFunc(data, func(m []byte) []byte {
		if m[0] == '#' {
			return []byte(" ")
		}
		return []byte(`""`)
	})
}

// oldCollection is Collection as it was before include was reserved, so
// the text parser itself can say whether a file sets it, whatever the
// layout, and ignore the word in comments and strings.
var oldCollection = sync.OnceValues(func() (protoreflect.MessageDescriptor, error) {
	field := func(name string, n int32, typ descriptorpb.FieldDescriptorProto_Type, msg string) *descriptorpb.FieldDescriptorProto {
		f := &descriptorpb.FieldDescriptorProto{
			Name:     proto.String(name),
			JsonName: proto.String(name),
			Number:   proto.Int32(n),
			Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
			Type:     typ.Enum(),
		}
		if msg != "" {
			f.TypeName = proto.String(msg)
		}
		return f
	}
	v2 := worldpb.File_bellweather_world_v2_world_proto
	fd := &descriptorpb.FileDescriptorProto{
		Name:       proto.String("bellweather/world/v2/old_collection.proto"),
		Package:    proto.String("bellweather.world.v2.old"),
		Syntax:     proto.String("proto3"),
		Dependency: []string{v2.Path()},
		MessageType: []*descriptorpb.DescriptorProto{{
			Name: proto.String("Collection"),
			Field: []*descriptorpb.FieldDescriptorProto{
				field("include", 1, descriptorpb.FieldDescriptorProto_TYPE_STRING, ""),
				field("entities", 2, descriptorpb.FieldDescriptorProto_TYPE_MESSAGE, ".bellweather.world.v2.Entity"),
			},
		}},
	}
	f, err := protodesc.NewFile(fd, protoregistry.GlobalFiles)
	if err != nil {
		return nil, err
	}
	return f.Messages().ByName("Collection"), nil
})

func rejectInclude(data []byte) error {
	md, err := oldCollection()
	if err != nil {
		return err
	}
	m := dynamicpb.NewMessage(md)
	// A file that doesn't parse here fails the real parse with a better error.
	if prototext.Unmarshal(data, m) != nil {
		return nil
	}
	if m.Has(md.Fields().ByName("include")) {
		return fmt.Errorf("include is no longer supported; a world keeps every entity in %s (move the included files' entities into it)", manifestFile)
	}
	return nil
}

func text(t *worldpb.Text) string { return t.GetValue() }

func (w *World) validate(flags map[string]bool) error {
	if _, ok := w.Rooms[w.StartingRoom]; !ok {
		return fmt.Errorf("unknown spawn start room %q", w.StartingRoom)
	}
	if strings.TrimSpace(w.Name) == "" {
		return fmt.Errorf("the world needs a name")
	}
	if _, ok := w.Rooms[w.Entry]; w.Entry != "" && !ok {
		return fmt.Errorf("unknown spawn entry room %q", w.Entry)
	}
	for _, line := range append(slices.Clone(w.Opening), w.Waiting...) {
		if strings.TrimSpace(line) == "" {
			return fmt.Errorf("empty intro line")
		}
	}
	flags[StartedFlag] = true
	for id, n := range w.Naming {
		if err := n.check(flags); err != nil {
			return fmt.Errorf("entity %s: %w", id, err)
		}
	}
	// Things need a name, and a description unless they talk.
	for _, id := range w.entityOrder {
		_, talks := w.Speech[id]
		if w.thing(id) && (strings.TrimSpace(w.Names[id]) == "" || (!talks && w.Descriptions[id].Text == "")) {
			return fmt.Errorf("entity %s needs a name and a description", id)
		}
	}
	if err := w.validateBehaviors(flags); err != nil {
		return err
	}
	for _, id := range Keys(w.Docks) {
		for _, e := range w.Docks[id].Exits {
			if e.Requires != "" && !flags[e.Requires] {
				return fmt.Errorf("unknown flag %s", e.Requires)
			}
		}
	}
	docked := map[string]string{}
	for _, id := range Keys(w.Rooms) {
		if d := w.Rooms[id].Dock; d != "" {
			if other, dup := docked[d]; dup {
				return fmt.Errorf("rooms %s and %s both start in dock %s", other, id, d)
			}
			docked[d] = id
		}
	}
	for id, room := range w.Rooms {
		if !identifier.MatchString(id) || w.Names[id] == "" || w.Descriptions[id].Text == "" {
			return fmt.Errorf("invalid room %s", id)
		}
		for dir, e := range room.Exits {
			_, dock := w.Docks[e.To]
			if _, room := w.Rooms[e.To]; !identifier.MatchString(dir) || (!room && !dock) {
				return fmt.Errorf("unknown exit target or invalid direction: %s/%s", id, dir)
			}
			if e.Requires != "" && !flags[e.Requires] {
				return fmt.Errorf("unknown flag %s", e.Requires)
			}
		}
	}
	for id, d := range w.Descriptions {
		for _, a := range d.Additions {
			if (a.When == "" && len(a.Conditions) == 0) || (a.When != "" && !flags[a.When]) || a.Text == "" {
				return fmt.Errorf("invalid addition on %s: it needs text and a flag or conditions", id)
			}
		}
	}
	for id, npc := range w.Speech {
		if !filepath.IsLocal(npc.Dialogue) {
			return fmt.Errorf("npc %s: dialogue must be a relative file within the world: %q", id, npc.Dialogue)
		}
	}
	return nil
}

func (n Naming) check(flags map[string]bool) error {
	for _, a := range n.Aliases {
		if a == "" {
			return fmt.Errorf("an alias can't be empty")
		}
	}
	if i := n.Introduction; i != nil && (strings.TrimSpace(i.Name) == "" || !flags[i.When]) {
		return fmt.Errorf("an introduction needs a name and a known flag, not %q", i.When)
	}
	return nil
}
