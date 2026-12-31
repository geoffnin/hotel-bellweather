package worldfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"hotel-bellweather/components"
	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/core/corepb"
)

// Every world in the repository survives being read entity by entity and
// written back: the blocks are found where the parser finds entities, and
// each formatted block reads back as the same entity.
func TestEveryWorldRoundTrips(t *testing.T) {
	var dirs []string
	for _, pattern := range []string{"../../worlds/*", "../core/testdata/*", "../game/testdata/*"} {
		m, _ := filepath.Glob(pattern)
		dirs = append(dirs, m...)
	}
	n := 0
	for _, dir := range dirs {
		if !core.IsWorld(dir) {
			continue
		}
		n++
		t.Run(filepath.Base(dir), func(t *testing.T) {
			schema, _, err := core.LoadSchema(components.Std(), os.DirFS(dir))
			if err != nil {
				t.Skipf("packages don't load (a test of a load error?): %v", err)
			}
			src, err := os.ReadFile(filepath.Join(dir, core.WorldFile))
			if err != nil {
				t.Fatal(err)
			}
			w := &corepb.World{}
			read := prototext.UnmarshalOptions{Resolver: schema.Types()}
			if err := read.Unmarshal(src, w); err != nil {
				t.Skipf("world doesn't parse: %v", err)
			}
			blocks, err := Blocks(src)
			if err != nil {
				t.Fatal(err)
			}
			if len(blocks) != len(w.GetEntity()) {
				t.Fatalf("found %d blocks, the parser %d entities", len(blocks), len(w.GetEntity()))
			}
			out := src
			for i, e := range w.GetEntity() {
				if blocks[i].ID != e.GetId() {
					t.Fatalf("block %d is %q, entity %q", i, blocks[i].ID, e.GetId())
				}
				var comps []proto.Message
				for _, a := range e.GetComponent() {
					m, err := a.UnmarshalNew()
					if err != nil {
						m2, err2 := anyNew(schema, a.GetTypeUrl(), a.GetValue())
						if err2 != nil {
							t.Fatalf("%s: %v", e.GetId(), err2)
						}
						m = m2
					}
					comps = append(comps, m)
				}
				text, err := Format(e.GetId(), comps, schema.Types())
				if err != nil {
					t.Fatalf("%s: %v", e.GetId(), err)
				}
				back := &corepb.World{}
				if err := read.Unmarshal([]byte(text), back); err != nil {
					t.Fatalf("%s: written block doesn't read back: %v\n%s", e.GetId(), err, text)
				}
				if len(back.GetEntity()) != 1 || !sameEntity(schema, e, back.GetEntity()[0]) {
					t.Fatalf("%s: reads back differently:\n%s", e.GetId(), text)
				}
				if out, err = Replace(out, e.GetId(), text); err != nil {
					t.Fatal(err)
				}
			}
			whole := &corepb.World{}
			if err := read.Unmarshal(out, whole); err != nil {
				t.Fatalf("rewritten file doesn't read: %v", err)
			}
			if err := schema.Check(out); err != nil && schema.Check(src) == nil {
				t.Fatalf("rewritten file doesn't load: %v", err)
			}
		})
	}
	if n < 3 {
		t.Fatalf("found only %d worlds", n)
	}
}

func TestReplaceInsertDeleteKeepTheRest(t *testing.T) {
	src := []byte(`# A comment at the top.
entity {
  id: "a"  # trailing
  component { [x.Y] { s: "}" } }
}

# Between.
entity { id: "b" }
`)
	blocks, err := Blocks(src)
	if err != nil || len(blocks) != 2 || blocks[0].ID != "a" || blocks[1].ID != "b" {
		t.Fatalf("blocks %+v, %v", blocks, err)
	}
	out, err := Replace(src, "a", "entity {\n  id: \"a\"\n}\n")
	if err != nil || !strings.HasPrefix(string(out), "# A comment at the top.\nentity {\n  id: \"a\"\n}\n\n# Between.") {
		t.Fatalf("replace: %q %v", out, err)
	}
	out, err = Insert(out, "a", "entity {\n  id: \"c\"\n}\n")
	if err != nil || !strings.Contains(string(out), "id: \"a\"\n}\nentity {\n  id: \"c\"\n}\n\n# Between.") {
		t.Fatalf("insert: %q %v", out, err)
	}
	out, err = Delete(out, "b")
	if err != nil || strings.Contains(string(out), `"b"`) || !strings.Contains(string(out), "# Between.") {
		t.Fatalf("delete: %q %v", out, err)
	}
}

func TestComponentsFindsEachComponentsText(t *testing.T) {
	block := `entity {
  id: "a"
  # a comment { with a brace
  component { [x.A] { name: "}" } }

  # Two lines
  # of comment.
  component { [x.B] {
    text: "long"
  } }
  component { [x.C] {} } component { [x.D] {} }
}
`
	got := Components(block)
	want := []Part{
		{"  # a comment { with a brace\n", "  component { [x.A] { name: \"}\" } }\n"},
		{"  # Two lines\n  # of comment.\n", "  component { [x.B] {\n    text: \"long\"\n  } }\n"},
		{},
		{},
	}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("component %d: got %q, want %q", i, got[i], want[i])
		}
	}
}
