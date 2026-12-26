package core

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/protocolbuffers/txtpbfmt/ast"
	"github.com/protocolbuffers/txtpbfmt/parser"
	"google.golang.org/protobuf/encoding/prototext"

	"hotel-bellweather/internal/core/corepb"
)

// Placement is what PlaceChains did to a world's chains.textproto.
type Placement struct {
	// Chains is the world's new chains.textproto. Comments and the rest of
	// the file are kept as they were.
	Chains []byte
	// Placed says, for each chain it changed, what it added and the
	// chain as it is now.
	Placed []string
	// Warnings are places the tool couldn't follow, such as "before X"
	// where the chain has no X.
	Warnings []string
}

// PlaceChains puts the systems of pkg, one of the world's own packages,
// into the world's chains: every system that takes next, and every one the
// package has a Place for (see proto/bellweather/core/v1/package.proto).
// A signal the world has no chain for starts from the standard chain. A
// system already in its chain stays where it is, so running it twice
// changes nothing. It reads the files and returns the new chains file;
// writing it is up to the caller.
func PlaceChains(std, world fs.FS, pkg string) (*Placement, error) {
	own, err := fs.Sub(world, "components")
	if err != nil {
		return nil, err
	}
	if st, err := fs.Stat(own, pkg); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("the world has no package %q in components/", pkg)
	}
	_, all, _, err := loadPackages(std, own)
	if err != nil {
		return nil, err
	}
	places, err := readPlaces(own, pkg)
	if err != nil {
		return nil, err
	}
	var mine []*system
	for _, s := range all {
		if s.pkg == pkg {
			mine = append(mine, s)
		}
	}
	for _, p := range places {
		found := false
		for _, s := range mine {
			found = found || (s.name == p.GetSystem() && (p.GetOn() == "" || p.GetOn() == s.on))
		}
		if !found {
			on := ""
			if p.GetOn() != "" {
				on = " on " + p.GetOn()
			}
			return nil, fmt.Errorf("%s/systems.textproto: a place for %q, but the package has no system by that name%s", pkg, p.GetSystem(), on)
		}
	}

	stdChains, err := readChainFile(std, "std/"+ChainsFile)
	if err != nil {
		return nil, err
	}
	src, err := fs.ReadFile(world, ChainsFile)
	if errors.Is(err, fs.ErrNotExist) {
		src = []byte(chainsHeader)
	} else if err != nil {
		return nil, err
	}
	doc, err := openChains(src)
	if err != nil {
		return nil, err
	}

	out := &Placement{}
	var signals []string // in the order they changed
	added := map[string][]string{}
	newChain := map[string]bool{}
	for _, s := range mine {
		place := placeFor(places, s)
		if place == nil && !s.chain {
			continue
		}
		list := doc.chain(s.on)
		if list == nil {
			list, newChain[s.on] = slices.Clone(stdChains[s.on]), true
		}
		if slices.Contains(list, s.name) {
			continue
		}
		list, at, warn := insert(list, s.name, place)
		if warn != "" {
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s on %s: %s", s.name, s.on, warn))
		}
		if newChain[s.on] && doc.find(s.on) == nil {
			doc.add(s.on, list, pkg)
		} else {
			doc.insert(s.on, at, s.name)
		}
		if added[s.on] == nil {
			signals = append(signals, s.on)
		}
		added[s.on] = append(added[s.on], s.name)
	}
	for _, sig := range signals {
		line := fmt.Sprintf("%s: added %s; the chain is now %s", sig, quoteList(added[sig]), quoteList(doc.chain(sig)))
		if newChain[sig] {
			line += " (a new chain in the world's file)"
		}
		out.Placed = append(out.Placed, line)
	}
	out.Chains = parser.PrettyBytes(doc.nodes, 0)
	// The result has to read back as the file it is.
	if err := prototext.Unmarshal(out.Chains, &corepb.Chains{}); err != nil {
		return nil, fmt.Errorf("the new %s doesn't parse: %w", ChainsFile, err)
	}
	return out, nil
}

// chainsHeader starts a world's chains.textproto when it has none.
const chainsHeader = `# proto-file: ../../proto/bellweather/core/v1/chains.proto
# proto-message: bellweather.core.v1.Chains
`

// readPlaces reads the places in a package's systems.textproto.
func readPlaces(own fs.FS, pkg string) ([]*corepb.Place, error) {
	b, err := fs.ReadFile(own, pkg+"/systems.textproto")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p := &corepb.Package{}
	if err := prototext.Unmarshal(b, p); err != nil {
		return nil, fmt.Errorf("%s/systems.textproto: %w", pkg, err)
	}
	for _, pl := range p.GetPlaces() {
		if pl.GetSystem() == "" {
			return nil, fmt.Errorf("%s/systems.textproto: a place needs the system's name", pkg)
		}
	}
	return p.GetPlaces(), nil
}

// readChainFile reads one chains.textproto into each signal's list.
func readChainFile(dir fs.FS, label string) (map[string][]string, error) {
	b, err := fs.ReadFile(dir, ChainsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c := &corepb.Chains{}
	if err := prototext.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	out := map[string][]string{}
	for _, ch := range c.GetChains() {
		out[ch.GetOn()] = ch.GetSystems()
	}
	return out, nil
}

// placeFor finds the package's place for a system on its signal: one for
// that signal wins over one for every signal.
func placeFor(places []*corepb.Place, s *system) *corepb.Place {
	var every *corepb.Place
	for _, p := range places {
		switch {
		case p.GetSystem() != s.name:
		case p.GetOn() == s.on:
			return p
		case p.GetOn() == "" && every == nil:
			every = p
		}
	}
	return every
}

// insert puts name into list where place says, or at the front, and
// returns the new list and where name went. It warns when it couldn't
// follow the place.
func insert(list []string, name string, place *corepb.Place) ([]string, int, string) {
	i, warn := 0, ""
	switch at := place.GetAt().(type) {
	case *corepb.Place_Last:
		i = len(list)
	case *corepb.Place_Before:
		if i = slices.Index(list, at.Before); i < 0 {
			i, warn = 0, fmt.Sprintf("the chain has no %q to go before, so it went to the front", at.Before)
		}
	case *corepb.Place_After:
		if i = slices.Index(list, at.After); i < 0 {
			i, warn = 0, fmt.Sprintf("the chain has no %q to go after, so it went to the front", at.After)
		} else {
			i++
		}
	}
	return slices.Insert(list, i, name), i, warn
}

// quoteList quotes names for a message.
func quoteList(list []string) string {
	q := make([]string, len(list))
	for i, s := range list {
		q[i] = strconv.Quote(s)
	}
	return strings.Join(q, ", ")
}

// chainsDoc is a chains.textproto as text, so an edit keeps its comments
// and layout.
type chainsDoc struct{ nodes []*ast.Node }

func openChains(src []byte) (*chainsDoc, error) {
	nodes, err := parser.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ChainsFile, err)
	}
	return &chainsDoc{nodes}, nil
}

// readChain reads one chains block the way the engine does, so escapes and
// strings written in pieces mean what they mean there.
func readChain(n *ast.Node) *corepb.Chain {
	c := &corepb.Chains{}
	if prototext.Unmarshal(parser.PrettyBytes([]*ast.Node{n}, 0), c) != nil || len(c.GetChains()) != 1 {
		return nil
	}
	return c.GetChains()[0]
}

// find returns the chains block for a signal.
func (d *chainsDoc) find(on string) *ast.Node {
	for _, n := range d.nodes {
		if n.Name == "chains" && !n.Deleted && readChain(n).GetOn() == on {
			return n
		}
	}
	return nil
}

// chain returns a signal's systems, or nil if the file has no chain for
// it.
func (d *chainsDoc) chain(on string) []string {
	n := d.find(on)
	if n == nil {
		return nil
	}
	return append([]string{}, readChain(n).GetSystems()...)
}

// add writes a new chain at the end of the file.
func (d *chainsDoc) add(on string, list []string, pkg string) {
	values := make([]*ast.Value, len(list))
	for i, s := range list {
		values[i] = &ast.Value{Value: strconv.Quote(s)}
	}
	d.nodes = append(d.nodes, &ast.Node{
		Name:        "chains",
		SkipColon:   true,
		PreComments: []string{"", fmt.Sprintf("# Added with the %s package.", pkg)},
		Children: []*ast.Node{
			ast.StringNode("on", on),
			{Name: "systems", Values: values, ValuesAsList: true, ChildrenSameLine: true},
		},
	})
}

// insert puts name at index i of a signal's chain, leaving every other
// entry, and its comments, as it was.
func (d *chainsDoc) insert(on string, i int, name string) {
	n := d.find(on)
	value := &ast.Value{Value: strconv.Quote(name)}
	// Each systems field holds one name, or a list of them. Find the field
	// and the place in it that index i falls in.
	k := 0
	var last *ast.Node
	for ci, c := range n.Children {
		if c.Name != "systems" || c.Deleted {
			continue
		}
		last = c
		if c.ValuesAsList {
			if i <= k+len(c.Values) {
				c.Values = slices.Insert(c.Values, i-k, value)
				return
			}
			k += len(c.Values)
			continue
		}
		// One name, perhaps written in pieces: a new field goes before it.
		if i == k {
			n.Children = slices.Insert(n.Children, ci, &ast.Node{Name: "systems", Values: []*ast.Value{value}})
			return
		}
		k++
	}
	// After every name there is: at the end of a list, or a field of its
	// own after the last.
	if last != nil && last.ValuesAsList {
		last.Values = append(last.Values, value)
		return
	}
	n.Children = append(n.Children, &ast.Node{Name: "systems", Values: []*ast.Value{value}, ValuesAsList: last == nil, ChildrenSameLine: true})
}
