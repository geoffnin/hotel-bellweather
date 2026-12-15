// Command world-migrate converts a world directory from schema v1 to v2 in
// place: world-migrate -world worlds/hotel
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
	flag.Parse()
	if *dir == "" {
		flag.Usage()
		os.Exit(2)
	}
	files, notes, err := worldmigrate.V1ToV2(*dir)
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
	fmt.Fprintf(os.Stderr, "converted %d files in %s\n", len(files), *dir)
}
