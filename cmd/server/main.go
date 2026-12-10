package main

import (
	"encoding/json"
	"flag"
	"hotel-bellweather/internal/app"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	world := flag.String("world", "", "World directory containing world.json (required)")
	db := flag.String("db", "./data/hotel.sqlite", "SQLite database file")
	addr := flag.String("addr", "127.0.0.1:3000", "HTTP/WebSocket listener")
	flag.Parse()
	if *world == "" {
		flag.Usage()
		os.Exit(2)
	}
	server, err := app.Start(app.Config{WorldDirectory: *world, Database: *db, Address: *addr})
	if err != nil {
		log.Fatal(err)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"type": "ready", "url": server.URL, "world": server.WorldName})
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	<-signals
	if err := server.Close(); err != nil {
		log.Fatal(err)
	}
}
