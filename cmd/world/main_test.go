package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Adding the weather package to a copy of its world without it copies the
// package and writes the chain its places give.
func TestAddPackage(t *testing.T) {
	src := "../../internal/core/testdata/weather"
	world := filepath.Join(t.TempDir(), "weather")
	if err := os.CopyFS(world, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"chains.textproto", "components/weather"} {
		if err := os.RemoveAll(filepath.Join(world, f)); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := addPackage(&out, world, filepath.Join(src, "components", "weather")); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	got, err := os.ReadFile(filepath.Join(world, "chains.textproto"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `systems: ["fog", "fire", "dark room", "look"]`) {
		t.Errorf("chains.textproto:\n%s", got)
	}
	if !strings.Contains(out.String(), "The world loads.") {
		t.Errorf("output:\n%s", out.String())
	}

	// Again, from the world's own copy: nothing changes.
	out.Reset()
	if err := addPackage(&out, world, filepath.Join(world, "components", "weather")); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(filepath.Join(world, "chains.textproto")); string(again) != string(got) {
		t.Errorf("the second run changed the file:\n%s", again)
	}
	// From elsewhere, it won't overwrite the world's package.
	if err := addPackage(&out, world, filepath.Join(src, "components", "weather")); err == nil {
		t.Error("it replaced the world's own package")
	}
}
