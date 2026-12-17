// Command playtest runs LLM-driven players through a world: make playtest
// RUN=playtest/runs/quick.textproto. See docs/playtest.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"hotel-bellweather/internal/dialogue"
	"hotel-bellweather/internal/embed"
	"hotel-bellweather/tests/playtest"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

func main() {
	runFile := flag.String("run", "", "Run config (.textproto), e.g. playtest/runs/quick.textproto (required)")
	out := flag.String("out", "playtest-results", "Folder for results; each run gets a subfolder")
	world := flag.String("world", "", "Override the run's world directory")
	groups := flag.Int("groups", 0, "Override the number of groups")
	budget := flag.Float64("budget", 0, "Override the run's budget in US dollars")
	speed := flag.Float64("speed", 0, "Override the clock speed")
	seed := flag.Uint64("seed", 0, "Override the seed, to repeat a run's groups")
	model := flag.String("model", "", "Embedding model directory for NPC dialogue; default finds one, \"none\" matches authored phrasings only")
	flag.Parse()
	if *runFile == "" {
		flag.Usage()
		os.Exit(2)
	}
	cfg, err := playtest.Load(*runFile)
	if err != nil {
		log.Fatal(err)
	}
	r := cfg.Run
	if *world != "" {
		r.World = *world
	}
	if *groups != 0 {
		r.Groups = int32(*groups)
	}
	if *budget != 0 {
		r.Limits.BudgetUsd = *budget
	}
	if *speed != 0 {
		r.ClockSpeed = *speed
	}
	if *seed != 0 {
		r.Seed = *seed
	}
	if err := cfg.Check(); err != nil {
		log.Fatal(err)
	}
	dropped, err := cfg.DropUnavailable()
	for _, d := range dropped {
		log.Printf("skipping %s", d)
	}
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	res, err := playtest.Run(ctx, cfg, playtest.Options{Out: *out, Root: ".", Embedder: loadModel(*model), Commit: commit()})
	stop()
	if res != nil {
		fmt.Printf("Report: %s/report.md\nCost: $%.4f (budget $%.2f)\n", res.Dir, res.CostUSD, r.Limits.BudgetUsd)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func loadModel(dir string) dialogue.Embedder {
	if dir == "none" {
		return nil
	}
	if dir == "" {
		if dir = embed.Locate(); dir == "" {
			log.Printf("no embedding model found: NPCs will match authored phrasings only (run make model)")
			return nil
		}
	}
	m, err := embed.Load(dir)
	if err != nil {
		log.Fatal(err)
	}
	return m
}

func commit() string {
	out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
