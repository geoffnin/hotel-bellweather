package core

import (
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// Two goblins share one loot table, whose rarest row names another
// table; scripts read the rows typed, through the field that names it.
func TestTables(t *testing.T) {
	g, _, err := Load(std, "testdata/loot", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ann := g.Join("Ann")
	said(g, ann)
	expect(t, do(g, ann, "kick goblin"), "The goblin drops a ruby (one of 3).")
	expect(t, do(g, ann, "kick other goblin"), "The other goblin drops a ruby (one of 3).")
	expect(t, do(g, ann, "search hoard"), "In the hoard you find a golden crown.")
	expect(t, do(g, ann, "open chest"), "In the chest you find a ruby.")
	// bellweather/rng picks a row by its weight field.
	got := map[string]bool{}
	for range 200 {
		got[do(g, ann, "shake goblin")] = true
	}
	for _, want := range []string{"The goblin drops some copper coins.", "The goblin drops a rusty dagger.", "The goblin drops gem_loot."} {
		if !got[want] {
			t.Errorf("200 shakes never gave %q; got %v", want, got)
		}
	}
}

// lootWorld is the loot world with its world file changed.
func lootWorld(t *testing.T, old, new string) fstest.MapFS {
	t.Helper()
	w := fstest.MapFS{}
	err := fs.WalkDir(os.DirFS("testdata/loot"), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile("testdata/loot/" + p)
		if p == WorldFile {
			if !strings.Contains(string(b), old) {
				t.Fatalf("the world has no %q", old)
			}
			b = []byte(strings.Replace(string(b), old, new, 1))
		}
		w[p] = &fstest.MapFile{Data: b}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestTableLoadErrors(t *testing.T) {
	for _, c := range []struct{ old, new, want string }{
		{`row { [loot.Drop] { pick: "ruby" weight: 1 } }`, `row { [std.names.Names] { name: "x" } }`,
			`gem_loot: Table "": row 1 is a std.names.Names, not a loot.Drop`},
		{`of: "loot.Drop"
    row { [loot.Drop] { pick: "copper" weight: 60 } }`, `of: "loot.Nope"
    row { [loot.Drop] { pick: "copper" weight: 60 } }`,
			`goblin_loot: Table "": of "loot.Nope": no such message`},
		{`row { [loot.Drop] { pick: "dagger" weight: 30 } }`, `row { [loot.Drop] { pick: "sword" weight: 30 } }`,
			`goblin_loot: Drop.pick: no entity "sword"`},
		{`[loot.Drops] { from: "goblin_loot" }`, `[loot.Drops] { from: "copper" }`,
			"goblin: Drops.from: copper needs Table"},
		{`[loot.Drops] { from: "goblin_loot" }`, `[loot.Drops] { from: "dragon_tables" }`,
			"goblin: Drops.from: dragon_tables has 2 tables of loot.Drop: give the table option a name"},
		{`name: "loot"`, `name: "hoard"`,
			`hoard: Hoard.from: dragon_tables has no table "loot" of loot.Drop`},
	} {
		_, _, err := Compile(os.DirFS(std), lootWorld(t, c.old, c.new))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.new, err, c.want)
		}
	}
}

// A table option must name a message the packages define.
func TestTableOptionErrors(t *testing.T) {
	w := lootWorld(t, "", "")
	p := "components/loot/schema.proto"
	w[p] = &fstest.MapFile{Data: []byte(strings.Replace(string(w[p].Data), `of: "loot.Drop" }`, `of: "loot.Row" }`, 1))}
	_, _, err := Compile(os.DirFS(std), w)
	expect(t, errString(err), `Drops.from: table of "loot.Row": no such message in the world's packages`)
}

// The loader's guards go by full names and reach every message.
func TestTableSchemaCases(t *testing.T) {
	schema := "components/loot/schema.proto"
	edit := func(w fstest.MapFS, file, old, new string) {
		if !strings.Contains(string(w[file].Data), old) {
			t.Fatalf("%s has no %q", file, old)
		}
		w[file] = &fstest.MapFile{Data: []byte(strings.Replace(string(w[file].Data), old, new, 1))}
	}

	// A message nested in another can be a table's row.
	w := lootWorld(t, `entity {
  id: "copper"`, `entity {
  id: "purse"
  component { [std.table.Table] { of: "loot.Bag.Coin" row { [loot.Bag.Coin] { weight: 2 } } } }
}
entity {
  id: "copper"`)
	edit(w, schema, "message Kick {", "message Bag {\n  message Coin { int32 weight = 1; }\n}\n\nmessage Kick {")
	if _, _, err := Compile(os.DirFS(std), w); err != nil {
		t.Errorf("a nested row: %v", err)
	}

	// A plain message with a component's short name isn't that component.
	w = lootWorld(t, `[std.table.Table] {
    of: "loot.Drop"
    row { [loot.Drop] { pick: "ruby" weight: 1 } }
    row { [loot.Drop] { pick: "copper" weight: 9 } }`, `[loot.Table] {
    of: "loot.Drop"`)
	edit(w, schema, "message Kick {", "message Table { string of = 1; }\n\nmessage Kick {")
	_, _, err := Compile(os.DirFS(std), w)
	expect(t, errString(err), "loot.Table isn't a component")

	// A table inside a component's Any is checked like any other.
	w = lootWorld(t, `entity {
  id: "copper"`, `entity {
  id: "lamp"
  component { [std.state.StateMachine] { states { name: "off" data {
    [std.table.Table] { of: "loot.Drop" row { [std.names.Names] { name: "x" } } }
  } } } }
}
entity {
  id: "copper"`)
	_, _, err = Compile(os.DirFS(std), w)
	expect(t, errString(err), `lamp: Table "": row 1 is a std.names.Names, not a loot.Drop`)

	// Rows' own fields are checked for the option too.
	w = lootWorld(t, "", "")
	edit(w, schema, "int32 weight = 2;", `int32 weight = 2 [(bellweather.core.v1.table) = { of: "loot.Drop" }];`)
	_, _, err = Compile(os.DirFS(std), w)
	expect(t, errString(err), "Drop.weight: table is for strings")
}

func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
