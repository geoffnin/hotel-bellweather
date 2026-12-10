package main

import (
	"context"
	"encoding/json"
	"flag"
	"hotel-bellweather/internal/app"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	world := flag.String("world", "", "World directory containing world.json (required)")
	addr := flag.String("addr", "127.0.0.1:3000", "HTTP/WebSocket listener")
	drain := flag.Duration("drain", 15*time.Minute, "On SIGINT or SIGTERM, how long to let connected players finish before closing; a second signal closes at once")
	reconnect := flag.String("reconnect-path", "", "Path on the same host where players who drop during a drain should reconnect (sent in the draining event); default is the usual /ws")
	flag.Parse()
	if *world == "" {
		flag.Usage()
		os.Exit(2)
	}
	// Register before startup so a stop request at any point after "ready" drains.
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	server, err := app.Start(app.Config{WorldDirectory: *world, Address: *addr, ReconnectPath: *reconnect})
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
