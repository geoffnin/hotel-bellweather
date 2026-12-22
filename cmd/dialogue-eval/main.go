// Command dialogue-eval runs every NPC's test sentences (tests/<npc>.textproto
// in a world directory) through the dialogue matcher and prints a Markdown
// report. It exits 1 if any regression sentence fails.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/dialogueeval"
	"hotel-bellweather/internal/embed"
	"hotel-bellweather/internal/world"
)

func main() {
	dir := flag.String("world", "worlds/hotel", "World directory")
	model := flag.String("model", embed.Locate(), "Embedding model directory (scripts/fetch-model.sh)")
	summary := flag.String("summary", "", "Also append the report to this file, e.g. $GITHUB_STEP_SUMMARY")
	flag.Parse()
	if core.IsWorld(*dir) {
		// Worlds for the new engine core have no NPC dialogue yet.
		fmt.Printf("%s is a world for the new engine core: no dialogue to evaluate.\n", *dir)
		return
	}
	if *model == "" {
		log.Fatal("no embedding model: run scripts/fetch-model.sh or pass -model")
	}
	m, err := embed.Load(*model)
	if err != nil {
		log.Fatal(err)
	}
	w, err := world.LoadWith(*dir, m)
	if err != nil {
		log.Fatal(err)
	}
	results, err := dialogueeval.Run(w, *dir)
	if err != nil {
		log.Fatal(err)
	}
	report := dialogueeval.Markdown(results)
	failed := dialogueeval.Failed(results)
	if len(failed) > 0 {
		report += fmt.Sprintf("\n**%d regression sentences failed.** Each must reach its question: add examples or near misses, or fix the test.\n", len(failed))
	}
	fmt.Print(report)
	if *summary != "" {
		f, err := os.OpenFile(*summary, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			log.Fatal(err)
		}
		_, err = f.WriteString(report)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			log.Fatal(err)
		}
	}
	if len(failed) > 0 {
		os.Exit(1)
	}
}
