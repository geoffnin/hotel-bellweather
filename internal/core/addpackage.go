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
	"github.com/protocolbuffers/txtpbfmt/unquote"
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
		var warn string
		list, warn = insert(list, s.name, place)
		if warn != "" {
			out.Warnings = append(out.Warnings, fmt.Sprintf("%s on %s: %s", s.name, s.on, warn))
		}
		doc.set(s.on, list, pkg)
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

// insert puts name into list where place says, or at the front. It
// returns a warning when it couldn't follow the place.
func insert(list []string, name string, place *corepb.Place) ([]string, string) {
	switch at := place.GetAt().(type) {
	case *corepb.Place_Last:
		return append(list, name), ""
	case *corepb.Place_Before:
		if i := slices.Index(list, at.Before); i >= 0 {
			return slices.Insert(list, i, name), ""
		}
		return slices.Insert(list, 0, name), fmt.Sprintf("the chain has no %q to go before, so it went to the front", at.Before)
	case *corepb.Place_After:
		if i := slices.Index(list, at.After); i >= 0 {
			return slices.Insert(list, i+1, name), ""
		}
		return slices.Insert(list, 0, name), fmt.Sprintf("the chain has no %q to go after, so it went to the front", at.After)
	}
	return slices.Insert(list, 0, name), ""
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

// find returns the chains block for a signal.
func (d *chainsDoc) find(on string) *ast.Node {
	for _, n := range d.nodes {
		if n.Name != "chains" || n.Deleted {
			continue
		}
		for _, c := range n.Children {
			if c.Name != "on" {
				continue
			}
			if v, _, err := unquote.Unquote(c); err == nil && v == on {
				return n
			}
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
	list := []string{}
	for _, c := range n.Children {
		if c.Name != "systems" || c.Deleted {
			continue
		}
		for _, v := range c.Values {
			if s, _, err := unquote.Unquote(&ast.Node{Values: []*ast.Value{v}}); err == nil {
				list = append(list, s)
			}
		}
	}
	return list
}

// set writes a signal's systems: into its chain, or into a new chain at
// the end of the file.
func (d *chainsDoc) set(on string, list []string, pkg string) {
	values := make([]*ast.Value, len(list))
	for i, s := range list {
		values[i] = &ast.Value{Value: strconv.Quote(s)}
	}
	n := d.find(on)
	if n == nil {
		d.nodes = append(d.nodes, &ast.Node{
			Name:        "chains",
			SkipColon:   true,
			PreComments: []string{"", fmt.Sprintf("# Added with the %s package.", pkg)},
			Children: []*ast.Node{
				ast.StringNode("on", on),
				{Name: "systems", Values: values, ValuesAsList: true, ChildrenSameLine: true},
			},
		})
		return
	}
	done := false
	for _, c := range n.Children {
		if c.Name != "systems" || c.Deleted {
			continue
		}
		if done {
			c.Deleted = true
			continue
		}
		c.Values, c.ValuesAsList, c.ChildrenSameLine, done = values, true, true, true
	}
	if !done {
		n.Children = append(n.Children, &ast.Node{Name: "systems", Values: values, ValuesAsList: true, ChildrenSameLine: true})
	}
}
