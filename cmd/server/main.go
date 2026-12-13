package main

import (
	"context"
	"encoding/json"
	"flag"
	"hotel-bellweather/internal/app"
	"hotel-bellweather/internal/embed"
	"hotel-bellweather/internal/world"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	world := flag.String("world", "", "World directory containing world.textproto (required)")
	check := flag.Bool("check", false, "Load and validate the world, print the result as JSON, and exit: status 0 if it loads, 1 if not")
	addr := flag.String("addr", "127.0.0.1:3000", "HTTP/WebSocket listener")
	drain := flag.Duration("drain", 15*time.Minute, "On SIGINT or SIGTERM, how long to let connected players finish before closing; a second signal closes at once")
	model := flag.String("model", "", "Embedding model directory for matching NPC dialogue by meaning; default finds one (see internal/embed.Locate), \"none\" matches authored phrasings only")
	events := flag.String("telemetry-dir", "", "Write the event log (dialogue turns) to this directory; default off")
	reconnect := flag.String("reconnect-path", "", "Path on the same host where players who drop during a drain should reconnect (sent in the draining event); default is the usual /ws")
	flag.Parse()
	if *world == "" {
		flag.Usage()
		os.Exit(2)
	}
	if *check {
		os.Exit(checkWorld(*world))
	}
	// Register before startup so a stop request at any point after "ready" drains.
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	config := app.Config{WorldDirectory: *world, Address: *addr, ReconnectPath: *reconnect, TelemetryDir: *events}
	if embedder := loadModel(*model); embedder != nil {
		config.Embedder = embedder
	}
	server, err := app.Start(config)
	if err != nil {
		log.Fatal(err)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"type": "ready", "url": server.URL, "world": server.WorldName})
	<-signals
	// Games live only in memory, so stopping ends them. Refuse new players and games, and
	// give the connected ones until the drain time or a second signal to wrap up.
	log.Printf("draining: waiting up to %s for %d connected players", *drain, server.Connections())
	ctx, cancel := context.WithTimeout(context.Background(), *drain)
	go func() {
		<-signals
		cancel()
	}()
	if err := server.Drain(ctx); err != nil {
		log.Printf("drain ended early (%v); closing with %d players connected", err, server.Connections())
	}
	cancel()
	server.Close()
}

// loadModel loads the embedding model. A model named on the command line must
// load; a missing default only means NPCs match authored phrasings alone.
func loadModel(dir string) *embed.Model {
	if dir == "none" {
		return nil
	}
	explicit := dir != ""
	if !explicit {
		if dir = embed.Locate(); dir == "" {
			log.Printf("no embedding model found: NPCs will match authored phrasings only (run scripts/fetch-model.sh)")
			return nil
		}
	}
	m, err := embed.Load(dir)
	if err != nil {
		if explicit {
			log.Fatal(err)
		}
		log.Printf("embedding model %s: %v; NPCs will match authored phrasings only", dir, err)
		return nil
	}
	return m
}

// checkWorld reports whether a world loads, for the world editor and CI.
func checkWorld(dir string) int {
	result := map[string]any{"ok": true}
	w, err := world.Load(dir)
	if err != nil {
		result = map[string]any{"ok": false, "error": err.Error()}
	} else {
		result["world"], result["fingerprint"] = w.Name, w.Fingerprint
	}
	if encodeErr := json.NewEncoder(os.Stdout).Encode(result); encodeErr != nil {
		log.Printf("writing the check result: %v", encodeErr)
		return 1
	}
	if err != nil {
		return 1
	}
	return 0
}
