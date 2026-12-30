// Package editor serves the world editor: an HTTP API over one world's
// directory, which reads world.textproto and the packages' schemas, and
// writes the file back one entity at a time (see internal/worldfile).
package editor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/core/corepb"
	"hotel-bellweather/internal/worldfile"
)

// Server edits the world in Dir. The standard packages come from Std.
type Server struct {
	Dir string
	Std fs.FS
	// UI, if set, is served at /: the editor's built web page.
	UI fs.FS

	mu sync.Mutex
}

// Handler routes the API and the UI.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/world", s.world)
	mux.HandleFunc("PUT /api/entities/{id}", s.put)
	mux.HandleFunc("POST /api/entities", s.create)
	mux.HandleFunc("DELETE /api/entities/{id}", s.remove)
	mux.HandleFunc("GET /api/cards/{package}", s.card)
	if s.UI != nil {
		mux.Handle("GET /", http.FileServerFS(s.UI))
	}
	return sameOrigin(mux)
}

// sameOrigin refuses a write from a page on another site: the editor
// listens on localhost, and any page the author has open could post to it.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || u.Host != r.Host {
					http.Error(w, "writes come only from the editor's own page", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) path() string { return filepath.Join(s.Dir, core.WorldFile) }

// World is what GET /api/world returns.
type World struct {
	ID       string    `json:"id"`
	File     string    `json:"file"`
	Entities []Entity  `json:"entities"`
	Schema   *Schema   `json:"schema"`
	Problems []Problem `json:"problems"`
	Warnings []string  `json:"warnings"`
	// Cards maps each package with a card file to its version.
	Cards map[string]string `json:"cards"`
}

// Entity is one entity with its components, each as protojson.
type Entity struct {
	ID         string      `json:"id"`
	Components []Component `json:"components"`
}

// Component is one component: its message's full name and its fields.
type Component struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

// Problem is something that stops the world loading; Entity is the entity
// it is about, when it names one.
type Problem struct {
	Entity string `json:"entity,omitempty"`
	Text   string `json:"text"`
}

func (s *Server) world(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out, err := s.read()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, out)
}

// read loads the packages and the file afresh, so changes made outside
// the editor show up at once.
func (s *Server) read() (*World, error) {
	out := &World{ID: filepath.Base(s.Dir), File: s.path(), Entities: []Entity{}, Problems: []Problem{}, Warnings: []string{}, Cards: s.cards()}
	schema, warnings, err := core.LoadSchema(s.Std, os.DirFS(s.Dir))
	if err != nil {
		out.Problems = append(out.Problems, Problem{Text: "The packages don't load: " + err.Error()})
		return out, nil
	}
	out.Warnings = append(out.Warnings, warnings...)
	out.Schema = describe(schema)
	src, err := os.ReadFile(s.path())
	if err != nil {
		return nil, err
	}
	w := &corepb.World{}
	if err := (prototext.UnmarshalOptions{Resolver: schema.Types()}).Unmarshal(src, w); err != nil {
		out.Problems = append(out.Problems, Problem{Text: core.WorldFile + ": " + err.Error()})
		return out, nil
	}
	write := protojson.MarshalOptions{Resolver: schema.Types(), UseProtoNames: true}
	for _, e := range w.GetEntity() {
		ent := Entity{ID: e.GetId(), Components: []Component{}}
		for _, a := range e.GetComponent() {
			mt, err := schema.Types().FindMessageByURL(a.GetTypeUrl())
			if err != nil {
				out.Problems = append(out.Problems, Problem{Entity: e.GetId(), Text: err.Error()})
				continue
			}
			m := dynamicpb.NewMessage(mt.Descriptor())
			if err := (proto.UnmarshalOptions{Resolver: schema.Types()}).Unmarshal(a.GetValue(), m); err != nil {
				out.Problems = append(out.Problems, Problem{Entity: e.GetId(), Text: err.Error()})
				continue
			}
			b, err := write.Marshal(m)
			if err != nil {
				return nil, err
			}
			ent.Components = append(ent.Components, Component{Type: string(mt.Descriptor().FullName()), Value: b})
		}
		out.Entities = append(out.Entities, ent)
	}
	out.Problems = append(out.Problems, problems(schema.Check(src), out.Entities)...)
	return out, nil
}

// problems splits a load error into one problem per line, each tied to
// the entity its line starts with.
func problems(err error, entities []Entity) []Problem {
	if err == nil {
		return nil
	}
	ids := map[string]bool{}
	for _, e := range entities {
		ids[e.ID] = true
	}
	var out []Problem
	for _, line := range strings.Split(err.Error(), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		p := Problem{Text: line}
		if id, rest, ok := strings.Cut(line, ": "); ok && ids[id] {
			p.Entity, p.Text = id, rest
		}
		out = append(out, p)
	}
	return out
}

// Edit is the body of a PUT or POST: an entity's components, in order. A
// POST also names the new entity, and the entity to put it after.
type Edit struct {
	ID         string      `json:"id"`
	After      string      `json:"after"`
	Components []Component `json:"components"`
}

func (s *Server) put(w http.ResponseWriter, r *http.Request) {
	s.edit(w, r, func(src []byte, block string, e Edit) ([]byte, error) {
		return worldfile.Replace(src, r.PathValue("id"), block)
	}, r.PathValue("id"))
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	s.edit(w, r, func(src []byte, block string, e Edit) ([]byte, error) {
		blocks, err := worldfile.Blocks(src)
		if err != nil {
			return nil, err
		}
		if _, ok := worldfile.Find(blocks, e.ID); ok {
			return nil, fmt.Errorf("there is already an entity called %q", e.ID)
		}
		return worldfile.Insert(src, e.After, block)
	}, "")
}

func (s *Server) remove(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, err := os.ReadFile(s.path())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out, err := worldfile.Delete(src, r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.save(w, out)
}

func (s *Server) edit(w http.ResponseWriter, r *http.Request, apply func(src []byte, block string, e Edit) ([]byte, error), id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var e Edit
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&e); err != nil {
		http.Error(w, "the edit isn't JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if id != "" {
		e.ID = id
	}
	if e.ID == "" || strings.ContainsAny(e.ID, "$. \"'\\#{}") {
		http.Error(w, "an entity needs an id without spaces, dots, quotes, braces or $", http.StatusBadRequest)
		return
	}
	schema, _, err := core.LoadSchema(s.Std, os.DirFS(s.Dir))
	if err != nil {
		http.Error(w, "the packages don't load: "+err.Error(), http.StatusConflict)
		return
	}
	var comps []proto.Message
	read := protojson.UnmarshalOptions{Resolver: schema.Types()}
	for _, c := range e.Components {
		mt, err := schema.Types().FindMessageByName(protoreflect.FullName(c.Type))
		if err != nil {
			http.Error(w, fmt.Sprintf("no package defines %s", c.Type), http.StatusBadRequest)
			return
		}
		m := dynamicpb.NewMessage(mt.Descriptor())
		if len(c.Value) > 0 {
			if err := read.Unmarshal(c.Value, m); err != nil {
				http.Error(w, fmt.Sprintf("%s: %v", c.Type, err), http.StatusBadRequest)
				return
			}
		}
		comps = append(comps, m)
	}
	src, err := os.ReadFile(s.path())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	block, err := worldfile.Format(e.ID, comps, schema.Types(), unchanged(src, e.ID, comps, schema)...)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	out, err := apply(src, block, e)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.save(w, out)
}

// unchanged returns, for each new component the entity already had at the
// same place, the comments above it and, if its values are the same, its
// text in the file, so a save leaves what the author didn't touch as it
// was.
func unchanged(src []byte, id string, comps []proto.Message, schema *core.Schema) []worldfile.Part {
	blocks, err := worldfile.Blocks(src)
	if err != nil {
		return nil
	}
	b, ok := worldfile.Find(blocks, id)
	if !ok {
		return nil
	}
	text := string(src[b.Start:b.End])
	old := &corepb.Entity{}
	open, end := strings.IndexByte(text, '{'), strings.LastIndexByte(text, '}')
	if open < 0 || end <= open {
		return nil
	}
	if err := (prototext.UnmarshalOptions{Resolver: schema.Types()}).Unmarshal([]byte(text[open+1:end]), old); err != nil {
		return nil
	}
	texts := worldfile.Components(text)
	if len(texts) != len(old.GetComponent()) {
		return nil
	}
	kept := make([]worldfile.Part, len(comps))
	for i, c := range comps {
		if i >= len(texts) {
			break
		}
		a := old.GetComponent()[i]
		mt, err := schema.Types().FindMessageByURL(a.GetTypeUrl())
		if err != nil || mt.Descriptor().FullName() != c.ProtoReflect().Descriptor().FullName() {
			continue
		}
		kept[i].Lead = texts[i].Lead
		m := dynamicpb.NewMessage(mt.Descriptor())
		if err := (proto.UnmarshalOptions{Resolver: schema.Types()}).Unmarshal(a.GetValue(), m); err == nil && proto.Equal(m, c) {
			kept[i].Text = texts[i].Text
		}
	}
	return kept
}

// save writes the file whole, through a temporary file, so a crash never
// leaves half a world; then answers with the world as it now reads.
func (s *Server) save(w http.ResponseWriter, src []byte) {
	if err := writeFile(s.path(), src); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out, err := s.read()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, out)
}

func writeFile(path string, b []byte) error {
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".world-*.textproto")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), mode)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
