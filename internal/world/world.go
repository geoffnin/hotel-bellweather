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

// The types below are the engine's view of a world. Load builds them from the
// entity table in the typed textproto files described by
// proto/bellweather/world/v2/world.proto (see entities.go).
type Door struct{ Name, Description string }
type Exit struct {
	ID          string
	Conditions  []Condition
	BeforeStart bool
	TraverseIf  []Condition
	To          string
	Sound       bool
	Requires    string
}
type Addition struct {
	Conditions []Condition
	When       string
	Text       string
}
type Room struct {
	ForgetOnExit bool
	// Zone is the id of the zone entity the room belongs to.
	Zone string
	// Floor is the id of the floor entity the room is on, or empty in a
	// zone without floors.
	Floor       string
	Name        string
	Description string
	Exits       map[string]Exit
	Additions   []Addition
	// Plot is where the room sits on its map; nil while it is unplaced.
	Plot *Plot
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
type Condition struct {
	Entity, State, In string
	Unset             bool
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
	// Undo makes the action a switch: while the flag or local state is set, a use clears it
	// and shows Undo (and UndoObservation to others) instead of Repeat.
	Undo, UndoObservation string
}
type Item struct {
	Name string
	// Parent is where the item starts; empty means offstage.
	Parent      string
	Description string
	Takeable    bool
	// Scenery is part of the room: it can be looked at but isn't listed.
	Scenery bool
}
type NPC struct {
	PublicReplies, Takeable bool
	Clarification           string
	Name                    string
	// Parent is where the NPC starts; empty means offstage.
	Parent      string
	Dialogue    string
	Description string
	dialogue    *npcDialogue
}
type Area struct {
	// Zones maps each zone's id to its name.
	Zones  map[string]string
	Floors map[string]Floor
	Rooms  map[string]Room
	Items  map[string]Item
	NPCs   map[string]NPC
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
	Name          string
	Entry         string
	StartingRoom  string
	Arrival       []string
	// ArrivalPaceMS is the time between arrival lines; 0 shows them at once.
	ArrivalPaceMS int64
	// Ride is narrated while players wait to start, one line every RideMS.
	Ride                []string
	RideMS              int64
	Seats               []string
	AnyoneCanStart      bool
	FullDescriptions    bool
	AllowLateJoin       bool
	StartText, JoinText string
	ShoutHops           int
}
type World struct {
	Containers map[string]bool
	Clocks     map[string]Clock
	Doors      map[string]Door
	Actions    map[string]map[string]Action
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
	return LoadFrom(readFile, embedder)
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
	if err := w.validate(flags); err != nil {
		return nil, err
	}
	if err := w.loadDialogue(read, flags, embedder); err != nil {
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
	if err := prototext.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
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
	if strings.TrimSpace(w.Name) == "" || len(w.Arrival) == 0 || w.Rooms[w.Entry].Name == "" {
		return fmt.Errorf("invalid world name, arrival or entry")
	}
	for _, line := range w.Arrival {
		if strings.TrimSpace(line) == "" {
			return fmt.Errorf("empty arrival line")
		}
	}
	for id, item := range w.Items {
		if !identifier.MatchString(id) || item.Name == "" || item.Description == "" {
			return fmt.Errorf("invalid item %s", id)
		}
	}
	if err := w.validateBehaviors(flags); err != nil {
		return err
	}
	for id, room := range w.Rooms {
		if !identifier.MatchString(id) || room.Name == "" || room.Description == "" {
			return fmt.Errorf("invalid room %s", id)
		}
		for dir, e := range room.Exits {
			if !identifier.MatchString(dir) || w.Rooms[e.To].Name == "" {
				return fmt.Errorf("unknown exit target or invalid direction: %s/%s", id, dir)
			}
			if e.Requires != "" && !flags[e.Requires] {
				return fmt.Errorf("unknown flag %s", e.Requires)
			}
		}
		for _, a := range room.Additions {
			if (a.When == "" && len(a.Conditions) == 0) || (a.When != "" && !flags[a.When]) || a.Text == "" {
				return fmt.Errorf("invalid room addition %s", id)
			}
		}
	}

	for id, npc := range w.NPCs {
		if !identifier.MatchString(id) || strings.TrimSpace(npc.Name) == "" {
			return fmt.Errorf("invalid npc %s", id)
		}
		if !filepath.IsLocal(npc.Dialogue) {
			return fmt.Errorf("npc %s: dialogue must be a relative file within the world: %q", id, npc.Dialogue)
		}
	}
	return nil
}
