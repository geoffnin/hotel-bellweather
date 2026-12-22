package main

import (
	"context"
	"encoding/json"
	"flag"
	"hotel-bellweather/internal/app"
	"hotel-bellweather/internal/embed"
	"hotel-bellweather/internal/game"
	"hotel-bellweather/internal/world"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	world := flag.String("world", "", "World directory containing world.textproto: the world new games play unless the player picks another")
	worlds := flag.String("worlds", "", "Directory of worlds, one per subdirectory with a world.textproto; players pick one when they start a game")
	check := flag.Bool("check", false, "Load and validate the world, print the result as JSON, and exit: status 0 if it loads, 1 if not")
	addr := flag.String("addr", "127.0.0.1:3000", "HTTP/WebSocket listener")
	drain := flag.Duration("drain", 15*time.Minute, "On SIGINT or SIGTERM, how long to let connected players finish before closing; a second signal closes at once")
	model := flag.String("model", "", "Embedding model directory for matching NPC dialogue by meaning; default finds one (see internal/embed.Locate), \"none\" matches authored phrasings only")
	events := flag.String("telemetry-dir", "", "Write the event log (dialogue turns) to this directory; default off")
	relayURL := flag.String("relay", "", "Relay base URL (https://…) for sharing games with friends online; default off")
	withStdin := flag.Bool("exit-with-stdin", false, "Close at once when standard input closes, so a server started by the desktop client never outlives it")
	flag.Parse()
	more, err := worldDirs(*worlds, *world)
	if err != nil {
		log.Fatal(err)
	}
	if *world == "" && len(more) == 0 {
		flag.Usage()
		os.Exit(2)
	}
	if *check {
		status := 0
		for _, dir := range append([]string{*world}, more...) {
			if dir != "" {
				status = max(status, checkWorld(dir))
			}
		}
		os.Exit(status)
	}
	// Register before startup so a stop request at any point after "ready" drains.
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	config := app.Config{WorldDirectory: *world, Worlds: more, Address: *addr, TelemetryDir: *events, Relay: *relayURL}
	if embedder := loadModel(*model); embedder != nil {
		config.Embedder = embedder
	}
	server, err := app.Start(config)
	if err != nil {
		log.Fatal(err)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"type": "ready", "url": server.URL, "world": server.WorldName})
	if *withStdin {
		go func() {
			// The client holds the other end of the pipe; it closes when the client
			// exits, even if it crashes. A game hosted on a player's computer ends
			// with its client, so there is nothing to drain.
			_, _ = io.Copy(io.Discard, os.Stdin)
			log.Printf("standard input closed: closing")
			server.Close()
			os.Exit(0)
		}()
	}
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

// worldDirs lists the worlds in dir, in name order, leaving out skip.
func worldDirs(dir, skip string) ([]string, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(path, world.ManifestFile)); err != nil || !e.IsDir() {
			continue
		}
		if skip != "" && sameDir(path, skip) {
			continue
		}
		out = append(out, path)
	}
	return out, nil
}

func sameDir(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

// checkWorld reports whether a world loads, for the world editor and CI.
func checkWorld(dir string) int {
	result := map[string]any{"ok": true}
	var err error
	if game.IsCoreWorld(dir) {
		var d *game.Definitions
		if d, _, err = game.CompileCore(dir); err == nil {
			result["world"] = d.World().Name
		}
	} else {
		var w *world.World
		if w, err = world.Load(dir); err == nil {
			result["world"], result["fingerprint"] = w.Name, w.Fingerprint
		}
	}
	if err != nil {
		result = map[string]any{"ok": false, "error": err.Error()}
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
