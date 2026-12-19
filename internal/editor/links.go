package editor

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// Link is one relationship between two objects of the world. Every view
// of the editor reads its relationships from these, so a passage, a
// container or a beat means the same thing on the Map, in Logic and in
// Story.
//
// An object is named by a ref: an entity's id, a fact's id ("flag:NAME",
// "state:ENTITY.KEY", "item:ENTITY") or a dialogue file ("file:PATH").
type Link struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Kind is "ref" (a field of From names To), "fact" (From sets,
	// clears, needs or checks the fact To) or "effect" (From changes a
	// fact that To depends on).
	Kind string `json:"kind"`
	// Verb reads from From to To ("is in", "reveals"); Back reads the
	// other way, as a heading at To ("holds", "revealed by").
	Verb string `json:"verb"`
	Back string `json:"back"`
	// Path is the field in From where the link is written, such as
	// usable.actions[0].changes[1].entity, when there is one.
	Path string `json:"path,omitempty"`
	// Via is the fact an effect goes through.
	Via string `json:"via,omitempty"`
}

// fileRef names a dialogue file as an object.
func fileRef(path string) string { return "file:" + path }

// refWords gives the verbs of a reference field by the end of its path,
// indices dropped. The first match wins, so longer paths come first.
var refWords = []struct{ path, verb, back string }{
	{"location.in", "is in", "holds"},
	{"exit.from", "leads out of", "ways out"},
	{"exit.to", "leads into", "ways in"},
	{"beat.observed.flag", "is observed by", "marks"},
	{"beat.observed.enters", "is observed on entering", "marks"},
	{"speech.dialogue", "speaks", "spoken by"},
	{"from.entity", "listens to", "heard by"},
	{"send.to.entity", "sends to", "hears from"},
	{"ask.to.entity", "asks", "asked by"},
	{"tell.to.entity", "tells the room of", "told about by"},
	{"except.entity", "leaves out", "left out by"},
	{"over.entity", "goes over", "gone over by"},
	{"move.to", "moves things to", "things moved in by"},
	{"move_to", "moves things to", "things moved in by"},
	{"conditions.entity", "checks", "checked by"},
	{"traverse_if.entity", "checks", "checked by"},
	{"works_if.entity", "checks", "checked by"},
	{"changes.entity", "changes", "changed by"},
	{"requires_item", "needs", "needed by"},
	{"topic", "talks about", "talked about by"},
	{"conditions.in", "checks what is in", "checked for by"},
	{"effect.room", "is heard in", "hears"},
	{"say.to.entity", "says something in", "hears"},
	{"spawn.start", "starts players in", "where players start"},
	{"spawn.entry", "lets players in at", "where players enter"},
}

var indexRE = regexp.MustCompile(`\[\d+\]`)

func wordsFor(path string) (string, string) {
	bare := indexRE.ReplaceAllString(path, "")
	for _, w := range refWords {
		if bare == w.path || strings.HasSuffix(bare, "."+w.path) {
			return w.verb, w.back
		}
	}
	return "refers to", "referred to by"
}

// IndexLinks builds every link of a world: references its fields make,
// the facts its moments touch, and the effects one entity has on another
// through a fact.
func IndexLinks(entities []*worldpb.Entity, dialogue map[string]*worldpb.Dialogue, facts Facts) []Link {
	byID := map[string]*worldpb.Entity{}
	for _, e := range entities {
		byID[e.GetId()] = e
	}
	l := &linker{byID: byID, seen: map[string]bool{}}
	for _, e := range entities {
		l.refs(e.GetId(), e.GetId(), "", e.ProtoReflect(), "")
		for i, ref := range e.GetBeat().GetLinks() {
			l.beatLink(e.GetId(), ref, fmt.Sprintf("beat.links[%d]", i))
		}
	}
	files := make([]string, 0, len(dialogue))
	for f := range dialogue {
		files = append(files, f)
	}
	sort.Strings(files)
	for _, f := range files {
		l.refs(fileRef(f), "", "", dialogue[f].ProtoReflect(), "")
	}
	l.facts(facts)
	l.effects(facts)
	// The fact roles come from a map; sort so the output is the same
	// every time.
	sortLinks(l.out)
	return l.out
}

type linker struct {
	byID map[string]*worldpb.Entity
	out  []Link
	seen map[string]bool
}

func (l *linker) add(k Link) {
	if k.From == "" || k.To == "" || k.From == k.To {
		return
	}
	key := k.From + "\x00" + k.To + "\x00" + k.Kind + "\x00" + k.Verb + "\x00" + k.Via
	if l.seen[key] {
		return
	}
	l.seen[key] = true
	l.out = append(l.out, k)
}

// refs walks a message for fields the schema marks (ref). Flag references
// are left to the fact index, which knows whether they set or read, except
// in a beat, which the fact index doesn't cover.
func (l *linker) refs(from, entity, component string, msg protoreflect.Message, path string) {
	msg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		p := string(fd.Name())
		if path != "" {
			p = path + "." + p
		}
		comp := component
		if comp == "" && entity != "" {
			comp = string(fd.Name())
		}
		switch {
		case fd.Kind() == protoreflect.MessageKind && fd.IsList():
			for i := range v.List().Len() {
				l.refs(from, entity, comp, v.List().Get(i).Message(), p+"["+strconv.Itoa(i)+"]")
			}
		case fd.Kind() == protoreflect.MessageKind && !fd.IsMap():
			l.refs(from, entity, comp, v.Message(), p)
		case fd.Kind() == protoreflect.StringKind:
			kind := refKind(fd)
			if kind == "" {
				return true
			}
			if fd.IsList() {
				for i := range v.List().Len() {
					l.ref(from, comp, kind, v.List().Get(i).String(), p+"["+strconv.Itoa(i)+"]")
				}
			} else {
				l.ref(from, comp, kind, v.String(), p)
			}
		}
		return true
	})
}

func refKind(fd protoreflect.FieldDescriptor) string {
	opts := fd.Options()
	if opts == nil {
		return ""
	}
	s, _ := proto.GetExtension(opts, worldpb.E_Ref).(string)
	return s
}

func (l *linker) ref(from, component, kind, value, path string) {
	if value == "" || strings.HasPrefix(value, "$") {
		return
	}
	to := value
	switch kind {
	case "flag":
		if component != "beat" {
			return
		}
		to = flagFact(value)
	case "dialogue":
		to = fileRef(value)
	default:
		if l.byID[value] == nil {
			return
		}
	}
	verb, back := wordsFor(path)
	l.add(Link{From: from, To: to, Kind: "ref", Verb: verb, Back: back, Path: path})
}

// beatLink records what a beat links to. A link to an action, handler or
// line (`bell#ring`) is to the entity or file it belongs to, here; the
// beat itself keeps the exact moment.
func (l *linker) beatLink(beat, ref, path string) {
	to, _, _ := strings.Cut(ref, "#")
	if kind, _, _ := strings.Cut(to, ":"); kind != "flag" && kind != "state" && kind != "item" && kind != "file" && l.byID[to] == nil {
		return
	}
	l.add(Link{From: beat, To: to, Kind: "ref", Verb: "happens through", Back: "part of the beat", Path: path})
}

// momentOwner is the object a moment belongs to: its entity, or its dialogue
// file for a line.
func momentOwner(m Moment) string {
	switch {
	case m.File != "":
		return fileRef(m.File)
	case m.Kind == "engine" || m.Kind == "take":
		return ""
	}
	return m.Entity
}

var factWords = map[string][2]string{
	"set":   {"sets", "set by"},
	"clear": {"clears", "cleared by"},
	"read":  {"needs", "needed by"},
	"not":   {"needs unset", "needed unset by"},
	"test":  {"checks", "checked by"},
}

func (l *linker) facts(f Facts) {
	for _, m := range f.Moments {
		from := momentOwner(m)
		for role, list := range map[string][]string{"set": m.Sets, "clear": m.Clears, "read": m.Reads, "not": m.ReadsNot, "test": m.Tests} {
			for _, fact := range list {
				w := factWords[role]
				l.add(Link{From: from, To: fact, Kind: "fact", Verb: w[0], Back: w[1], Path: m.Path})
			}
		}
	}
}

// effects joins moments through facts: an entity that sets a flag
// reveals the passage that needs it, unlocks the door that checks it,
// rewrites the text that changes with it.
func (l *linker) effects(f Facts) {
	byMoment := map[string]Moment{}
	for _, m := range f.Moments {
		byMoment[m.ID] = m
	}
	for _, fact := range f.Facts {
		for _, s := range fact.Sets {
			// A switch both sets and clears: it turns what depends on
			// the fact on and off.
			if slices.Contains(fact.Clears, s) {
				for _, r := range slices.Concat(fact.Reads, fact.ReadsNot, fact.Tests) {
					l.add(Link{From: momentOwner(byMoment[s]), To: momentOwner(byMoment[r]), Kind: "effect", Verb: "switches", Back: "switched by", Path: byMoment[s].Path, Via: fact.ID})
				}
				continue
			}
			for _, r := range fact.Reads {
				l.effect(byMoment[s], byMoment[r], fact.ID, true)
			}
			for _, r := range fact.ReadsNot {
				l.effect(byMoment[s], byMoment[r], fact.ID, false)
			}
			for _, r := range fact.Tests {
				l.steer(byMoment[s], byMoment[r], fact.ID)
			}
		}
		for _, c := range fact.Clears {
			if slices.Contains(fact.Sets, c) {
				continue
			}
			for _, r := range fact.Reads {
				l.effect(byMoment[c], byMoment[r], fact.ID, false)
			}
			for _, r := range fact.ReadsNot {
				l.effect(byMoment[c], byMoment[r], fact.ID, true)
			}
			for _, r := range fact.Tests {
				l.steer(byMoment[c], byMoment[r], fact.ID)
			}
		}
	}
}

func (l *linker) steer(by, at Moment, fact string) {
	l.add(Link{From: momentOwner(by), To: momentOwner(at), Kind: "effect", Verb: "steers", Back: "steered by", Path: by.Path, Via: fact})
}

// effect says what moment `by` does to moment `at` by changing fact: on
// says whether the change lets `at` happen or stops it.
func (l *linker) effect(by, at Moment, fact string, on bool) {
	verb, back := "enables", "enabled by"
	if !on {
		verb, back = "disables", "disabled by"
	}
	switch at.Kind {
	case "exit":
		ex := l.byID[at.Entity].GetExit()
		locked := slices.ContainsFunc(ex.GetTraverseIf(), func(c *worldpb.Condition) bool {
			return stateIf(c.GetEntity(), c.GetState()) == fact
		})
		switch {
		case locked && on:
			verb, back = "unlocks", "unlocked by"
		case locked:
			verb, back = "locks", "locked by"
		case on:
			verb, back = "reveals", "revealed by"
		default:
			verb, back = "hides", "hidden by"
		}
	case "text":
		verb, back = "rewrites", "rewritten by"
	case "name":
		if on {
			verb, back = "introduces", "introduced by"
		}
	}
	l.add(Link{From: momentOwner(by), To: momentOwner(at), Kind: "effect", Verb: verb, Back: back, Path: by.Path, Via: fact})
}

var kindOrder = map[string]int{"ref": 0, "fact": 1, "effect": 2}

func sortLinks(out []Link) {
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if kindOrder[a.Kind] != kindOrder[b.Kind] {
			return kindOrder[a.Kind] < kindOrder[b.Kind]
		}
		if a.From != b.From {
			return a.From < b.From
		}
		if a.Verb != b.Verb {
			return a.Verb < b.Verb
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.Via < b.Via
	})
}
