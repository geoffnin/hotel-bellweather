package editor

import (
	"slices"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// A template is a starting set of components and a default icon, like a
// node type offered when adding a node in Godot. Entities don't remember
// their template: the editor shows each entity with the icon of the first
// template it matches, and changing components can change that.
type template struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Icon  string `json:"icon"`
	// Match lists components; an entity with any of them matches.
	Match []string `json:"match"`
	// In is the (ref) of the place a new entity goes: components the place
	// must have. Empty means it goes nowhere.
	In string `json:"in,omitempty"`
	// InLabel names that place in the New dialog.
	InLabel string `json:"in_label,omitempty"`
	// Offstage allows creating it with no place.
	Offstage bool `json:"offstage,omitempty"`
	// Create is false for templates the editor only uses for icons.
	Create bool `json:"create"`
	// Starts lists the components a new entity gets, for the New dialog.
	Starts []string `json:"starts"`
	// Hint says what the template is for.
	Hint  string                                              `json:"hint"`
	build func(in string, dialogues []string) *worldpb.Entity `json:"-"`
}

func placeholder(s string) *worldpb.Text { return &worldpb.Text{Value: s} }

// templates are tried in order, so the most specific come first.
var templates = []template{
	{
		Name: "world", Label: "World", Icon: "world", Match: []string{"world"},
		Hint: "The world itself; its settings are its components.",
		build: func(string, []string) *worldpb.Entity {
			return &worldpb.Entity{World: &worldpb.World{}}
		},
	},
	{
		Name: "zone", Label: "Zone", Icon: "folder", Match: []string{"zone"}, Create: true,
		Hint: "A group of rooms, such as a building or a vehicle.",
		build: func(string, []string) *worldpb.Entity {
			return &worldpb.Entity{Zone: &worldpb.Zone{}}
		},
	},
	{
		Name: "floor", Label: "Floor", Icon: "floor", Match: []string{"floor"}, Create: true,
		In: "zone", InLabel: "Zone",
		Hint: "One map in a zone, such as a storey or a cellar. Rooms go on it.",
		build: func(in string, _ []string) *worldpb.Entity {
			return &worldpb.Entity{Floor: &worldpb.Floor{}, Location: &worldpb.Location{In: in}}
		},
	},
	{
		Name: "room", Label: "Room", Icon: "room", Match: []string{"room"}, Create: true,
		In: "floor,zone", InLabel: "Zone or floor",
		Hint: "A place players can be.",
		build: func(in string, _ []string) *worldpb.Entity {
			return &worldpb.Entity{
				Room: &worldpb.Room{}, Location: &worldpb.Location{In: in},
				Description: &worldpb.Description{Text: placeholder("Describe what players see here.")},
			}
		},
	},
	{
		Name: "dock", Label: "Dock", Icon: "dock", Match: []string{"dock"}, Create: true,
		In: "floor,zone", InLabel: "Zone or floor",
		Hint: "A slot on the map that a moving room, such as an elevator car, attaches to. Exits lead to it; nobody stands in it.",
		build: func(in string, _ []string) *worldpb.Entity {
			return &worldpb.Entity{Dock: &worldpb.Dock{}, Location: &worldpb.Location{In: in}, Plot: &worldpb.Plot{}}
		},
	},
	{
		Name: "exit", Label: "Exit", Icon: "exit", Match: []string{"exit"}, Create: true,
		In: "room", InLabel: "Leads from",
		Hint: "A way between two rooms, both directions in one entity.",
		build: func(in string, _ []string) *worldpb.Entity {
			return &worldpb.Entity{Exit: &worldpb.Exit{From: in}}
		},
	},
	{
		Name: "player", Label: "Player", Icon: "npc", Match: []string{"player"}, Create: true,
		Hint: "What every player's own entity starts as. Others see its description when they look at a player; {name} is the player's name.",
		build: func(string, []string) *worldpb.Entity {
			return &worldpb.Entity{
				Player:      &worldpb.Player{},
				Description: &worldpb.Description{Text: placeholder("{name} looks ready for anything.")},
			}
		},
	},
	{
		Name: "npc", Label: "Character", Icon: "npc", Match: []string{"speech"}, Create: true,
		In: "room", InLabel: "Room", Offstage: true,
		Hint: "Someone players can talk to.",
		build: func(in string, dialogues []string) *worldpb.Entity {
			e := &worldpb.Entity{Speech: &worldpb.Speech{}, Profile: defaultProfile()}
			if in != "" {
				e.Location = &worldpb.Location{In: in}
			}
			if len(dialogues) > 0 {
				e.Speech.Dialogue = dialogues[0]
			}
			return e
		},
	},
	{
		Name: "button", Label: "Button", Icon: "button", Match: []string{"button"}, Create: true,
		In: "room", InLabel: "Room",
		Hint: "Something players press. A workflow listening to it decides what happens.",
		build: func(in string, _ []string) *worldpb.Entity {
			e := &worldpb.Entity{
				Description: &worldpb.Description{Text: placeholder("Describe it up close.")},
				Button:      &worldpb.Button{},
			}
			if in != "" {
				e.Location = &worldpb.Location{In: in}
			}
			return e
		},
	},
	{
		Name: "item", Label: "Item", Icon: "item", Match: []string{"portable", "usable", "description", "location", "clock"}, Create: true,
		In: "room", InLabel: "Room", Offstage: true,
		Hint: "Something in a room that players can look at, take or use.",
		build: func(in string, _ []string) *worldpb.Entity {
			e := &worldpb.Entity{
				Description: &worldpb.Description{Text: placeholder("Describe it up close.")},
				Portable:    &worldpb.Portable{},
			}
			if in != "" {
				e.Location = &worldpb.Location{In: in}
			}
			return e
		},
	},
	{
		Name: "beat", Label: "Beat", Icon: "timeline", Match: []string{"beat"}, Create: true,
		Hint: "A step of the story, told as story, with a target time. Players never see it; the Story workspace lays beats out.",
		build: func(string, []string) *worldpb.Entity {
			return &worldpb.Entity{Beat: &worldpb.Beat{Story: placeholder("Tell what happens here, as story.")}}
		},
	},
	{
		Name: "empty", Label: "Empty", Icon: "empty", Create: true,
		Hint:  "An entity with no components yet: it loads but does nothing in play until you add some in the inspector.",
		build: func(string, []string) *worldpb.Entity { return &worldpb.Entity{} },
	},
}

func templateNamed(name string) (template, bool) {
	for _, t := range templates {
		if t.Name == name && t.Create {
			return t, true
		}
	}
	return template{}, false
}

// templateOf names the first template an entity's components match: "empty"
// for none, "" when no template matches.
func templateOf(components []string) string {
	if len(components) == 0 {
		return "empty"
	}
	for _, t := range templates {
		for _, c := range t.Match {
			if slices.Contains(components, c) {
				return t.Name
			}
		}
	}
	return ""
}

// defaultProfile starts a character's profile with three tone axes. The
// author can rename or replace them.
func defaultProfile() *worldpb.Profile {
	return &worldpb.Profile{
		Sheet: &worldpb.Text{Value: ProfileSheet},
		Axes: []*worldpb.ToneAxis{
			{Id: "composure", Low: "panicked", High: "calm"},
			{Id: "formality", Low: "casual", High: "formal"},
			{Id: "warmth", Low: "annoyed", High: "friendly"},
		},
		Moods: []*worldpb.MoodDial{
			{Id: "composure", Low: "panicked", High: "calm"},
			{Id: "warmth", Low: "hostile", High: "close"},
			{Id: "patience", Low: "impatient", High: "patient"},
		},
		Influences: []*worldpb.Influence{
			{Axis: "composure", Mood: "composure", Weight: 2},
			{Axis: "warmth", Mood: "warmth", Weight: 2},
			{Axis: "warmth", Mood: "patience", Weight: 1},
			{Axis: "warmth", Player: "warmth", Weight: 1},
			{Axis: "formality", Player: "formality", Weight: 1},
		},
	}
}
