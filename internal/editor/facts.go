package editor

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"hotel-bellweather/internal/world"
	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Fact is one piece of story state: a flag, a state key on an entity, or
// carrying a thing. Moments set, clear and read it.
type Fact struct {
	// ID is "flag:NAME", "state:ENTITY.KEY" or "item:ENTITY".
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Name is the flag, the state key or the thing's id.
	Name string `json:"name"`
	// Entity owns a state or is the thing carried; "" for flags.
	Entity string `json:"entity,omitempty"`
	// Engine says the engine sets or reads it, such as `started`.
	Engine   string   `json:"engine,omitempty"`
	Sets     []string `json:"sets"`
	Clears   []string `json:"clears"`
	Reads    []string `json:"reads"`
	ReadsNot []string `json:"reads_not"`
	// Tests are moments that check it inside one branch of a workflow:
	// it changes which way the run goes, but isn't needed for it to start.
	Tests []string `json:"tests"`
}

// Moment is one place in the world that touches facts: an action, a
// passage, a line of dialogue, a workflow handler, a text addition.
type Moment struct {
	ID string `json:"id"`
	// Kind is action, exit, text, name, line, question, handler, activity,
	// clock, button, take or engine.
	Kind  string `json:"kind"`
	Label string `json:"label"`
	// Entity is the entity it belongs to; File the dialogue file, if any.
	Entity string `json:"entity,omitempty"`
	File   string `json:"file,omitempty"`
	// Path is the field path inside the entity or file, such as
	// usable.actions[0].
	Path string `json:"path,omitempty"`
	// Room is where it happens, when that is known.
	Room     string   `json:"room,omitempty"`
	Sets     []string `json:"sets"`
	Clears   []string `json:"clears"`
	Reads    []string `json:"reads"`
	ReadsNot []string `json:"reads_not"`
	// Tests are facts checked inside a workflow's branches (an If, a
	// step's own conditions). Unlike Reads, the moment can start without
	// them: one branch or another runs.
	Tests []string `json:"tests"`
}

// Facts is the fact index of a world: every fact and every moment that
// touches one.
type Facts struct {
	Facts   []Fact   `json:"facts"`
	Moments []Moment `json:"moments"`
}

func flagFact(name string) string         { return "flag:" + name }
func stateFact(entity, key string) string { return "state:" + entity + "." + key }
func itemFact(entity string) string       { return "item:" + entity }

// indexer collects moments and facts as it walks entities and dialogue.
type indexer struct {
	byID    map[string]*worldpb.Entity
	moments map[string]*Moment
	order   []string
	facts   map[string]*Fact
}

func (x *indexer) name(id string) string {
	if e := x.byID[id]; e != nil {
		if n := e.GetName().GetValue(); n != "" {
			return n
		}
	}
	return id
}

// room is the room an entity is in or is, following locations up.
func (x *indexer) room(id string) string {
	for range 32 {
		e := x.byID[id]
		if e == nil {
			return ""
		}
		if e.GetRoom() != nil {
			return id
		}
		if e.GetExit() != nil {
			return e.GetExit().GetFrom()
		}
		id = e.GetLocation().GetIn()
	}
	return ""
}

func (x *indexer) fact(id string) *Fact {
	f := x.facts[id]
	if f == nil {
		f = &Fact{ID: id, Sets: []string{}, Clears: []string{}, Reads: []string{}, ReadsNot: []string{}, Tests: []string{}}
		kind, rest, _ := strings.Cut(id, ":")
		f.Kind, f.Name = kind, rest
		switch kind {
		case "state":
			f.Entity, f.Name, _ = strings.Cut(rest, ".")
		case "item":
			f.Entity = rest
		}
		x.facts[id] = f
	}
	return f
}

func (x *indexer) moment(m Moment) *Moment {
	if got := x.moments[m.ID]; got != nil {
		return got
	}
	m.Sets, m.Clears, m.Reads, m.ReadsNot, m.Tests = []string{}, []string{}, []string{}, []string{}, []string{}
	x.moments[m.ID] = &m
	x.order = append(x.order, m.ID)
	return &m
}

// touch records that moment m does role to fact.
func (x *indexer) touch(m *Moment, role, fact string) {
	if m == nil || fact == "" || strings.Contains(fact, "$") {
		return
	}
	f := x.fact(fact)
	add := func(list *[]string, v string) {
		if !slices.Contains(*list, v) {
			*list = append(*list, v)
		}
	}
	switch role {
	case "set":
		add(&m.Sets, fact)
		add(&f.Sets, m.ID)
	case "clear":
		add(&m.Clears, fact)
		add(&f.Clears, m.ID)
	case "read":
		add(&m.Reads, fact)
		add(&f.Reads, m.ID)
	case "not":
		add(&m.ReadsNot, fact)
		add(&f.ReadsNot, m.ID)
	case "test":
		add(&m.Tests, fact)
		add(&f.Tests, m.ID)
	}
}

// IndexFacts builds the fact index of a world's entities and dialogue
// files, given by path.
func IndexFacts(entities []*worldpb.Entity, dialogue map[string]*worldpb.Dialogue) Facts {
	x := &indexer{byID: map[string]*worldpb.Entity{}, moments: map[string]*Moment{}, facts: map[string]*Fact{}}
	for _, e := range entities {
		x.byID[e.GetId()] = e
	}
	start := x.moment(Moment{ID: "engine:start", Kind: "engine", Label: "The host starts the game"})
	x.touch(start, "set", flagFact(world.StartedFlag))
	x.fact(flagFact(world.StartedFlag)).Engine = "set when the host starts the game"
	for _, e := range entities {
		x.entity(e)
	}
	files := make([]string, 0, len(dialogue))
	for f := range dialogue {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		x.dialogue(f, dialogue[f])
	}
	for _, id := range []string{world.WonFlag, world.LostFlag} {
		if f := x.facts[flagFact(id)]; f != nil {
			outcome := "won"
			if id == world.LostFlag {
				outcome = "lost"
			}
			f.Engine = "ends the game: " + outcome
			end := x.moment(Moment{ID: "engine:" + id, Kind: "engine", Label: "The game ends: " + outcome})
			x.touch(end, "read", f.ID)
		}
	}
	// A portable thing that something needs is had by taking it from the
	// room it lies in; a container's contents are handed out by actions.
	// Sorted, so the moments come out in the same order every time.
	ids := make([]string, 0, len(x.facts))
	for id := range x.facts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		f := x.facts[id]
		if f.Kind != "item" || len(f.Sets) > 0 {
			continue
		}
		e := x.byID[f.Entity]
		if e.GetPortable() == nil || e.GetLocation().GetIn() == "" || x.byID[e.GetLocation().GetIn()].GetRoom() == nil {
			continue
		}
		take := x.moment(Moment{ID: "take:" + f.Entity, Kind: "take", Label: "Take " + x.name(f.Entity), Entity: f.Entity, Room: x.room(f.Entity)})
		x.touch(take, "set", f.ID)
	}
	out := Facts{Facts: []Fact{}, Moments: []Moment{}}
	for _, id := range x.order {
		out.Moments = append(out.Moments, *x.moments[id])
	}
	for _, f := range x.facts {
		out.Facts = append(out.Facts, *f)
	}
	sort.Slice(out.Facts, func(i, j int) bool { return out.Facts[i].ID < out.Facts[j].ID })
	return out
}

// entity walks one entity's components for moments.
func (x *indexer) entity(e *worldpb.Entity) {
	id := e.GetId()
	name := x.name(id)
	room := x.room(id)
	if ex := e.GetExit(); ex != nil {
		label := fmt.Sprintf("Way %s from %s", ex.GetDirection(), x.name(ex.GetFrom()))
		m := x.moment(Moment{ID: id, Kind: "exit", Label: label, Entity: id, Path: "exit", Room: ex.GetFrom()})
		x.touch(m, "read", flagIf(ex.GetRequires()))
		x.conditions(m, ex.GetConditions())
		x.conditions(m, ex.GetTraverseIf())
	}
	if d := e.GetDescription(); d != nil {
		for i, a := range d.GetAdditions() {
			m := x.moment(Moment{ID: fmt.Sprintf("%s/description.additions[%d]", id, i), Kind: "text", Label: "Text of " + name, Entity: id, Path: fmt.Sprintf("description.additions[%d]", i), Room: room})
			x.touch(m, "read", flagIf(a.GetWhen()))
			x.conditions(m, a.GetConditions())
		}
	}
	if in := e.GetIntroduction(); in != nil && in.GetWhen() != "" {
		m := x.moment(Moment{ID: id + "/introduction", Kind: "name", Label: name + " goes by " + in.GetName().GetValue(), Entity: id, Path: "introduction", Room: room})
		x.touch(m, "read", flagFact(in.GetWhen()))
	}
	if c := e.GetClock(); c != nil && len(c.GetConditions()) > 0 {
		m := x.moment(Moment{ID: id + "/clock", Kind: "clock", Label: name + " chimes", Entity: id, Path: "clock", Room: room})
		x.conditions(m, c.GetConditions())
	}
	if b := e.GetButton(); b != nil && len(b.GetWorksIf()) > 0 {
		m := x.moment(Moment{ID: id + "/button", Kind: "button", Label: name + " works", Entity: id, Path: "button", Room: room})
		x.conditions(m, b.GetWorksIf())
	}
	for i, a := range e.GetUsable().GetActions() {
		verb := a.GetCommand()
		if verb == "" {
			verb = strings.ToLower(strings.TrimPrefix(a.GetVerb().String(), "VERB_"))
			if verb == "unspecified" {
				verb = "use"
			}
		}
		path := fmt.Sprintf("usable.actions[%d]", i)
		label := strings.ToUpper(verb[:1]) + verb[1:] + " " + name
		m := x.moment(Moment{ID: momentID(id, path, a.GetId()), Kind: "action", Label: label, Entity: id, Path: path, Room: room})
		x.conditions(m, a.GetConditions())
		if it := a.GetRequiresItem(); it != "" {
			x.touch(m, "read", itemFact(it))
		}
		toggle := a.GetUndo().GetValue() != "" || len(a.GetUndoChanges()) > 0
		for _, f := range []string{flagIf(a.GetFlag()), stateIf(id, a.GetState())} {
			x.touch(m, "set", f)
			if toggle {
				x.touch(m, "clear", f)
			}
		}
		x.changes(m, a.GetChanges())
		x.changes(m, a.GetUndoChanges())
		for _, l := range a.GetLater() {
			x.changes(m, l.GetChanges())
		}
	}
	if wf := e.GetWorkflow(); wf != nil {
		for i, h := range wf.GetHandlers() {
			path := fmt.Sprintf("workflow.handlers[%d]", i)
			m := x.moment(Moment{ID: momentID(id, path, h.GetId()), Kind: "handler", Label: fmt.Sprintf("%s hears %s", name, h.GetEvent()), Entity: id, Path: path, Room: room})
			x.conditions(m, h.GetConditions())
			x.step(m, id, h.GetRun().ProtoReflect())
		}
		for i, a := range wf.GetActivities() {
			path := fmt.Sprintf("workflow.activities[%d]", i)
			m := x.moment(Moment{ID: id + "/" + path, Kind: "activity", Label: fmt.Sprintf("%s: %s", name, a.GetName()), Entity: id, Path: path, Room: room})
			x.step(m, id, a.GetRun().ProtoReflect())
		}
	}
}

// momentID names an action or handler: by its stable id when it has one,
// as `ENTITY#ID`, the form beats link to; else by its place in the list.
func momentID(entity, path, id string) string {
	if id != "" {
		return entity + "#" + id
	}
	return entity + "/" + path
}

func flagIf(name string) string {
	if name == "" {
		return ""
	}
	return flagFact(name)
}

func stateIf(entity, key string) string {
	if key == "" || entity == "" {
		return ""
	}
	return stateFact(entity, key)
}

func (x *indexer) conditions(m *Moment, list []*worldpb.Condition) {
	for _, c := range list {
		if c.GetState() == "" || c.GetRunning() != "" || c.GetIn() != "" || c.GetValue() != "" || c.GetEquals() != "" {
			continue
		}
		role := "read"
		if c.GetUnset() {
			role = "not"
		}
		x.touch(m, role, stateIf(c.GetEntity(), c.GetState()))
	}
}

func (x *indexer) changes(m *Moment, list []*worldpb.Change) {
	for _, c := range list {
		x.touch(m, "set", stateIf(c.GetEntity(), c.GetSet()))
		x.touch(m, "clear", stateIf(c.GetEntity(), c.GetClear()))
		if c.GetGiveToActor() {
			x.touch(m, "set", itemFact(c.GetEntity()))
		}
	}
}

// step walks a workflow step tree: sets and clears change the owner's
// state, and every condition in it is a test of one branch.
func (x *indexer) step(m *Moment, owner string, msg protoreflect.Message) {
	if !msg.IsValid() {
		return
	}
	switch v := msg.Interface().(type) {
	case *worldpb.Step:
		x.touch(m, "set", stateIf(owner, v.GetSet()))
		x.touch(m, "clear", stateIf(owner, v.GetClear()))
	case *worldpb.Condition:
		// Inside the run, a condition picks a branch; it isn't a
		// prerequisite of the whole handler.
		if v.GetState() != "" && v.GetRunning() == "" && v.GetIn() == "" && v.GetValue() == "" && v.GetEquals() == "" {
			x.touch(m, "test", stateIf(v.GetEntity(), v.GetState()))
		}
		return
	}
	msg.Range(func(fd protoreflect.FieldDescriptor, val protoreflect.Value) bool {
		if fd.Kind() != protoreflect.MessageKind {
			return true
		}
		if fd.IsList() {
			for i := range val.List().Len() {
				x.step(m, owner, val.List().Get(i).Message())
			}
		} else if !fd.IsMap() {
			x.step(m, owner, val.Message())
		}
		return true
	})
}

// dialogue walks one dialogue file. Its NPC is the entity whose speech
// names the file.
func (x *indexer) dialogue(file string, d *worldpb.Dialogue) {
	npc := ""
	for id, e := range x.byID {
		if e.GetSpeech().GetDialogue() == file && (npc == "" || id < npc) {
			npc = id
		}
	}
	who := file
	if npc != "" {
		who = x.name(npc)
	}
	room := x.room(npc)
	for i, l := range d.GetLines() {
		about := "greeting"
		switch l.GetOn() {
		case worldpb.LineOn_LINE_ON_ANYTHING:
			about = "anything else"
		case worldpb.LineOn_LINE_ON_UNSPECIFIED:
			about = x.name(l.GetTopic())
		}
		path := fmt.Sprintf("lines[%d]", i)
		mid := file + "#" + path
		if l.GetId() != "" {
			mid = fileRef(file) + "#" + l.GetId()
		}
		m := x.moment(Moment{ID: mid, Kind: "line", Label: fmt.Sprintf("%s on %s", who, about), Entity: npc, File: file, Path: path, Room: room})
		x.touch(m, "set", flagIf(l.GetSets()))
		for _, f := range l.GetWhen().GetFlags() {
			x.touch(m, "read", flagFact(f))
		}
		for _, f := range l.GetWhen().GetNotFlags() {
			x.touch(m, "not", flagFact(f))
		}
	}
	for i, q := range d.GetQuestions() {
		label := q.GetLabel().GetValue()
		if label == "" {
			label = q.GetId()
		}
		path := fmt.Sprintf("questions[%d]", i)
		m := x.moment(Moment{ID: file + "#" + path, Kind: "question", Label: fmt.Sprintf("%s on %s", who, label), Entity: npc, File: file, Path: path, Room: room})
		x.touch(m, "set", flagIf(q.GetSets()))
		x.touch(m, "read", flagIf(q.GetVariant().GetWhenFlag()))
	}
}

// Facts returns the fact index of the working copy, unsaved edits
// included. Dialogue files that don't read are left out.
func (w *Workspace) Facts() Facts {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.facts(w.dialogues())
}

// facts builds the index from the dialogue files given; the caller holds
// w.mu.
func (w *Workspace) facts(files []string) Facts {
	return IndexFacts(w.table.GetEntities(), w.talks(files))
}

// talks reads the dialogue files given, unsaved edits included; files
// that don't read are left out. The caller holds w.mu.
func (w *Workspace) talks(files []string) map[string]*worldpb.Dialogue {
	talk := map[string]*worldpb.Dialogue{}
	for _, file := range files {
		if t := w.talk[file]; t != nil {
			talk[file] = t.msg
			continue
		}
		data, err := w.readDisk(file)
		if err != nil {
			continue
		}
		d := &worldpb.Dialogue{}
		if world.DecodeFile(file, data, d) == nil {
			talk[file] = d
		}
	}
	return talk
}
