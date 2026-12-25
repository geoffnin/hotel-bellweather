package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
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
	reg, warnings, err := loadPackages(std, own)
	if err != nil {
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
// directory's package replaces an earlier one with the same name.
func loadPackages(dirs ...fs.FS) (*Registry, []string, error) {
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
			return nil, nil, err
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
		return nil, nil, err
	}
	pkgOf := map[string]*corepb.Package{}
	for _, n := range names {
		b, err := where[n].read("systems.textproto")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		// The parser skips the reserved field quietly, which would drop
		// an old package's systems without a word.
		if hasOldSystems(b) {
			return nil, nil, fmt.Errorf("%s/systems.textproto: systems aren't steps any more: write them in systems.ts", n)
		}
		p := &corepb.Package{}
		if err := prototext.Unmarshal(b, p); err != nil {
			return nil, nil, fmt.Errorf("%s/systems.textproto: %w", n, err)
		}
		pkgOf[n] = p
	}
	for _, n := range names {
		sc, err := compileScript(where[n], n, where[n].label())
		if err != nil {
			return nil, nil, err
		}
		if sc != nil {
			reg.scripts = append(reg.scripts, sc)
		}
	}
	if len(reg.scripts) > 0 {
		if err := reg.checkKeys(); err != nil {
			return nil, nil, err
		}
	}
	// The scripts run in package order, so their systems come out in it.
	all, err := reg.declareScripts()
	if err != nil {
		return nil, nil, err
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
	if err := errors.Join(errs...); err != nil {
		return nil, nil, err
	}
	return reg, nil, reg.order(all)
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
			r.comps[name] = &component{name: name, pkg: pkg, desc: md}
			r.paths[snake(name)] = name
			if err := r.types.RegisterMessage(dynamicpb.NewMessageType(md)); err != nil {
				return err
			}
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

// entityNeeds says whether a field names an entity, and which components
// that entity must have.
func entityNeeds(fd protoreflect.FieldDescriptor) ([]string, bool) {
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

// order sorts each signal's systems: world packages first, then the
// standard ones, each in file order, then moved to honour before and
// after.
func (r *Registry) order(all []*system) error {
	bySignal := map[string][]*system{}
	for _, s := range all {
		bySignal[s.on] = append(bySignal[s.on], s)
	}
	for sig, list := range bySignal {
		named := map[string]*system{}
		for _, s := range list {
			named[s.name] = s
		}
		after := map[*system][]*system{} // s must run after these
		for _, s := range list {
			for _, n := range s.before {
				if o := named[n]; o != nil {
					after[o] = append(after[o], s)
				} else {
					return fmt.Errorf("system %s: no system %q on %s to run before", s.name, n, sig)
				}
			}
			for _, n := range s.after {
				if o := named[n]; o != nil {
					after[s] = append(after[s], o)
				} else {
					return fmt.Errorf("system %s: no system %q on %s to run after", s.name, n, sig)
				}
			}
		}
		var sorted []*system
		state := map[*system]int{}
		var visit func(s *system) error
		visit = func(s *system) error {
			switch state[s] {
			case 1:
				return fmt.Errorf("systems on %s: before and after form a loop at %s", sig, s.name)
			case 2:
				return nil
			}
			state[s] = 1
			for _, o := range after[s] {
				if err := visit(o); err != nil {
					return err
				}
			}
			state[s] = 2
			sorted = append(sorted, s)
			return nil
		}
		for _, s := range list {
			if err := visit(s); err != nil {
				return err
			}
		}
		if err := checkChains(sig, sorted, after); err != nil {
			return err
		}
		r.systems[sig] = sorted
	}
	return nil
}

// checkChains makes sure that any two systems on a signal that take next
// have an order between them, through before and after: which one wraps
// the other is the author's choice, not an accident of file order.
// sorted is the signal's systems in order; after lists, for each, the
// systems it must run after.
func checkChains(sig string, sorted []*system, after map[*system][]*system) error {
	// earlier[s] is every system that must run before s.
	earlier := map[*system]map[*system]bool{}
	for _, s := range sorted {
		set := map[*system]bool{}
		for _, o := range after[s] {
			set[o] = true
			for p := range earlier[o] {
				set[p] = true
			}
		}
		earlier[s] = set
	}
	for i, a := range sorted {
		for _, b := range sorted[i+1:] {
			if a.chain && b.chain && !earlier[b][a] {
				return fmt.Errorf("systems on %s: %q (%s) and %q (%s) both take next, and nothing says which runs first: give one of them before or after the other",
					sig, a.name, a.file, b.name, b.file)
			}
		}
	}
	return nil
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
		reg: reg, log: log, comps: map[Entity]map[string]*dynamicpb.Message{}, seq: map[Entity]int{},
		byComp: map[string]map[Entity]struct{}{}, timerGen: map[Entity]int{},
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
			m, err := anypb.UnmarshalNew(a, proto.UnmarshalOptions{Resolver: reg.types})
			if err != nil {
				fail(id, "%v", err)
				continue
			}
			dm, ok := m.(*dynamicpb.Message)
			if !ok || reg.comps[string(dm.Descriptor().Name())] == nil {
				fail(id, "%s isn't a component", a.GetTypeUrl())
				continue
			}
			if g.Has(id, string(dm.Descriptor().Name())) {
				fail(id, "it has two %s components", dm.Descriptor().Name())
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
	for _, ent := range w.GetEntity() {
		for _, m := range g.comps[ent.GetId()] {
			errs = append(errs, g.checkEntityFields(ent.GetId(), m)...)
		}
		errs = append(errs, g.checkLooks(ent.GetId())...)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	if err := g.newGameScripts(); err != nil {
		return nil, err
	}
	for _, e := range g.With(cTimer) {
		g.startTimer(e)
	}
	return g, nil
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
				if sub, ok := v.(protoreflect.Message); ok && sub.IsValid() {
					errs = append(errs, g.checkEntityFields(id, sub)...)
				}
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
