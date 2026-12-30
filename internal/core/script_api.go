package core

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/dop251/goja"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"hotel-bellweather/components"
)

// The "bellweather", "bellweather/components" and "bellweather/rng"
// modules that scripts import. Their types are in
// components/bellweather.d.ts and the declarations TypeScript generates
// for each world.

// entityMembers are the names an entity object answers besides its
// components. No component's key may be one of them.
var entityMembers = []string{"id", "name", "holder", "here", "contents", "has", "getComponent", "getComponents", "attach", "add", "detach", "moveTo", "isIn", "toString"}

// install sets up the globals: require for the modules, and no clock or
// Math.random, so a game depends only on its world, its seed and its
// commands. Random numbers come from the game's own generator, through
// bellweather/rng.
func (rt *scriptRuntime) install() {
	vm := rt.vm
	stop := vm.NewObject()
	_ = stop.Set("toString", func() string { return "stop" })
	rt.stopValue = stop

	api := vm.NewObject()
	comps := vm.NewObject()
	_ = api.Set("stop", stop)
	_ = api.Set("system", rt.system)
	tell := vm.ToValue(rt.tellOne).(*goja.Object)
	_ = tell.Set("here", rt.tellHere)
	_ = tell.Set("heard", rt.tellHeard)
	_ = api.Set("tell", tell)
	_ = api.Set("play", rt.play)
	_ = api.Set("raise", rt.raise)
	_ = api.Set("query", rt.query)
	_ = api.Set("wait", rt.wait)
	_ = api.Set("component", func(name string) goja.Value {
		if rt.reg.comps[name] == nil {
			return goja.Null()
		}
		return comps.Get(name)
	})
	_ = api.Set("entity", func(id string) goja.Value {
		if id == "" || !rt.game().Exists(id) {
			return goja.Null()
		}
		return rt.entity(id)
	})
	_ = api.Set("now", func() int64 { return rt.game().now })
	_ = api.Set("unpack", rt.unpack)
	_ = api.Set("reach", func(player goja.Value) goja.Value {
		var out []any
		for _, e := range rt.game().reach(rt.entityID(player)) {
			out = append(out, rt.entity(e))
		}
		return rt.vm.NewArray(out...)
	})
	_ = api.Set("named", func(e goja.Value, phrase string) bool {
		return rt.game().named(rt.entityID(e), object(phrase))
	})
	_ = api.Set("adjacentTo", func(room goja.Value) goja.Value {
		var out []any
		for _, e := range rt.game().AdjacentTo(rt.entityID(room)) {
			out = append(out, rt.entity(e))
		}
		return rt.vm.NewArray(out...)
	})

	for name := range rt.reg.comps {
		h := vm.NewObject()
		_ = h.Set("kind", "component")
		_ = h.Set("name", name)
		_ = h.Set("key", componentKey(name))
		_ = comps.Set(name, h)
	}
	for snakeName, md := range rt.reg.signals {
		h := vm.NewObject()
		_ = h.Set("kind", "signal")
		_ = h.Set("name", snakeName)
		_ = comps.Set(string(md.Name()), h)
	}
	modules := map[string]*goja.Object{"bellweather": api, "bellweather/components": comps, "bellweather/rng": rt.rngModule()}
	_ = vm.Set("require", func(name string) *goja.Object {
		if m := modules[name]; m != nil {
			return m
		}
		panic(vm.NewGoError(fmt.Errorf("no module %q: scripts can import bellweather, bellweather/components and bellweather/rng", name)))
	})

	// A system that throws after a wait rejects the promise its async
	// function returned, which nothing handles: log it as the failure it is.
	vm.SetPromiseRejectionTracker(func(p *goja.Promise, op goja.PromiseRejectionOperation) {
		if op != goja.PromiseRejectionReject || rt.g == nil || rt.cur == nil {
			return
		}
		c := rt.cur
		rt.g.log.Error("system failed, run ended", "system", c.sys.name, "signal", c.sig.Name, "self", c.self, "err", rejection(p.Result()))
		rt.g.record(Trace{Kind: TraceProblem, System: c.sys.name, Package: c.sys.pkg, Signal: c.sig.Name, Entity: c.self, Text: rejection(p.Result())})
	})

	// A chain system's function runs inside try/finally, so ended is
	// called as soon as its synchronous part returns: at its first await
	// too, before the engine runs any of the promise's continuation.
	wrap, err := vm.RunString(`(fn => (self, e, next, ended) => { try { return fn(self, e, next) } finally { ended() } })`)
	if err != nil {
		panic(err)
	}
	rt.chainCall, _ = goja.AssertFunction(wrap)

	_ = vm.GlobalObject().Delete("Date")
	math := vm.Get("Math").ToObject(vm)
	_ = math.Set("random", func() { panic(vm.NewGoError(errors.New("no Math.random: a game must play the same way every time"))) })
}

// componentKey is the name a component has on an entity object:
// WetPaint is wetPaint.
func componentKey(name string) string {
	r := []rune(name)
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// throw ends the script call with an error.
func (rt *scriptRuntime) throw(f string, a ...any) {
	panic(rt.vm.NewGoError(fmt.Errorf(f, a...)))
}

// game is the game the current call is for; scripts read and change the
// world only inside a system.
func (rt *scriptRuntime) game() *Game {
	if rt.g == nil || rt.cur == nil {
		rt.throw("scripts read and change the world only inside a system")
	}
	return rt.g
}

func (rt *scriptRuntime) check(err error) {
	if err != nil {
		panic(rt.vm.NewGoError(err))
	}
}

// system(name, options, fn) registers a system.
func (rt *scriptRuntime) system(call goja.FunctionCall) goja.Value {
	if rt.loading == nil {
		rt.throw("system() works only while the world loads, at the top of systems.ts")
	}
	name := call.Argument(0).String()
	opts, ok := call.Argument(1).(*goja.Object)
	if !ok {
		rt.throw("system %q: give its options", name)
	}
	fn, ok := goja.AssertFunction(call.Argument(2))
	if !ok {
		rt.throw("system %q: give its function", name)
	}
	s, where, err := rt.declared(name, opts)
	if err != nil {
		rt.throw("system %q: %v", name, err)
	}
	// A function with a third parameter takes next. It is called through
	// chainCall, which tells next when its synchronous part has returned.
	s.chain = call.Argument(2).(*goja.Object).Get("length").ToInteger() >= 3
	if s.chain {
		wrapped, err := rt.chainCall(goja.Undefined(), call.Argument(2))
		rt.check(err)
		fn, _ = goja.AssertFunction(wrapped)
	}
	rt.check(rt.register(s, fn, where))
	return goja.Undefined()
}

// tellOne(to, text, options) tells one player.
func (rt *scriptRuntime) tellOne(call goja.FunctionCall) goja.Value {
	g := rt.game()
	var players []Entity
	if e := rt.entityID(call.Argument(0)); g.Has(e, cPlayer) {
		players = []Entity{e}
	}
	rt.deliver(players, call.Argument(1), call.Argument(2))
	return goja.Undefined()
}

// play(to, sound, options) gives one player a sound cue.
func (rt *scriptRuntime) play(call goja.FunctionCall) goja.Value {
	g := rt.game()
	e := rt.entityID(call.Argument(0))
	c := Cue{Sound: call.Argument(1).String()}
	if c.Sound == "" {
		rt.throw("play: name a sound")
	}
	if o, ok := call.Argument(2).(*goja.Object); ok {
		if v := o.Get("volumeDb"); present(v) {
			c.VolumeDB = v.ToFloat()
		}
		if v := o.Get("loop"); present(v) {
			c.Loop = v.ToBoolean()
		}
		if v := o.Get("stop"); present(v) {
			c.Stop = v.ToBoolean()
		}
	}
	if g.Has(e, cPlayer) {
		g.cue(e, c)
	}
	return goja.Undefined()
}

// tellHere(at, text, options) tells the players in at's room.
func (rt *scriptRuntime) tellHere(call goja.FunctionCall) goja.Value {
	g := rt.game()
	players := g.playersIn(map[Entity]bool{g.roomOf(rt.entityID(call.Argument(0))): true})
	rt.deliver(players, call.Argument(1), call.Argument(2))
	return goja.Undefined()
}

// tellHeard(at, within, text, options) tells the players up to within
// rooms from at's room.
func (rt *scriptRuntime) tellHeard(call goja.FunctionCall) goja.Value {
	g := rt.game()
	players := g.playersIn(g.within(g.roomOf(rt.entityID(call.Argument(0))), int(call.Argument(1).ToInteger())))
	rt.deliver(players, call.Argument(2), call.Argument(3))
	return goja.Undefined()
}

func (rt *scriptRuntime) deliver(players []Entity, what goja.Value, options goja.Value) {
	// The text is a string, or runs: [{text, style}], joined for the text.
	text := what.String()
	var runs []Run
	if o, ok := what.(*goja.Object); ok && o.ClassName() == "Array" {
		var b strings.Builder
		for _, k := range o.Keys() {
			r, ok := o.Get(k).(*goja.Object)
			if !ok {
				rt.throw("tell: a run is {text, style}")
			}
			run := Run{Text: r.Get("text").String()}
			if v := r.Get("style"); present(v) {
				run.Style = v.String()
			}
			if b.Len() == 0 && run.Text != "" {
				run.Text = capitalize(run.Text)
			}
			b.WriteString(run.Text)
			runs = append(runs, run)
		}
		text = b.String()
	}
	var stream, style string
	except := map[Entity]bool{}
	if o, ok := options.(*goja.Object); ok {
		if v := o.Get("stream"); present(v) {
			stream = v.String()
			if stream != "command" && stream != "world" {
				rt.throw("tell: stream is \"command\" or \"world\", not %q", stream)
			}
		}
		if v := o.Get("style"); present(v) {
			style = v.String()
		}
		if v := o.Get("except"); present(v) {
			for _, e := range rt.entityList(v) {
				except[e] = true
			}
		}
	}
	var to []Entity
	for _, p := range players {
		if !except[p] {
			to = append(to, p)
		}
	}
	rt.game().deliver(rt.cur.sig, to, capitalize(text), stream, style, runs)
}

// wait(ms) pauses an async system: it gives a promise that resolves when
// the game's clock has moved on ms.
func (rt *scriptRuntime) wait(call goja.FunctionCall) goja.Value {
	g := rt.game()
	ms := call.Argument(0).ToInteger()
	p, resolve, _ := rt.vm.NewPromise()
	g.later(&timer{at: g.now + max(ms, 0), wait: &waiting{resolve: resolve, call: *rt.cur}})
	return rt.vm.ToValue(p)
}

// rejection is what a rejected promise holds, with its stack if it is an
// error.
func rejection(v goja.Value) string {
	if o, ok := v.(*goja.Object); ok {
		if st := o.Get("stack"); present(st) {
			return st.String()
		}
	}
	if v == nil {
		return "undefined"
	}
	return v.String()
}

// raise(signal, at, args) raises a signal at an entity.
func (rt *scriptRuntime) raise(call goja.FunctionCall) goja.Value {
	g := rt.game()
	name, ok := handle(call.Argument(0), "signal")
	if !ok {
		rt.throw("raise: give a signal from bellweather/components")
	}
	at := rt.entityID(call.Argument(1))
	if !g.Exists(at) {
		rt.throw("raise %s: no entity to raise it at", name)
	}
	md := rt.reg.signals[name]
	args := map[string]any{}
	if o, ok := call.Argument(2).(*goja.Object); ok {
		for _, k := range o.Keys() {
			fd := md.Fields().ByJSONName(k)
			if fd == nil {
				rt.throw("raise %s: it has no argument %q", name, k)
			}
			args[string(fd.Name())] = rt.toGo(fd, o.Get(k))
		}
	}
	g.raise(rt.cur.sig, name, at, args)
	return goja.Undefined()
}

// query(...components) iterates over every entity with all of them, in
// the order they were made.
func (rt *scriptRuntime) query(call goja.FunctionCall) goja.Value {
	g := rt.game()
	var names []string
	for _, a := range call.Arguments {
		name, ok := handle(a, "component")
		if !ok {
			rt.throw("query: give components from bellweather/components")
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		rt.throw("query: give at least one component")
	}
	var items []any
	for _, e := range g.With(names...) {
		items = append(items, rt.entity(e))
	}
	arr := rt.vm.NewArray(items...)
	values, _ := goja.AssertFunction(arr.Get("values"))
	it, err := values(arr)
	rt.check(err)
	return it
}

// event is a signal as a script sees it: from, by and its arguments.
func (rt *scriptRuntime) event(s *Signal) *goja.Object {
	o := rt.vm.NewObject()
	_ = o.Set("from", rt.entityOrNull(s.From))
	_ = o.Set("by", rt.entityOrNull(s.By))
	if md := rt.reg.signals[s.Name]; md != nil {
		fields := md.Fields()
		for i := range fields.Len() {
			fd := fields.Get(i)
			v, ok := s.Args[string(fd.Name())]
			if !ok {
				v = fromProto(fd, fd.Default())
			}
			_ = o.Set(fd.JSONName(), rt.toJS(fd, v))
		}
	}
	return o
}

// entity is an entity's object.
func (rt *scriptRuntime) entity(e Entity) *goja.Object {
	if o := rt.entities[e]; o != nil {
		return o
	}
	o := rt.vm.NewDynamicObject(&entityObj{rt: rt, id: e})
	rt.entities[e] = o
	return o
}

func (rt *scriptRuntime) entityOrNull(e Entity) goja.Value {
	if e == "" {
		return goja.Null()
	}
	return rt.entity(e)
}

// entityID reads an entity object, or "" for null.
func (rt *scriptRuntime) entityID(v goja.Value) Entity {
	if !present(v) {
		return ""
	}
	if o, ok := v.(*goja.Object); ok {
		if eo, ok := o.Export().(*entityObj); ok {
			return eo.id
		}
		// A table, as a field naming one reads, stands for its entity.
		if co, ok := o.Export().(*componentObj); ok && co.name == cTable {
			return co.id
		}
	}
	rt.throw("%s isn't an entity", v.String())
	return ""
}

// entityList reads an entity, null, or a list of them.
func (rt *scriptRuntime) entityList(v goja.Value) []Entity {
	if o, ok := v.(*goja.Object); ok && o.ClassName() == "Array" {
		var out []Entity
		for _, k := range o.Keys() {
			if e := rt.entityID(o.Get(k)); e != "" {
				out = append(out, e)
			}
		}
		return out
	}
	if e := rt.entityID(v); e != "" {
		return []Entity{e}
	}
	return nil
}

// toJS turns a field's value, as the kernel reads it, into a script
// value: entity fields give entity objects or null.
func (rt *scriptRuntime) toJS(fd protoreflect.FieldDescriptor, v any) goja.Value {
	_, isEntity := entityNeeds(fd)
	tableOf := tableOption(fd)
	one := func(v any) goja.Value {
		switch x := v.(type) {
		case nil:
			return goja.Null()
		case string:
			if isEntity {
				if x == "" || !rt.g.Exists(x) {
					return goja.Null()
				}
				if tableOf != nil {
					// A field naming a table reads as the table.
					m, err := rt.g.table(x, tableOf)
					if err != nil {
						return goja.Null()
					}
					return rt.component(x, m)
				}
				return rt.entity(x)
			}
			return rt.vm.ToValue(x)
		case protoreflect.Message, map[string]any:
			return rt.vm.ToValue(rt.reg.plain(x))
		}
		return rt.vm.ToValue(v)
	}
	if l, ok := v.([]any); ok {
		items := make([]any, 0, len(l))
		for _, item := range l {
			if jv := one(item); !goja.IsNull(jv) || !isEntity {
				items = append(items, jv)
			}
		}
		return rt.vm.NewArray(items...)
	}
	return one(v)
}

// messageMap is a message field's value as plain data, for reading. An
// Any holding a component is its fields, with its type in "@type".
func (r *Registry) messageMap(m protoreflect.Message) map[string]any {
	out := map[string]any{}
	if isAny(m.Descriptor()) {
		c, err := r.unpackMessage(anyOf(m))
		if err != nil {
			return out
		}
		out = r.messageMap(c)
		out["@type"] = string(c.Descriptor().Name())
		return out
	}
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		if fd.HasPresence() && !m.Has(fd) {
			// An unset message or optional field is null. For a message,
			// converting its empty value would never end when it holds
			// its own type.
			out[fd.JSONName()] = nil
			continue
		}
		out[fd.JSONName()] = r.plain(fromProto(fd, m.Get(fd)))
	}
	return out
}

// plain replaces the messages in a value read by fromProto with plain
// data.
func (r *Registry) plain(v any) any {
	switch x := v.(type) {
	case protoreflect.Message:
		return r.messageMap(x)
	case []any:
		for i, item := range x {
			x[i] = r.plain(item)
		}
	case map[string]any:
		for k, item := range x {
			x[k] = r.plain(item)
		}
	}
	return v
}

// unpack(data, component) is the first component of that type among
// data, a field of Any read as plain data, such as a state's data: its
// fields as a component's are read, entity fields as entities. Or null.
func (rt *scriptRuntime) unpack(data, c goja.Value) goja.Value {
	typ := rt.componentName(c)
	var items []goja.Value
	if o, ok := data.(*goja.Object); ok && o.ClassName() == "Array" {
		for _, k := range o.Keys() {
			items = append(items, o.Get(k))
		}
	} else if present(data) {
		items = []goja.Value{data}
	}
	for _, item := range items {
		o, ok := item.(*goja.Object)
		if !ok {
			continue
		}
		if t := o.Get("@type"); t == nil || t.String() != typ {
			continue
		}
		out := rt.vm.NewObject()
		fields := rt.reg.comps[typ].desc.Fields()
		for i := range fields.Len() {
			fd := fields.Get(i)
			v := o.Get(fd.JSONName())
			if _, isEntity := entityNeeds(fd); isEntity {
				// As the component's own field reads: entities, or the
				// table a table field names.
				var x any
				if present(v) {
					x = v.Export()
				}
				v = rt.toJS(fd, x)
			}
			_ = out.Set(fd.JSONName(), v)
		}
		return out
	}
	return goja.Null()
}

// toGo turns a script value into one set and raise take: a string,
// int64, bool, or a []any of them.
func (rt *scriptRuntime) toGo(fd protoreflect.FieldDescriptor, v goja.Value) any {
	_, isEntity := entityNeeds(fd)
	one := func(v goja.Value) any {
		if isEntity {
			return rt.entityID(v)
		}
		if !present(v) {
			return ""
		}
		switch x := v.Export().(type) {
		case int64, bool, string:
			return x
		case float64:
			if k := fd.Kind(); k == protoreflect.FloatKind || k == protoreflect.DoubleKind {
				return x
			}
			// -2^63 and 2^63 are exact in a float64; int64 holds the first
			// and not the second.
			if x != math.Trunc(x) || x < math.MinInt64 || x >= math.MaxInt64 {
				rt.throw("%s.%s takes whole numbers, not %v", fd.ContainingMessage().Name(), fd.JSONName(), x)
			}
			return int64(x)
		}
		return v.String()
	}
	if fd.IsList() {
		o, ok := v.(*goja.Object)
		if !ok || o.ClassName() != "Array" {
			rt.throw("%s.%s is a list: give it an array", fd.ContainingMessage().Name(), fd.JSONName())
		}
		out := []any{}
		for _, k := range o.Keys() {
			out = append(out, one(o.Get(k)))
		}
		return out
	}
	return one(v)
}

// rngModule is bellweather/rng: components/rng.js, given the game's
// generator.
func (rt *scriptRuntime) rngModule() *goja.Object {
	f, err := rt.vm.RunScript("bellweather/rng", components.RNG)
	if err != nil {
		panic(err) // the module is built in, and its tests run it
	}
	call, _ := goja.AssertFunction(f)
	m, err := call(goja.Undefined(), rt.vm.ToValue(func() float64 { return rt.game().random() }))
	if err != nil {
		panic(err)
	}
	return m.ToObject(rt.vm)
}

// entityObj is an entity as a script sees it: its id, a few helpers, and
// its components by key (bell, wetPaint).
type entityObj struct {
	rt *scriptRuntime
	id Entity
}

func (e *entityObj) Get(key string) goja.Value {
	rt := e.rt
	switch key {
	case "id":
		return rt.vm.ToValue(e.id)
	case "name":
		return rt.vm.ToValue(rt.game().nameOf(e.id))
	case "toString":
		return rt.vm.ToValue(func() string { return rt.game().nameOf(e.id) })
	case "holder":
		return rt.entityOrNull(rt.game().Holder(e.id))
	case "here":
		return rt.entityOrNull(rt.game().roomOf(e.id))
	case "contents":
		var out []any
		for _, c := range rt.game().Contents(e.id) {
			out = append(out, rt.entity(c))
		}
		return rt.vm.NewArray(out...)
	case "has":
		return rt.vm.ToValue(func(c goja.Value) bool { return rt.game().Has(e.id, rt.componentName(c)) })
	case "getComponent":
		return rt.vm.ToValue(func(c goja.Value) goja.Value { return rt.one(e.id, rt.componentName(c)) })
	case "getComponents":
		return rt.vm.ToValue(func(c goja.Value) goja.Value {
			var out []any
			for _, m := range rt.game().comps[e.id][rt.componentName(c)] {
				out = append(out, rt.component(e.id, m))
			}
			return rt.vm.NewArray(out...)
		})
	case "attach":
		return rt.vm.ToValue(func(c goja.Value) {
			rt.check(rt.game().attach(e.id, rt.componentName(c), rt.cur.sig))
		})
	case "add":
		return rt.vm.ToValue(func(c goja.Value) goja.Value {
			m, err := rt.game().add(e.id, rt.componentName(c), rt.cur.sig)
			rt.check(err)
			return rt.component(e.id, m)
		})
	case "detach":
		return rt.vm.ToValue(func(c goja.Value) {
			if o, ok := c.(*goja.Object); ok {
				if co, ok := o.Export().(*componentObj); ok {
					if co.id != e.id {
						rt.throw("detach: that %s is on %s, not %s", co.name, co.id, e.id)
					}
					rt.check(rt.game().detachOne(e.id, co.m, rt.cur.sig))
					return
				}
			}
			rt.check(rt.game().detach(e.id, rt.componentName(c), rt.cur.sig))
		})
	case "moveTo":
		return rt.vm.ToValue(func(to, via goja.Value) {
			if goja.IsUndefined(to) {
				rt.throw("moveTo: give a holder, or null for offstage")
			}
			rt.check(rt.game().move(e.id, rt.entityID(to), rt.entityID(via), rt.cur.sig))
		})
	case "isIn":
		return rt.vm.ToValue(func(holder goja.Value) bool {
			h := rt.entityID(holder)
			g := rt.game()
			for at := g.Holder(e.id); at != ""; at = g.Holder(at) {
				if at == h {
					return true
				}
			}
			return false
		})
	}
	name, ok := rt.reg.keys[key]
	if !ok {
		return goja.Undefined()
	}
	return rt.one(e.id, name)
}

// one is an entity's only component of a type, as getComponent and
// entity.<key> read it: undefined if it has none, and an error if it has
// several, which getComponents lists.
func (rt *scriptRuntime) one(e Entity, name string) goja.Value {
	switch l := rt.game().comps[e][name]; len(l) {
	case 0:
		return goja.Undefined()
	case 1:
		return rt.component(e, l[0])
	default:
		rt.throw("%s has %d %s components: use getComponents(%s) and pick one", e, len(l), name, name)
	}
	return goja.Undefined()
}

// component is the object for one of an entity's components.
func (rt *scriptRuntime) component(e Entity, m *dynamicpb.Message) goja.Value {
	return rt.vm.NewDynamicObject(&componentObj{rt: rt, id: e, name: string(m.Descriptor().Name()), m: m})
}

func (e *entityObj) Set(key string, _ goja.Value) bool {
	e.rt.throw("can't set %s on an entity: attach and detach change its components", key)
	return false
}

func (e *entityObj) Has(key string) bool {
	if slices.Contains(entityMembers, key) {
		return true
	}
	name, ok := e.rt.reg.keys[key]
	return ok && e.rt.g != nil && e.rt.g.Has(e.id, name)
}

func (e *entityObj) Delete(string) bool { return false }

func (e *entityObj) Keys() []string {
	var out []string
	if g := e.rt.g; g != nil {
		for name := range g.comps[e.id] {
			out = append(out, componentKey(name))
		}
	}
	slices.Sort(out)
	return out
}

// componentName reads a component handle.
func (rt *scriptRuntime) componentName(v goja.Value) string {
	name, ok := handle(v, "component")
	if !ok {
		rt.throw("give a component from bellweather/components")
	}
	return name
}

// componentObj is one of an entity's components: reading a field reads
// it, references followed; writing one is the set operation.
type componentObj struct {
	rt *scriptRuntime
	id Entity
	// name is its type, and m the component itself: one of several the
	// entity may have.
	name string
	m    *dynamicpb.Message
}

// live checks that the component is still on its entity.
func (c *componentObj) live() {
	if !c.rt.game().holds(c.id, c.m) {
		c.rt.throw("that %s was detached from %s", c.name, c.id)
	}
}

func (c *componentObj) field(key string) protoreflect.FieldDescriptor {
	return c.rt.reg.comps[c.name].desc.Fields().ByJSONName(key)
}

func (c *componentObj) Get(key string) goja.Value {
	if key == "toString" {
		return c.rt.vm.ToValue(func() string { return c.name })
	}
	if c.name == cTable && key == "rows" {
		c.live()
		return c.rt.rows(c.m)
	}
	fd := c.field(key)
	if fd == nil {
		return goja.Undefined()
	}
	c.live()
	g := c.rt.game()
	return c.rt.toJS(fd, g.follow(c.id, g.rawMsg(c.m, string(fd.Name())), 0))
}

// rows is a table's rows as plain data, like any message a field holds:
// read-only, with entities as ids.
func (rt *scriptRuntime) rows(m protoreflect.Message) goja.Value {
	var out []any
	for _, row := range rt.game().rows(m) {
		out = append(out, rt.reg.messageMap(row))
	}
	return rt.vm.NewArray(out...)
}

func (c *componentObj) Set(key string, v goja.Value) bool {
	fd := c.field(key)
	if fd == nil {
		c.rt.throw("%s has no field %q", c.name, key)
	}
	g := c.rt.game()
	if owned(fd) {
		if pkg := c.rt.reg.comps[c.name].pkg; c.rt.cur.sys.pkg != pkg {
			c.rt.throw("%s.%s belongs to the %s package's systems: raise its signals to change it", c.name, key, pkg)
		}
	}
	c.live()
	c.rt.check(g.setIn(c.id, c.m, string(fd.Name()), c.rt.toGo(fd, v), c.rt.cur.sig))
	return true
}

func (c *componentObj) Has(key string) bool {
	return c.field(key) != nil || (c.name == cTable && key == "rows")
}

func (c *componentObj) Delete(key string) bool {
	c.rt.throw("can't delete %s.%s", c.name, key)
	return false
}

func (c *componentObj) Keys() []string {
	fields := c.rt.reg.comps[c.name].desc.Fields()
	out := make([]string, fields.Len())
	for i := range out {
		out[i] = fields.Get(i).JSONName()
	}
	if c.name == cTable {
		out = append(out, "rows")
	}
	return out
}

// checkKeys checks that every component's key on an entity object is free.
func (r *Registry) checkKeys() error {
	r.keys = map[string]string{}
	var errs []error
	for name := range r.comps {
		key := componentKey(name)
		if slices.Contains(entityMembers, key) {
			errs = append(errs, fmt.Errorf("component %s: scripts call it %s, which entities already use for %s", name, key, strings.Join(entityMembers, ", ")))
		}
		r.keys[key] = name
	}
	return errors.Join(errs...)
}
