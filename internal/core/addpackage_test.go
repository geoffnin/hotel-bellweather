package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"

	"hotel-bellweather/internal/core/corepb"
)

// copyWorld copies a test world to a directory of its own.
func copyWorld(t *testing.T, dir string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), filepath.Base(dir))
	if err := os.CopyFS(out, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	return out
}

// placeAndLoad runs PlaceChains, writes the result and checks the world loads.
func placeAndLoad(t *testing.T, world, pkg string) *Placement {
	t.Helper()
	p, err := PlaceChains(os.DirFS(std), os.DirFS(world), pkg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(world, ChainsFile), p.Chains, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Compile(os.DirFS(std), os.DirFS(world)); err != nil {
		t.Fatalf("the world doesn't load after placing %s: %v\n%s", pkg, err, p.Chains)
	}
	return p
}

func chainsOf(t *testing.T, b []byte) map[string][]string {
	t.Helper()
	c := &corepb.Chains{}
	if err := prototext.Unmarshal(b, c); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, ch := range c.GetChains() {
		out[ch.GetOn()] = ch.GetSystems()
	}
	return out
}

// With no chains file, the package's places rebuild the weather world's
// chain for look from the standard one.
func TestPlaceChainsFromPlaces(t *testing.T) {
	world := copyWorld(t, "testdata/weather")
	if err := os.Remove(filepath.Join(world, ChainsFile)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Compile(os.DirFS(std), os.DirFS(world)); err == nil {
		t.Fatal("the world loads without its chains, so the test proves nothing")
	}
	p := placeAndLoad(t, world, "weather")
	want := []string{"fog", "fire", "dark room", "look"}
	if got := chainsOf(t, p.Chains)["look"]; !slices.Equal(got, want) {
		t.Errorf("look chain = %q, want %q\n%s", got, want, p.Chains)
	}
	if !strings.HasPrefix(string(p.Chains), "# proto-file: ../../proto/bellweather/core/v1/chains.proto\n") {
		t.Errorf("a new chains file starts with its schema header:\n%s", p.Chains)
	}
	if !strings.Contains(string(p.Chains), "# Added with the weather package.") {
		t.Errorf("a new chain says where it came from:\n%s", p.Chains)
	}
	if len(p.Warnings) > 0 {
		t.Errorf("warnings: %q", p.Warnings)
	}
}

// A place puts a system that doesn't take next into the chain too: the
// playground's stripe.
func TestPlaceChainsPlainSystem(t *testing.T) {
	world := copyWorld(t, "../../worlds/playground")
	if err := os.Remove(filepath.Join(world, ChainsFile)); err != nil {
		t.Fatal(err)
	}
	p := placeAndLoad(t, world, "paint")
	want := []string{"sound", "ambient", "dark room", "arrive", "stripe", "remember rooms"}
	if got := chainsOf(t, p.Chains)["entered"]; !slices.Equal(got, want) {
		t.Errorf("entered chain = %q, want %q", got, want)
	}
	if len(p.Placed) != 1 {
		t.Errorf("placed %q, want only stripe", p.Placed)
	}
}

// Placing a package whose systems are already in their chains changes
// nothing, down to the comments.
func TestPlaceChainsTwice(t *testing.T) {
	world := copyWorld(t, "testdata/weather")
	before, err := os.ReadFile(filepath.Join(world, ChainsFile))
	if err != nil {
		t.Fatal(err)
	}
	p := placeAndLoad(t, world, "weather")
	if string(p.Chains) != string(before) || len(p.Placed) > 0 {
		t.Errorf("placed %q and changed the file:\n%s", p.Placed, p.Chains)
	}
}

// Adding to a chain the world already has keeps the file's comments, and
// only touches that chain's list.
func TestPlaceChainsKeepsComments(t *testing.T) {
	world := copyWorld(t, "testdata/weather")
	file := filepath.Join(world, ChainsFile)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	without := strings.Replace(string(before), `"fog", "fire", "dark room", "look"`, `"fog", "dark room", "look"`, 1)
	if without == string(before) {
		t.Fatal("the weather chain isn't the one this test expects")
	}
	if err := os.WriteFile(file, []byte(without), 0o644); err != nil {
		t.Fatal(err)
	}
	p := placeAndLoad(t, world, "weather")
	if string(p.Chains) != string(before) {
		t.Errorf("got\n%s\nwant\n%s", p.Chains, before)
	}
}

// Without a place, a chain system goes to the front; a place that names a
// system the chain doesn't have goes to the front with a warning; a place
// for a system the package doesn't have is an error.
func TestPlaceChainsFallback(t *testing.T) {
	world := copyWorld(t, "testdata/weather")
	if err := os.Remove(filepath.Join(world, ChainsFile)); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(world, "components", "weather", "systems.textproto")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(pkg, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write(`places { system: "fire" after: "smoke" }`)
	p, err := PlaceChains(os.DirFS(std), os.DirFS(world), "weather")
	if err != nil {
		t.Fatal(err)
	}
	// fog has no place: the front. fire's "smoke" isn't there: the front.
	want := []string{"fire", "fog", "dark room", "look"}
	if got := chainsOf(t, p.Chains)["look"]; !slices.Equal(got, want) {
		t.Errorf("look chain = %q, want %q", got, want)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], `no "smoke" to go after`) {
		t.Errorf("warnings = %q", p.Warnings)
	}

	write(`places { system: "fire" last: true }`)
	p, err = PlaceChains(os.DirFS(std), os.DirFS(world), "weather")
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"fog", "dark room", "look", "fire"}
	if got := chainsOf(t, p.Chains)["look"]; !slices.Equal(got, want) {
		t.Errorf("look chain = %q, want %q", got, want)
	}

	write(`places { system: "rain" first: true }`)
	if _, err := PlaceChains(os.DirFS(std), os.DirFS(world), "weather"); err == nil || !strings.Contains(err.Error(), `no system by that name`) {
		t.Errorf("err = %v, want one about rain", err)
	}
	write(`places { system: "fire" on: "entered" first: true }`)
	if _, err := PlaceChains(os.DirFS(std), os.DirFS(world), "weather"); err == nil {
		t.Error("a place for a signal the system isn't on loaded")
	}
	if _, err := PlaceChains(os.DirFS(std), os.DirFS(world), "nothing"); err == nil {
		t.Error("placing a package the world doesn't have worked")
	}
}

// Inserting into a chain keeps comments on its entries, works across
// systems fields written one name each, and reads names the way the
// engine does: escapes, and strings written in pieces (which the
// formatter puts one piece a line).
func TestPlaceChainsEditsInPlace(t *testing.T) {
	for _, c := range []struct{ name, chain, want string }{
		{
			"list with comments",
			`chains {
  on: "look"
  systems: [
    "fog",  # fog first
    # the dark hides the rest
    "dark room",
    "look"
  ]
}
`,
			`chains {
  on: "look"
  systems: [
    "fog",  # fog first
    "fire",
    # the dark hides the rest
    "dark room",
    "look"
  ]
}
`,
		},
		{
			"one name a field",
			`chains {
  on: "look"
  systems: "fog"  # fog first
  # the dark hides the rest
  systems: "dark room"
  systems: "look"
}
`,
			`chains {
  on: "look"
  systems: "fog"  # fog first
  systems: "fire"
  # the dark hides the rest
  systems: "dark room"
  systems: "look"
}
`,
		},
		{
			"escapes and pieces",
			`chains {
  on: "l\u006fok"
  systems: "fog"
  systems: "dark " "room"
  systems: "look"
}
`,
			`chains {
  on: "l\u006fok"
  systems: "fog"
  systems: "fire"
  systems:
    "dark "
    "room"
  systems: "look"
}
`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			world := copyWorld(t, "testdata/weather")
			head := "# proto-file: ../../proto/bellweather/core/v1/chains.proto\n# proto-message: bellweather.core.v1.Chains\n\n"
			if err := os.WriteFile(filepath.Join(world, ChainsFile), []byte(head+c.chain), 0o644); err != nil {
				t.Fatal(err)
			}
			p := placeAndLoad(t, world, "weather")
			if got := strings.TrimPrefix(string(p.Chains), head); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}
