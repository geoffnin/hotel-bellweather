package core

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

// Systems are written in TypeScript, in a package's systems.ts. The
// engine strips the types with esbuild when the world loads and runs the
// result with goja, a JavaScript engine written in Go; tsc checks the
// types separately (see CheckScripts). A script registers its systems by
// calling system() from the "bellweather" module, the API declared in
// components/bellweather.d.ts.
//
// A system may be async and `await wait(ms)`. wait gives the function a
// promise and puts a timer on the game's clock; when it falls due,
// Advance resolves the promise and the function carries on from there,
// inside that call. Nothing blocks meanwhile: the command that started it
// has finished, and the game takes other commands.

// ScriptFile is the name of a package's TypeScript systems.
const ScriptFile = "systems.ts"

// scriptBudget is how long one call into a script may run before it is
// interrupted, so a loop that never ends can't hang the game.
const scriptBudget = 250 * time.Millisecond

// script is a package's compiled systems.ts.
type script struct {
	pkg string
	// file is where the script is, as errors name it, such as
	// "components/bell/systems.ts".
	file string
	prog *goja.Program
}

// compileScript strips the types from a package's systems.ts and compiles
// it, or returns nil when the package has none.
func compileScript(d pkgDir, pkg, label string) (*script, error) {
	src, err := d.read(ScriptFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	file := path.Join(label, pkg, ScriptFile)
	r := api.Transform(string(src), api.TransformOptions{
		Loader:     api.LoaderTS,
		Format:     api.FormatCommonJS,
		Sourcemap:  api.SourceMapInline,
		Sourcefile: ScriptFile,
		Target:     api.ES2022,
	})
	if len(r.Errors) > 0 {
		var errs []error
		for _, m := range r.Errors {
			if l := m.Location; l != nil {
				errs = append(errs, fmt.Errorf("%s:%d:%d: %s", file, l.Line, l.Column+1, m.Text))
			} else {
				errs = append(errs, fmt.Errorf("%s: %s", file, m.Text))
			}
		}
		return nil, errors.Join(errs...)
	}
	// Each script runs in a function of its own, so two packages' top-level
	// names don't meet. The wrapper adds nothing before the first line's
	// code but its own text, which the source map doesn't cover. The
	// source map names systems.ts relative to the compiled file, so the
	// compiled file sits beside it.
	code := "(function (module, exports) {" + string(r.Code) + "\n})"
	prog, err := goja.Compile(path.Join(label, pkg, "systems.js"), code, true)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return &script{pkg: pkg, file: file, prog: prog}, nil
}

// declareScripts runs the scripts once to learn the systems they
// register, and returns them as systems the registry can order and check.
func (r *Registry) declareScripts() ([]*system, error) {
	if len(r.scripts) == 0 {
		return nil, nil
	}
	var out []*system
	rt := newScriptRuntime(r, func(s *system, _, _ goja.Callable) error {
		out = append(out, s)
		return nil
	})
	if err := rt.load(); err != nil {
		return nil, err
	}
	return out, nil
}

// scriptRuntime is one game's JavaScript engine.
type scriptRuntime struct {
	reg *Registry
	vm  *goja.Runtime
	g   *Game
	// cur is the run in progress while a system's function runs.
	cur *scriptCall

	fns map[*system]scriptFns
	// entities caches each entity's object, so two reads of the same
	// entity give the same object and == compares them.
	entities  map[Entity]*goja.Object
	stopValue goja.Value
	// chainCall wraps a chain system's function: see install.
	chainCall goja.Callable
	// register is called for each system() as the scripts load.
	register func(s *system, fn, where goja.Callable) error
	// loading is the script being loaded.
	loading *script
}

type scriptFns struct{ fn, where goja.Callable }

// scriptCall is a system's function running for one entity: the call
// itself, or its carrying on after a wait.
type scriptCall struct {
	sys  *system
	sig  *Signal
	self Entity
}

// waiting is a script paused in `await wait()`: the promise to resolve
// when its timer falls due, and the call to carry on.
type waiting struct {
	resolve func(any) error
	call    scriptCall
}

func newScriptRuntime(reg *Registry, register func(s *system, fn, where goja.Callable) error) *scriptRuntime {
	rt := &scriptRuntime{
		reg: reg, vm: goja.New(), fns: map[*system]scriptFns{}, entities: map[Entity]*goja.Object{},
		register: register,
	}
	rt.vm.SetFieldNameMapper(goja.UncapFieldNameMapper())
	rt.install()
	return rt
}

// load runs every script, which registers its systems.
func (rt *scriptRuntime) load() error {
	for _, s := range rt.reg.scripts {
		rt.loading = s
		module := rt.vm.NewObject()
		exports := rt.vm.NewObject()
		_ = module.Set("exports", exports)
		wrapper, err := rt.vm.RunProgram(s.prog)
		if err == nil {
			f, _ := goja.AssertFunction(wrapper)
			_, err = f(goja.Undefined(), module, exports)
		}
		if err != nil {
			return fmt.Errorf("%s: %s", s.file, scriptError(err))
		}
	}
	rt.loading = nil
	return nil
}

// newGameScripts gives a game its own runtime, with each registered
// system's function bound.
func (g *Game) newGameScripts() error {
	if len(g.reg.scripts) == 0 {
		return nil
	}
	byKey := map[string]*system{}
	for _, list := range g.reg.systems {
		for _, s := range list {
			byKey[s.pkg+"\x00"+s.on+"\x00"+s.name] = s
		}
	}
	var rt *scriptRuntime
	rt = newScriptRuntime(g.reg, func(s *system, fn, where goja.Callable) error {
		reg := byKey[s.pkg+"\x00"+s.on+"\x00"+s.name]
		if reg == nil {
			return fmt.Errorf("system %q on %s wasn't there when the world loaded: register systems the same way every time", s.name, s.on)
		}
		rt.fns[reg] = scriptFns{fn, where}
		return nil
	})
	rt.g = g
	if err := rt.load(); err != nil {
		return err
	}
	if len(rt.fns) != len(byKey) {
		return errors.New("the scripts registered fewer systems than when the world loaded: register systems the same way every time")
	}
	g.scripts = rt
	return nil
}

// enter points the runtime at g for a call, and returns a function that
// ends the call. A call longer than scriptBudget is interrupted. A call
// made inside another, by next, shares its budget.
func (rt *scriptRuntime) enter(g *Game, c *scriptCall) func() {
	if prev := rt.cur; prev != nil {
		rt.cur = c
		return func() { rt.cur = prev }
	}
	rt.g, rt.cur = g, c
	// The timer may fire as the call ends: ended keeps a late interrupt
	// from landing on the next call.
	var mu sync.Mutex
	ended := false
	t := time.AfterFunc(scriptBudget, func() {
		mu.Lock()
		defer mu.Unlock()
		if !ended {
			rt.vm.Interrupt(fmt.Sprintf("took longer than %v", scriptBudget))
		}
	})
	return func() {
		mu.Lock()
		ended = true
		mu.Unlock()
		t.Stop()
		rt.vm.ClearInterrupt()
		rt.cur = nil
	}
}

// runScript runs list[i]'s function for one entity, with ev as its event
// (nil for the signal's own), and reports whether the entity's chain has
// ended: the system returned stop, or it took next, which runs the rest
// of the chain or leaves it unrun. An async function returns a promise
// instead of stop, so without next it can't end the chain.
func (g *Game) runScript(list []*system, i int, s *Signal, self Entity, ev goja.Value) bool {
	sys := list[i]
	rt := g.scripts
	if ev == nil {
		ev = rt.event(s)
	}
	done := rt.enter(g, &scriptCall{sys: sys, sig: s, self: self})
	defer done()
	args := []goja.Value{rt.entity(self), ev}
	if sys.chain {
		live := true
		args = append(args, rt.next(list, i, s, self, ev, &live), rt.vm.ToValue(func() { live = false }))
	}
	res, err := rt.fns[sys].fn(goja.Undefined(), args...)
	if err != nil {
		g.log.Error("system failed, run ended", "system", sys.name, "signal", s.Name, "self", self, "err", scriptError(err))
		return sys.chain
	}
	return sys.chain || res == rt.stopValue
}

// next is the function a chain system calls to run the rest of its
// entity's chain, with the event it is given or its own. It runs once,
// and only while the system's function runs: after an await, the signal
// has moved on.
//
// live is whether the function's synchronous part is still running; it
// goes false when the function returns or reaches its first await.
func (rt *scriptRuntime) next(list []*system, i int, s *Signal, self Entity, ev goja.Value, live *bool) goja.Value {
	called := false
	c := rt.cur
	return rt.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		switch {
		case called:
			rt.throw("next() runs the rest of the chain once: %s called it again", c.sys.name)
		case !*live || rt.cur != c:
			rt.throw("next() works only while %s runs, not after an await", c.sys.name)
		}
		called = true
		e := ev
		if a := call.Argument(0); present(a) {
			if _, ok := a.(*goja.Object); !ok {
				rt.throw("next() takes an event, such as { ...e, hazy: true }")
			}
			e = a
		}
		rt.g.runRest(list, i+1, s, self, e)
		return goja.Undefined()
	})
}

// scriptWhere runs a system's where filter for one entity, with ev as its
// event (nil for the signal's own).
func (g *Game) scriptWhere(sys *system, s *Signal, self Entity, ev goja.Value) bool {
	rt := g.scripts
	fns := rt.fns[sys]
	if fns.where == nil {
		return true
	}
	if ev == nil {
		ev = rt.event(s)
	}
	done := rt.enter(g, &scriptCall{sys: sys, sig: s, self: self})
	defer done()
	res, err := fns.where(goja.Undefined(), rt.entity(self), ev)
	if err != nil {
		g.log.Error("where failed, system skipped", "system", sys.name, "signal", s.Name, "self", self, "err", scriptError(err))
		return false
	}
	return res.ToBoolean()
}

// resume carries on a script after its wait, if its entity still has the
// system's components. If not, the function is left where it paused and
// never finishes.
func (g *Game) resume(w *waiting) {
	c := w.call
	if !g.hasAll(c.self, c.sys.has) {
		g.log.Info("system ended after a wait: its entity no longer matches", "system", c.sys.name, "self", c.self)
		return
	}
	rt := g.scripts
	done := rt.enter(g, &c)
	defer done()
	if err := w.resolve(nil); err != nil {
		g.log.Error("system failed after a wait, run ended", "system", c.sys.name, "signal", c.sig.Name, "self", c.self, "err", scriptError(err))
	}
}

// scriptError is an error from a script with its stack, whose positions
// are in the .ts file.
func scriptError(err error) string {
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return ex.String()
	}
	var ie *goja.InterruptedError
	if errors.As(err, &ie) {
		return ie.String()
	}
	return err.Error()
}

// declared turns a system() call's options into a system.
func (rt *scriptRuntime) declared(name string, opts *goja.Object) (*system, goja.Callable, error) {
	s := &system{name: name, pkg: rt.loading.pkg, file: rt.loading.file}
	sig := opts.Get("on")
	if sig == nil || goja.IsUndefined(sig) {
		return nil, nil, errors.New("say which signal it is on")
	}
	sigName, ok := handle(sig, "signal")
	if !ok {
		return nil, nil, errors.New("on: give a signal from bellweather/components")
	}
	s.on = sigName
	at, all := opts.Get("at"), opts.Get("for")
	switch {
	case present(at) && present(all):
		return nil, nil, errors.New("give at or for, not both")
	case present(at):
		s.at = true
		s.has = rt.components(at)
	case present(all):
		s.has = rt.components(all)
	default:
		return nil, nil, errors.New("give at (the signal's own entity) or for (every entity with the components)")
	}
	if s.has == nil {
		return nil, nil, errors.New("at and for take components from bellweather/components")
	}
	var err error
	if s.before, err = rt.strings(opts.Get("before")); err != nil {
		return nil, nil, errors.New("before: give a list of system names")
	}
	if s.after, err = rt.strings(opts.Get("after")); err != nil {
		return nil, nil, errors.New("after: give a list of system names")
	}
	var where goja.Callable
	if w := opts.Get("where"); present(w) {
		if where, ok = goja.AssertFunction(w); !ok {
			return nil, nil, errors.New("where must be a function")
		}
	}
	s.where = where != nil
	return s, where, nil
}

func present(v goja.Value) bool { return v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) }

// handle reads a component or signal handle from bellweather/components.
func handle(v goja.Value, kind string) (string, bool) {
	o, ok := v.(*goja.Object)
	if !ok {
		return "", false
	}
	if k := o.Get("kind"); k == nil || k.String() != kind {
		return "", false
	}
	return o.Get("name").String(), true
}

// components reads one component handle or a list of them, or nil.
func (rt *scriptRuntime) components(v goja.Value) []string {
	if name, ok := handle(v, "component"); ok {
		return []string{name}
	}
	o, ok := v.(*goja.Object)
	if !ok || o.ClassName() != "Array" {
		return nil
	}
	var out []string
	for _, k := range o.Keys() {
		name, ok := handle(o.Get(k), "component")
		if !ok {
			return nil
		}
		out = append(out, name)
	}
	return out
}

// strings reads a list of strings; anything else is an error.
func (rt *scriptRuntime) strings(v goja.Value) ([]string, error) {
	if !present(v) {
		return nil, nil
	}
	o, ok := v.(*goja.Object)
	if !ok || o.ClassName() != "Array" {
		return nil, errors.New("not a list")
	}
	var out []string
	if err := rt.vm.ExportTo(v, &out); err != nil {
		return nil, err
	}
	return out, nil
}
