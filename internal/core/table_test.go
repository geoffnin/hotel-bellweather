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

func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
