// Command world changes a world's files for its author. Today it has one
// command:
//
//	world add-package -world worlds/mine path/to/package
//
// copies a component package into the world's components/ directory (if
// it isn't there already) and puts the package's chain systems in the
// world's chains.textproto, where the package's places say, or at the
// front of each chain. The file is the only order the engine reads: move
// a system anywhere afterwards and it stays there.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"hotel-bellweather/components"
	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/game"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "add-package" {
		usage()
	}
	flags := flag.NewFlagSet("add-package", flag.ExitOnError)
	world := flags.String("world", "", "The world's directory, with its world.textproto")
	flags.Usage = usage
	_ = flags.Parse(os.Args[2:])
	if *world == "" || flags.NArg() != 1 {
		usage()
	}
	if err := addPackage(os.Stdout, *world, flags.Arg(0)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `Usage: world add-package -world <world dir> <package dir>

Copies the package into the world's components/ (unless it is one of them
already) and puts its chain systems into the world's chains.textproto.
`)
	os.Exit(2)
}

// addPackage adds the package in dir to the world, and reports what it did
// to out.
func addPackage(out io.Writer, world, dir string) error {
	if !core.IsWorld(world) {
		return fmt.Errorf("%s has no world.textproto for this engine", world)
	}
	src, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if st, err := os.Stat(src); err != nil || !st.IsDir() {
		return fmt.Errorf("%s isn't a package directory", dir)
	}
	name := filepath.Base(src)
	dst := filepath.Join(world, "components", name)
	copied := false
	switch st, err := os.Stat(dst); {
	case err == nil && sameDir(st, src):
		// Already the world's own: only its chains need placing.
	case err == nil:
		return fmt.Errorf("the world already has a package called %s; to place its chain systems, run this with %s", name, dst)
	case errors.Is(err, fs.ErrNotExist):
		if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
			_ = os.RemoveAll(dst)
			return fmt.Errorf("copying %s: %w", dir, err)
		}
		copied = true
		fmt.Fprintf(out, "Copied %s to %s\n", dir, dst)
	default:
		return err
	}
	undo := func() {
		if copied {
			_ = os.RemoveAll(dst)
		}
	}

	p, err := core.PlaceChains(components.Std(), os.DirFS(world), name)
	if err != nil {
		undo()
		return err
	}
	chains := filepath.Join(world, core.ChainsFile)
	old, _ := os.ReadFile(chains)
	if len(p.Placed) == 0 {
		fmt.Fprintf(out, "%s has nothing to add to %s.\n", name, chains)
	} else if !bytes.Equal(old, p.Chains) {
		if err := writeFile(chains, p.Chains); err != nil {
			undo()
			return err
		}
		fmt.Fprintf(out, "Wrote %s:\n", chains)
		for _, l := range p.Placed {
			fmt.Fprintf(out, "  %s\n", l)
		}
	}
	for _, w := range p.Warnings {
		fmt.Fprintf(out, "Warning: %s\n", w)
	}
	if _, _, err := game.Compile(world); err != nil {
		return fmt.Errorf("the package is added, but the world doesn't load:\n%w", err)
	}
	fmt.Fprintln(out, "The world loads.")
	return nil
}

func sameDir(st fs.FileInfo, path string) bool {
	other, err := os.Stat(path)
	return err == nil && os.SameFile(st, other)
}

// writeFile replaces a file by writing a new one beside it and renaming it
// over the old, so a failed write leaves the old file as it was.
func writeFile(name string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), name)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
