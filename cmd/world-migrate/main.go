// Command world-migrate converts a world directory from schema v1 to v2 in
// place: world-migrate -world worlds/hotel
//
// With -place it instead gives every unplotted room of a v2 world a map
// position from the directions of its exits.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"hotel-bellweather/internal/worldmigrate"
)

func main() {
	dir := flag.String("world", "", "World directory to convert in place (required)")
	dry := flag.Bool("n", false, "Print the converted files instead of writing them")
	place := flag.Bool("place", false, "Plot unplaced rooms of a v2 world from their exits")
	flag.Parse()
	if *dir == "" {
		flag.Usage()
		os.Exit(2)
	}
	convert := worldmigrate.V1ToV2
	if *place {
		convert = func(dir string) ([]worldmigrate.File, []string, error) {
			files, placed, err := worldmigrate.Place(dir)
			if err == nil && len(placed) == 0 {
				err = fmt.Errorf("every room in %s already has a plot", dir)
			}
			return files, []string{fmt.Sprintf("placed %d rooms: %v", len(placed), placed)}, err
		}
	}
	files, notes, err := convert(*dir)
	if err != nil {
		log.Fatal(err)
	}
	for _, n := range notes {
		fmt.Fprintln(os.Stderr, "note:", n)
	}
	if *dry {
		for _, f := range files {
			if f.Data == nil {
				fmt.Printf("==> %s (removed) <==\n\n", f.Path)
				continue
			}
			fmt.Printf("==> %s <==\n%s\n", f.Path, f.Data)
		}
		return
	}
	if err := worldmigrate.Write(*dir, files); err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stderr, "wrote %d files in %s\n", len(files), *dir)
}
