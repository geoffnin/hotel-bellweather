package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/bufbuild/protocompile"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/anypb"

	"hotel-bellweather/internal/core/corepb"
)

// Registry is what the component packages define: components, signals,
// verbs and systems.
type Registry struct {
	comps map[string]*component
	// paths maps the names paths use (exit, state_machine) to component
	// names.
	paths   map[string]string
	signals map[string]protoreflect.MessageDescriptor
	// systems lists each signal's systems in the order they run.
	systems map[string][]*system
	// verbs maps each word to the verbs it can be: one per component that
	// answers it, and at most one that takes text.
	verbs map[string][]*verbDef
	// verbList is every verb once, in the order packages declare them.
	verbList []*verbDef
	// synonyms maps a verb's help line (helpKey) to the other words that
	// work wherever it does.
	synonyms map[string][]string
	types    *protoregistry.Types
	// scripts are the packages' systems.ts files, in package order.
	scripts []*script
	// keys maps the names entity objects give components in scripts
	// (wetPaint) to component names.
	keys map[string]string
}

type component struct {
	name, pkg string
	desc      protoreflect.MessageDescriptor
	// many says an entity can have several of it (ComponentOptions.many).
	many bool
}

type verbDef struct {
	*corepb.Verb
	component string
}

func (r *Registry) componentName(path string) string {
	if n, ok := r.paths[path]; ok {
		return n
	}
	return path
}

// Load compiles the standard packages in std, a world's own packages in
// world/components (one with the same name as a standard package replaces
// it), and the world's entities in world/world.textproto. It checks them
// all, and returns warnings that don't stop the world loading.
func Load(std, world string, log *slog.Logger) (*Game, []string, error) {
	w, warnings, err := Compile(os.DirFS(std), os.DirFS(world))
	if err != nil {
		return nil, nil, err
	}
	g, err := w.New(log)
	return g, warnings, err
}

// World is a compiled world: its packages and its entities, checked, ready
// to start any number of games.
type World struct {
	reg *Registry
	src []byte
}

// WorldFile is the file in a world's directory that holds its entities.
const WorldFile = "world.textproto"

// Compile compiles and checks a world: the standard packages in std, the
// world's own in its components directory, and its entities.
func Compile(std, world fs.FS) (*World, []string, error) {
	var own fs.FS
	if sub, err := fs.Sub(world, "components"); err == nil {
		own = sub
	}
	reg, all, warnings, err := loadPackages(std, own)
	if err != nil {
		return nil, nil, err
	}
	chains, err := readChains(std, world)
	if err != nil {
		return nil, nil, err
	}
	if err := reg.order(all, chains); err != nil {
		return nil, nil, err
	}
	b, err := fs.ReadFile(world, WorldFile)
	if err != nil {
		return nil, nil, err
	}
	w := &World{reg: reg, src: b}
	if _, err := w.New(slog.New(slog.DiscardHandler)); err != nil {
		return nil, nil, err
	}
	return w, warnings, nil
}

// New starts a game of the world.
func (w *World) New(log *slog.Logger) (*Game, error) { return newGame(w.reg, w.src, log) }

// IsWorld reports whether dir holds a world for this kernel: one whose
// world.textproto says it is a bellweather.core.v1.World.
func IsWorld(dir string) bool {
	f, err := os.Open(filepath.Join(dir, WorldFile))
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	for _, line := range strings.Split(string(head[:n]), "\n") {
		if strings.TrimSpace(line) == "# proto-message: bellweather.core.v1.World" {
			return true
		}
	}
	return false
}

// loadPackages compiles every package in the directories; a later
// directory's package replaces an earlier one with the same name. It
// returns the systems the scripts register, in package order, for order.
func loadPackages(dirs ...fs.FS) (*Registry, []*system, []string, error) {
	where := map[string]pkgDir{} // package name -> its directory
	rank := map[string]int{}     // later directories' systems run first
	for i, dir := range dirs {
		if dir == nil {
			continue
		}
		entries, err := fs.ReadDir(dir, ".")
		if errors.Is(err, fs.ErrNotExist) && i > 0 {
			continue
		}
		if err != nil {
			return nil, nil, nil, err
		}
		for _, e := range entries {
			if e.IsDir() {
				where[e.Name()] = pkgDir{dir, e.Name(), i}
				rank[e.Name()] = -i
			}
		}
	}
	names := make([]string, 0, len(where))
	for n := range where {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if rank[names[i]] != rank[names[j]] {
			return rank[names[i]] < rank[names[j]]
		}
		return names[i] < names[j]
	})

	reg := &Registry{
		comps: map[string]*component{}, paths: map[string]string{},
		signals: map[string]protoreflect.MessageDescriptor{}, systems: map[string][]*system{},
		verbs: map[string][]*verbDef{}, types: &protoregistry.Types{},
	}
	if err := reg.compile(names, where); err != nil {
		return nil, nil, nil, err
	}
	if err := reg.checkGroupFields(); err != nil {
		return nil, nil, nil, err
	}
	if err := reg.checkAmongPaths(); err != nil {
		return nil, nil, nil, err
	}
	if err := reg.checkTableFields(); err != nil {
		return nil, nil, nil, err
	}
	pkgOf := map[string]*corepb.Package{}
	for _, n := range names {
		b, err := where[n].read("systems.textproto")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, nil, err
		}
		// The parser skips the reserved field quietly, which would drop
		// an old package's systems without a word.
		if hasOldSystems(b) {
			return nil, nil, nil, fmt.Errorf("%s/systems.textproto: systems aren't steps any more: write them in systems.ts", n)
		}
		p := &corepb.Package{}
		if err := prototext.Unmarshal(b, p); err != nil {
			return nil, nil, nil, fmt.Errorf("%s/systems.textproto: %w", n, err)
		}
		pkgOf[n] = p
	}
	for _, n := range names {
		sc, err := compileScript(where[n], n, where[n].label())
		if err != nil {
			return nil, nil, nil, err
		}
		if sc != nil {
			reg.scripts = append(reg.scripts, sc)
		}
	}
	if len(reg.scripts) > 0 {
		if err := reg.checkKeys(); err != nil {
			return nil, nil, nil, err
		}
	}
	// The scripts run in package order, so their systems come out in it.
	all, err := reg.declareScripts()
	if err != nil {
		return nil, nil, nil, err
	}
	var errs []error
	seen := map[string]bool{}
	for _, s := range all {
		key := s.pkg + "\x00" + s.on + "\x00" + s.name
		if seen[key] {
			errs = append(errs, fmt.Errorf("%s: two systems on %s are called %q", s.pkg, s.on, s.name))
		}
		seen[key] = true
	}
	for _, n := range names {
		errs = append(errs, reg.addVerbs(n, pkgOf[n])...)
	}
	// A synonym is of a declared verb, never of another synonym, so the
	// order packages declare them in doesn't matter.
	synWords := map[string]bool{}
	for _, n := range names {
		for _, s := range pkgOf[n].GetSynonyms() {
			synWords[s.GetWord()] = true
		}
	}
	for _, n := range names {
		errs = append(errs, reg.addSynonyms(n, pkgOf[n], synWords)...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, nil, err
	}
	return reg, all, nil, nil
}

// oldPackage is a message with only the reserved field `system`, of a
// message type with no fields, so text that has one, in any form, parses
// into it when everything else is discarded.
var oldPackage = func() protoreflect.MessageDescriptor {
	f, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name:    proto.String("old_package.proto"),
		Package: proto.String("bellweather.core.old"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: proto.String("Package"), Field: []*descriptorpb.FieldDescriptorProto{{
				Name: proto.String("system"), Number: proto.Int32(2), JsonName: proto.String("system"),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
				TypeName: proto.String(".bellweather.core.old.System"),
			}}},
			{Name: proto.String("System")},
		},
	}, nil)
	if err != nil {
		panic(err)
	}
	return f.Messages().ByName("Package")
}()

// hasOldSystems reports whether a systems.textproto still holds systems
// written as steps.
func hasOldSystems(b []byte) bool {
	m := dynamicpb.NewMessage(oldPackage)
	if (prototext.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, m) != nil {
		return false
	}
	return m.Get(oldPackage.Fields().ByName("system")).List().Len() > 0
}

// pkgDir is a package's directory in the file system it was found in.
type pkgDir struct {
	fsys fs.FS
	dir  string
	// n is which of the directories it is in: 0 for the standard
	// packages, 1 for a world's own.
	n int
}

// label is how errors name a package's directory.
func (d pkgDir) label() string {
	if d.n == 0 {
		return "std"
	}
	return "components"
}

func (d pkgDir) read(file string) ([]byte, error) { return fs.ReadFile(d.fsys, path.Join(d.dir, file)) }

// compile compiles every package's schema.proto and records its
// components and signals.
func (r *Registry) compile(names []string, where map[string]pkgDir) error {
	options := corepb.File_bellweather_core_v1_options_proto
	c := protocompile.Compiler{
		// Source info keeps the comments, which the TypeScript declarations carry.
		SourceInfoMode: protocompile.SourceInfoStandard,
		Resolver: protocompile.WithStandardImports(protocompile.CompositeResolver{
			protocompile.ResolverFunc(func(path string) (protocompile.SearchResult, error) {
				if path == options.Path() {
					return protocompile.SearchResult{Desc: options}, nil
				}
				return protocompile.SearchResult{}, protoregistry.NotFound
			}),
			&protocompile.SourceResolver{Accessor: func(name string) (io.ReadCloser, error) {
				pkg, file, _ := strings.Cut(name, "/")
				d, ok := where[pkg]
				if !ok || file != "schema.proto" {
					return nil, fs.ErrNotExist
				}
				return d.fsys.Open(path.Join(d.dir, file))
			}},
		}),
	}
	files := make([]string, len(names))
	for i, n := range names {
		files[i] = n + "/schema.proto"
	}
	compiled, err := c.Compile(context.Background(), files...)
	if err != nil {
		return err
	}
	for i, f := range compiled {
		if err := r.addMessages(names[i], f.Messages()); err != nil {
			return err
		}
	}
	return r.addMessages("", corepb.File_bellweather_core_v1_signals_proto.Messages())
}

func (r *Registry) addMessages(pkg string, msgs protoreflect.MessageDescriptors) error {
	for i := range msgs.Len() {
		md := msgs.Get(i)
		name := string(md.Name())
		isComponent, isSignal := messageOption(md, corepb.E_Component), messageOption(md, corepb.E_Signal)
		if isComponent && isSignal {
			return fmt.Errorf("%s is marked both a component and a signal: make it one or the other", name)
		}
		if isComponent {
			if old := r.comps[name]; old != nil {
				return fmt.Errorf("component %s is in both %s and %s", name, old.pkg, pkg)
			}
			r.comps[name] = &component{name: name, pkg: pkg, desc: md, many: componentOptions(md).GetMany()}
			r.paths[snake(name)] = name
			if err := r.types.RegisterMessage(dynamicpb.NewMessageType(md)); err != nil {
				return err
			}
		}
		if !isComponent {
			// Any message can be a table's row, so an Any must find it.
			if err := r.types.RegisterMessage(dynamicpb.NewMessageType(md)); err != nil {
				return err
			}
		}
		if err := r.addNested(md.Messages()); err != nil {
			return err
		}
		if isSignal {
			for _, reserved := range []protoreflect.Name{"self", "from", "by"} {
				if md.Fields().ByName(reserved) != nil {
					return fmt.Errorf("signal %s: an argument can't be called %s", name, reserved)
				}
			}
			if _, dup := r.signals[snake(name)]; dup {
				return fmt.Errorf("signal %s is declared twice (in %s)", snake(name), pkg)
			}
			r.signals[snake(name)] = md
		}
	}
	return nil
}

// addNested registers the messages declared inside a message, at every
// depth, so a nested one can be a table's row too.
func (r *Registry) addNested(msgs protoreflect.MessageDescriptors) error {
	for i := range msgs.Len() {
		md := msgs.Get(i)
		if md.IsMapEntry() {
			continue
		}
		if err := r.types.RegisterMessage(dynamicpb.NewMessageType(md)); err != nil {
			return err
		}
		if err := r.addNested(md.Messages()); err != nil {
			return err
		}
	}
	return nil
}

// messageOption reports whether a message carries one of the kernel's
// annotations. Options compiled at run time are re-read through the
// generated registry so the extension is known.
func messageOption(md protoreflect.MessageDescriptor, ext protoreflect.ExtensionType) bool {
	b, err := proto.Marshal(md.Options())
	if err != nil {
		return false
	}
	opts := &descriptorpb.MessageOptions{}
	if (proto.UnmarshalOptions{Resolver: protoregistry.GlobalTypes}).Unmarshal(b, opts) != nil {
		return false
	}
	return proto.HasExtension(opts, ext)
}

// componentOptions is a component message's ComponentOptions.
func componentOptions(md protoreflect.MessageDescriptor) *corepb.ComponentOptions {
	b, err := proto.Marshal(md.Options())
	if err != nil {
		return nil
	}
	opts := &descriptorpb.MessageOptions{}
	if (proto.UnmarshalOptions{Resolver: protoregistry.GlobalTypes}).Unmarshal(b, opts) != nil {
		return nil
	}
	o, _ := proto.GetExtension(opts, corepb.E_Component).(*corepb.ComponentOptions)
	return o
}

// entityNeeds says whether a field names an entity, and which components
// that entity must have. A field naming a table names an entity with a
// Table.
func entityNeeds(fd protoreflect.FieldDescriptor) ([]string, bool) {
	if tableOption(fd) != nil {
		return []string{cTable}, true
	}
	b, err := proto.Marshal(fd.Options())
	if err != nil {
		return nil, false
	}
	opts := &descriptorpb.FieldOptions{}
	if (proto.UnmarshalOptions{Resolver: protoregistry.GlobalTypes}).Unmarshal(b, opts) != nil {
		return nil, false
	}
	if !proto.HasExtension(opts, corepb.E_Entity) {
		return nil, false
	}
	return proto.GetExtension(opts, corepb.E_Entity).(*corepb.EntityOptions).GetNeeds(), true
}

func (r *Registry) addVerbs(pkg string, p *corepb.Package) []error {
	var errs []error
	for _, v := range p.GetVerbs() {
		d := &verbDef{Verb: v, component: v.GetComponent()}
		r.verbList = append(r.verbList, d)
		fail := func(f string, a ...any) {
			errs = append(errs, fmt.Errorf("%s: verb %q: %s", pkg, v.GetVerb(), fmt.Sprintf(f, a...)))
		}
		if v.GetMeans() == "" {
			if r.signals[v.GetSignal()] == nil {
				fail("no signal %q", v.GetSignal())
			}
			if d.component == "" {
				var mine []string
				for _, c := range r.comps {
					if c.pkg == pkg {
						mine = append(mine, c.name)
					}
				}
				if len(mine) != 1 {
					fail("say which component answers it")
				} else {
					d.component = mine[0]
				}
			} else if r.comps[d.component] == nil {
				fail("no component %q", d.component)
			}
		}
		if to := v.GetTo(); to != "" && (!v.GetText() || r.comps[to] == nil) {
			fail("to %q: give it only with text, naming a component", to)
		}
		for _, w := range append([]string{v.GetVerb()}, v.GetAliases()...) {
			// A word can name several verbs, each answered by its own
			// component, and at most one of them taking text: "press" a
			// button, or "press clerk about the key".
			for _, old := range r.verbs[w] {
				if old.GetMeans() != "" || v.GetMeans() != "" || old.component == d.component && old.GetText() == v.GetText() || old.GetText() && v.GetText() {
					fail("%q is already a verb", w)
				}
			}
			r.verbs[w] = append(r.verbs[w], d)
		}
	}
	return errs
}

// addSynonyms makes each synonym's word answer, for every component that
// answers its verb, as that verb does. It runs once every package's verbs
// are in, so a world's own "use" answers "press" too.
func (r *Registry) addSynonyms(pkg string, p *corepb.Package, synWords map[string]bool) []error {
	var errs []error
	for _, s := range p.GetSynonyms() {
		w, verb := s.GetWord(), s.GetVerb()
		fail := func(f string, a ...any) {
			errs = append(errs, fmt.Errorf("%s: synonym %q: %s", pkg, w, fmt.Sprintf(f, a...)))
		}
		defs := r.verbs[verb]
		switch {
		case w == "" || verb == "" || w == verb:
			fail("give a word and another verb")
			continue
		case synWords[verb]:
			fail("%q is a synonym itself: name the verb it stands for", verb)
			continue
		case len(defs) == 0:
			fail("no verb %q", verb)
			continue
		case slices.ContainsFunc(slices.Concat(defs, r.verbs[w]), func(d *verbDef) bool { return d.GetMeans() != "" }):
			fail("%q or %q stands for a whole command", w, verb)
			continue
		}
		if r.synonyms == nil {
			r.synonyms = map[string][]string{}
		}
		for _, d := range defs {
			// Help lists it on the line of the verb itself, even when the
			// synonym names one of the verb's aliases: "press" with
			// "use <something>", never with "press <words>".
			if key := helpKey(d.Verb); !slices.Contains(r.synonyms[key], w) {
				r.synonyms[key] = append(r.synonyms[key], w)
			}
			own := slices.ContainsFunc(r.verbs[w], func(o *verbDef) bool {
				return o.component == d.component && o.GetText() == d.GetText() || o.GetText() && d.GetText()
			})
			if !own {
				r.verbs[w] = append(r.verbs[w], d)
			}
		}
	}
	return errs
}

// ChainsFile is the file that orders the systems on each signal: the
// standard one beside the standard packages, and a world's own beside its
// world.textproto. See proto/bellweather/core/v1/chains.proto.
const ChainsFile = "chains.textproto"

// chain is one signal's chain, and the file that gave it.
type chain struct {
	systems []string
	file    string
}

// readChains reads the standard chains and the world's; a world's chain
// for a signal replaces the standard one.
func readChains(std, world fs.FS) (map[string]chain, error) {
	out := map[string]chain{}
	for _, src := range []struct {
		dir   fs.FS
		label string
	}{{std, "std/" + ChainsFile}, {world, ChainsFile}} {
		if src.dir == nil {
			continue
		}
		b, err := fs.ReadFile(src.dir, ChainsFile)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		c := &corepb.Chains{}
		if err := prototext.Unmarshal(b, c); err != nil {
			return nil, fmt.Errorf("%s: %w", src.label, err)
		}
		seen := map[string]bool{}
		for _, ch := range c.GetChains() {
			if seen[ch.GetOn()] {
				return nil, fmt.Errorf("%s: two chains for %s", src.label, ch.GetOn())
			}
			seen[ch.GetOn()] = true
			out[ch.GetOn()] = chain{ch.GetSystems(), src.label}
		}
	}
	return out, nil
}

// order sorts each signal's systems: world packages first, then the
// standard ones, each in file order, except that the systems in the
// signal's chain run as one block, in the chain's order, where the first
// of them would have run.
func (r *Registry) order(all []*system, chains map[string]chain) error {
	bySignal := map[string][]*system{}
	for _, s := range all {
		bySignal[s.on] = append(bySignal[s.on], s)
	}
	for sig, ch := range chains {
		if r.signals[sig] == nil {
			return fmt.Errorf("%s: no signal %q", ch.file, sig)
		}
		// A chain on a signal no system is on still has its names checked.
		if _, ok := bySignal[sig]; !ok {
			bySignal[sig] = nil
		}
	}
	var errs []error
	for sig, list := range bySignal {
		ch := chains[sig]
		named := map[string]*system{}
		twice := map[string]bool{}
		for _, s := range list {
			twice[s.name] = named[s.name] != nil
			named[s.name] = s
		}
		var block []*system
		in := map[*system]bool{}
		for _, n := range ch.systems {
			s := named[n]
			switch {
			case s == nil:
				errs = append(errs, fmt.Errorf("%s: the chain for %s names %q, which isn't a system on %s", ch.file, sig, n, sig))
				continue
			case twice[n]:
				errs = append(errs, fmt.Errorf("%s: the chain for %s names %q, but two packages have a system by that name on %s", ch.file, sig, n, sig))
				continue
			case in[s]:
				errs = append(errs, fmt.Errorf("%s: the chain for %s names %q twice", ch.file, sig, n))
				continue
			}
			in[s] = true
			block = append(block, s)
		}
		var sorted []*system
		for _, s := range list {
			switch {
			case !in[s]:
				if s.chain {
					errs = append(errs, fmt.Errorf("%s: system %q takes next, so it needs a place in the chain for %s in %s", s.file, s.name, sig, ChainsFile))
				}
				sorted = append(sorted, s)
			case block != nil:
				sorted = append(sorted, block...)
				block = nil
			}
		}
		r.systems[sig] = sorted
	}
	return errors.Join(errs...)
}

// newGame makes a game from a world's entities.
func newGame(reg *Registry, src []byte, log *slog.Logger) (*Game, error) {
	if log == nil {
		log = slog.Default()
	}
	w := &corepb.World{}
	if err := (prototext.UnmarshalOptions{Resolver: reg.types}).Unmarshal(src, w); err != nil {
		return nil, fmt.Errorf("world.textproto: %w", err)
	}
	g := &Game{
		reg: reg, log: log, comps: map[Entity]map[string][]*dynamicpb.Message{}, seq: map[Entity]int{},
		byComp: map[string]map[Entity]struct{}{}, timerGen: map[*dynamicpb.Message]int{},
	}
	var errs []error
	fail := func(e string, f string, a ...any) { errs = append(errs, fmt.Errorf("%s: %s", e, fmt.Sprintf(f, a...))) }
	for _, ent := range w.GetEntity() {
		id := ent.GetId()
		if id == "" || strings.ContainsAny(id, "$. ") {
			fail(id, "an entity needs an id without spaces, dots or $")
			continue
		}
		if g.Exists(id) {
			fail(id, "two entities have this id")
			continue
		}
		g.newEntity(id)
		for _, a := range ent.GetComponent() {
			dm, err := reg.unpack(a)
			if err != nil {
				fail(id, "%v", err)
				continue
			}
			typ := string(dm.Descriptor().Name())
			if g.Has(id, typ) && !reg.comps[typ].many {
				fail(id, "it has two %s components, and %s isn't marked many", typ, typ)
				continue
			}
			g.put(id, dm)
		}
	}
	// Place things in file order, filling each holder's contents.
	for _, ent := range w.GetEntity() {
		id := ent.GetId()
		if g.Has(id, cNames) && g.raw(id, cNames, "name") == "" {
			fail(id, "Names needs a name: it is what messages call it")
		}
		if g.Has(id, cPortable) && !g.Has(id, cNames) {
			fail(id, "Portable things need Names, or nobody could take them or see them carried")
		}
		if g.Has(id, cLocation) && g.Has(id, cInventory) {
			fail(id, "an entity is a Location or an Inventory, not both")
		}
		for _, c := range []string{cLocation, cInventory} {
			if len(strs(g.raw(id, c, "contents"))) > 0 {
				fail(id, "%s.contents is worked out from Placed: leave it out", c)
			}
		}
	}
	for _, ent := range w.GetEntity() {
		id := ent.GetId()
		in, _ := g.raw(id, cPlaced, "in").(string)
		if in == "" {
			continue
		}
		if err := g.canHold(in, id); err != nil {
			fail(id, "placed in %s: %v", in, err)
			continue
		}
		m := g.holderMsg(in)
		m.Mutable(m.Descriptor().Fields().ByName("contents")).List().Append(protoreflect.ValueOfString(id))
	}
	joined, named := map[string]bool{}, map[string][]string{}
	for _, ent := range w.GetEntity() {
		for name, l := range g.comps[ent.GetId()] {
			for _, m := range l {
				errs = append(errs, g.checkEntityFields(ent.GetId(), m)...)
				errs = append(errs, checkAmong(fmt.Sprintf("%s: %s", ent.GetId(), name), m, m)...)
				errs = append(errs, g.groupNames(ent.GetId(), m, joined, named)...)
				if name == cTable {
					errs = append(errs, g.checkTable(ent.GetId(), m)...)
				}
			}
		}
		errs = append(errs, g.checkLooks(ent.GetId())...)
	}
	for _, group := range slices.Sorted(maps.Keys(named)) {
		if !joined[group] {
			for _, where := range named[group] {
				errs = append(errs, fmt.Errorf("%s: no entity is in the group %q", where, group))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	g.seedRNG()
	if err := g.newGameScripts(); err != nil {
		return nil, err
	}
	for _, e := range g.With(cTimer) {
		for _, m := range g.comps[e][cTimer] {
			g.startTimer(e, m)
		}
	}
	return g, nil
}

// unpack reads a component from an Any: a component in world.textproto,
// or one that a component's field holds, such as a state's data.
func (r *Registry) unpack(a *anypb.Any) (*dynamicpb.Message, error) {
	m, err := anypb.UnmarshalNew(a, proto.UnmarshalOptions{Resolver: r.types})
	if err != nil {
		return nil, err
	}
	dm, ok := m.(*dynamicpb.Message)
	if !ok || !r.isComponent(dm.Descriptor()) {
		return nil, fmt.Errorf("%s isn't a component", a.GetTypeUrl())
	}
	return dm, nil
}

// checkEntityFields checks that a component's entity fields name entities
// with the components they need, and that its references are good paths.
// Messages inside a component, such as Mappable's looks, are checked too.
func (g *Game) checkEntityFields(id Entity, m protoreflect.Message) []error {
	var errs []error
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if fd.Kind() == protoreflect.MessageKind && !fd.IsMap() {
			for _, v := range list(g.rawMsg(m, string(fd.Name()))) {
				sub, ok := v.(protoreflect.Message)
				if !ok || !sub.IsValid() {
					continue
				}
				if isAny(sub.Descriptor()) {
					// A field of Any holds components, such as a state's
					// data, or a table's rows: check them as what they are.
					c, err := g.reg.unpackMessage(anyOf(sub))
					if err != nil {
						errs = append(errs, fmt.Errorf("%s: %s.%s: %w", id, m.Descriptor().Name(), fd.Name(), err))
						continue
					}
					sub = c
					where := fmt.Sprintf("%s: %s.%s", id, m.Descriptor().Name(), fd.Name())
					switch {
					case g.reg.isComponent(c.Descriptor()):
						errs = append(errs, checkAmong(where, c, c)...)
						if g.reg.isTable(c.Descriptor()) {
							errs = append(errs, g.checkTable(id, c)...)
						}
					case !g.reg.isTable(m.Descriptor()):
						// Only a table's rows may be other messages.
						errs = append(errs, fmt.Errorf("%s: %s isn't a component", where, c.Descriptor().FullName()))
						continue
					}
				}
				errs = append(errs, g.checkEntityFields(id, sub)...)
			}
			continue
		}
		if fd.Kind() != protoreflect.StringKind {
			continue
		}
		needs, isEntity := entityNeeds(fd)
		for _, s := range strs(anyList(g.rawMsg(m, string(fd.Name())))) {
			where := fmt.Sprintf("%s: %s.%s", id, m.Descriptor().Name(), fd.Name())
			if isPath(s) {
				if err := g.reg.checkPath(s, map[string]bool{"self": true}); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", where, err))
				}
				continue
			}
			if !isEntity {
				continue
			}
			if !g.Exists(s) {
				errs = append(errs, fmt.Errorf("%s: no entity %q", where, s))
				continue
			}
			for _, c := range needs {
				if !g.Has(s, c) {
					errs = append(errs, fmt.Errorf("%s: %s needs %s", where, s, c))
				}
			}
			if o := tableOption(fd); o != nil && g.Has(s, cTable) {
				if _, err := g.table(s, o); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", where, err))
				}
			}
		}
	}
	return errs
}

func anyList(v any) any {
	if l, ok := v.([]any); ok {
		return l
	}
	return []any{v}
}
