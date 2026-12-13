// Command dialogue-triage reads event log files (or directories of them) and
// prints a Markdown to-do list of dialogue lines NPCs did not understand,
// had to clarify, or answered with little confidence.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"hotel-bellweather/internal/dialogue"
	"hotel-bellweather/internal/dialoguetriage"
	"hotel-bellweather/internal/telemetry"
	"hotel-bellweather/internal/telemetry/telemetrypb"
)

func main() {
	limit := flag.Int("limit", 50, "Most lines to list per table")
	threshold := flag.Float64("threshold", dialogue.DefaultThreshold, "The matcher threshold the logs were made with, for suggestions")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: dialogue-triage [flags] <events.binpb or directory>...")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	var files []string
	for _, arg := range flag.Args() {
		info, err := os.Stat(arg)
		if err != nil {
			log.Fatal(err)
		}
		if !info.IsDir() {
			files = append(files, arg)
			continue
		}
		found, err := filepath.Glob(filepath.Join(arg, "*.binpb"))
		if err != nil {
			log.Fatal(err)
		}
		files = append(files, found...)
	}
	b := dialoguetriage.NewBuilder()
	for _, f := range files {
		if err := telemetry.ReadFile(f, func(e *telemetrypb.Event) error { b.Add(e); return nil }); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Print(b.Report().Markdown(float32(*threshold), *limit))
}
