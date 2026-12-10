// Package world loads immutable authored content from a directory, never executable code.
package world

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Exit struct {
	To       string `json:"to"`
	Sound    bool   `json:"sound"`
	Requires string `json:"requires,omitempty"`
}
type Addition struct {
	When string `json:"when"`
	Text string `json:"text"`
}
type Room struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Exits       map[string]Exit `json:"exits"`
	Additions   []Addition      `json:"additions,omitempty"`
}
type Effect struct {
	Room string `json:"room"`
	Text string `json:"text"`
}
type Action struct {
	Result      string  `json:"result"`
	Observation string  `json:"observation"`
	Flag        string  `json:"flag,omitempty"`
	Repeat      string  `json:"repeat,omitempty"`
	Effect      *Effect `json:"effect,omitempty"`
}
type Item struct {
	Name        string            `json:"name"`
	Room        string            `json:"room"`
	Description string            `json:"description"`
	Takeable    bool              `json:"takeable,omitempty"`
	Actions     map[string]Action `json:"actions,omitempty"`
}
type NPC struct {
	Name     string            `json:"name"`
	Room     string            `json:"room"`
	Greeting string            `json:"greeting"`
	Topics   map[string]string `json:"topics"`
	Dialogue string            `json:"dialogue,omitempty"`
	dialogue *npcDialogue
}
type Area struct {
	Rooms map[string]Room `json:"rooms"`
	Items map[string]Item `json:"items,omitempty"`
	NPCs  map[string]NPC  `json:"npcs,omitempty"`
}
type Clock struct {
	Room string `json:"room"`
	Near string `json:"near"`
	Far  string `json:"far"`
}
type Manifest struct {
	Name    string   `json:"name"`
	Car     string   `json:"car"`
	Hotel   string   `json:"hotel"`
	Entry   string   `json:"entry"`
	Arrival []string `json:"arrival"`
	Clock   Clock    `json:"clock"`
}
type World struct {
	Manifest
	Area
	Fingerprint   string
	DialogueFiles map[string]dialogueSource `json:"dialogueFiles,omitempty"`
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
func Load(directory string) (*World, error) {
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
		const limit = 2 << 20
		data, err := io.ReadAll(io.LimitReader(f, limit+1))
		if err != nil {
			return nil, err
		}
		if len(data) > limit {
			return nil, fmt.Errorf("world file exceeds %d bytes: %s", limit, file)
		}
		return data, nil
	}
	read := func(file string, into any) error {
		data, err := readFile(file)
		if err != nil {
			return err
		}
		return decodeWorldFile(file, data, into)
	}
	w := &World{}
	if err := read("world.json", &w.Manifest); err != nil {
		return nil, err
	}
	var car, hotel Area
	if err := read(w.Car, &car); err != nil {
		return nil, err
	}
	if err := read(w.Hotel, &hotel); err != nil {
		return nil, err
	}
	if len(car.Rooms) != 1 || car.Rooms["car"].Name == "" || hotel.Rooms["car"].Name != "" {
		return nil, fmt.Errorf("car content must define only the car room; hotel cannot redefine it")
	}
	w.Area = Area{Rooms: map[string]Room{}, Items: map[string]Item{}, NPCs: map[string]NPC{}}
	for _, area := range []Area{car, hotel} {
		for id, v := range area.Rooms {
			if _, ok := w.Rooms[id]; ok {
				return nil, fmt.Errorf("duplicate room %s", id)
			}
			w.Rooms[id] = v
		}
		for id, v := range area.Items {
			if _, ok := w.Items[id]; ok {
				return nil, fmt.Errorf("duplicate item %s", id)
			}
			w.Items[id] = v
		}
		for id, v := range area.NPCs {
			if _, ok := w.NPCs[id]; ok {
				return nil, fmt.Errorf("duplicate npc %s", id)
			}
			w.NPCs[id] = v
		}
	}
	flags := map[string]bool{}
	if err := w.validate(flags); err != nil {
		return nil, err
	}
	if err := w.readDialogue(readFile); err != nil {
		return nil, err
	}
	if err := w.compileDialogue(flags); err != nil {
		return nil, err
	}
	encoded, err := w.Content()
	if err != nil {
		return nil, err
	}
	w.Fingerprint = fingerprint(encoded)
	return w, nil
}
func fingerprint(content []byte) string {
	digest := sha256.Sum256(content)
	return hex.EncodeToString(digest[:])
}

// Content returns the canonical encoding that the fingerprint hashes. Saved games keep a copy
// so they can finish on the content they started with after the world directory changes.
func (w *World) Content() ([]byte, error) {
	c := *w
	c.Fingerprint = ""
	return json.Marshal(&c)
}

// Decode restores archived content. The bytes must hash to the fingerprint they were stored
// under, and the content must still pass validation under the current engine.
func Decode(want string, content []byte) (*World, error) {
	if fingerprint(content) != want {
		return nil, fmt.Errorf("archived world %s does not match its fingerprint", want)
	}
	w := &World{}
	if err := json.Unmarshal(content, w); err != nil {
		return nil, fmt.Errorf("archived world %s: %w", want, err)
	}
	flags := map[string]bool{}
	if err := w.validate(flags); err != nil {
		return nil, fmt.Errorf("archived world %s: %w", want, err)
	}
	if err := w.compileDialogue(flags); err != nil {
		return nil, fmt.Errorf("archived world %s: %w", want, err)
	}
	w.Fingerprint = want
	return w, nil
}

func decodeWorldFile(file string, data []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%s: expected one JSON value", file)
	}
	return nil
}

func (w *World) validate(flags map[string]bool) error {
	if strings.TrimSpace(w.Name) == "" || len(w.Arrival) == 0 || w.Rooms[w.Entry].Name == "" || w.Entry == "car" || w.Clock.Room == "car" || w.Rooms[w.Clock.Room].Name == "" || w.Clock.Near == "" || w.Clock.Far == "" {
		return fmt.Errorf("invalid world name, arrival, entry, or clock")
	}
	for _, line := range w.Arrival {
		if strings.TrimSpace(line) == "" {
			return fmt.Errorf("empty arrival line")
		}
	}
	for id, item := range w.Items {
		if !identifier.MatchString(id) || item.Name == "" || item.Description == "" || w.Rooms[item.Room].Name == "" {
			return fmt.Errorf("invalid item %s", id)
		}
		for verb, a := range item.Actions {
			if (verb != "open" && verb != "use") || a.Result == "" || a.Observation == "" {
				return fmt.Errorf("invalid action %s/%s", id, verb)
			}
			if a.Flag != "" {
				if !identifier.MatchString(a.Flag) || a.Repeat == "" {
					return fmt.Errorf("flagged action needs a valid flag and repeat text")
				}
				flags[a.Flag] = true
			}
			if a.Effect != nil && (a.Flag == "" || w.Rooms[a.Effect.Room].Name == "" || a.Effect.Text == "") {
				return fmt.Errorf("invalid effect on %s", id)
			}
		}
	}
	for id, room := range w.Rooms {
		if !identifier.MatchString(id) || room.Name == "" || room.Description == "" {
			return fmt.Errorf("invalid room %s", id)
		}
		for dir, e := range room.Exits {
			if !identifier.MatchString(dir) || w.Rooms[e.To].Name == "" {
				return fmt.Errorf("unknown exit target or invalid direction: %s/%s", id, dir)
			}
			if id == "car" || e.To == "car" {
				return fmt.Errorf("car travel is controlled by start")
			}
			if e.Requires != "" && !flags[e.Requires] {
				return fmt.Errorf("unknown flag %s", e.Requires)
			}
		}
		for _, a := range room.Additions {
			if !flags[a.When] || a.Text == "" {
				return fmt.Errorf("invalid room addition %s", id)
			}
		}
	}
	for id, npc := range w.NPCs {
		if !identifier.MatchString(id) || w.Rooms[npc.Room].Name == "" || strings.TrimSpace(npc.Name) == "" {
			return fmt.Errorf("invalid npc %s", id)
		}
		if npc.Dialogue != "" {
			if !filepath.IsLocal(npc.Dialogue) {
				return fmt.Errorf("npc %s: dialogue must be a relative directory within the world: %s", id, npc.Dialogue)
			}
			if npc.Greeting != "" || npc.Topics != nil {
				return fmt.Errorf("npc %s mixes a dialogue directory with inline dialogue", id)
			}
			continue
		}
		if npc.Greeting == "" || len(npc.Topics) == 0 {
			return fmt.Errorf("invalid inline dialogue for npc %s", id)
		}
		for topic, text := range npc.Topics {
			if !identifier.MatchString(topic) || text == "" {
				return fmt.Errorf("invalid topic %s/%s", id, topic)
			}
		}
	}
	return nil
}
