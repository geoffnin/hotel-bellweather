package main

import (
	"encoding/json"
	"flag"
	"hotel-bellweather/internal/app"
	"hotel-bellweather/internal/store"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	world := flag.String("world", "", "World directory containing world.json (required)")
	project := flag.String("project", os.Getenv("GOOGLE_CLOUD_PROJECT"), "Google Cloud project for Firestore (default $GOOGLE_CLOUD_PROJECT)")
	database := flag.String("database", "", "Firestore database ID (default \"(default)\")")
	deployment := flag.String("deployment", "local", "Name for this server's games in Firestore, such as production or staging; one server at a time can use a name")
	wait := flag.Duration("lease-wait", store.DefaultLeaseTTL+30*time.Second, "How long to wait for another server using the same deployment to stop")
	addr := flag.String("addr", "127.0.0.1:3000", "HTTP/WebSocket listener")
	flag.Parse()
	if *world == "" || *project == "" {
		flag.Usage()
		os.Exit(2)
	}
	// Register before startup so a stop request at any point after "ready" takes the checkpoint path.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	server, err := app.Start(app.Config{WorldDirectory: *world, Store: store.Config{Project: *project, Database: *database, Deployment: *deployment, LeaseWait: *wait}, Address: *addr})
	if err != nil {
		log.Fatal(err)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"type": "ready", "url": server.URL, "world": server.WorldName})
	<-signals
	if err := server.Close(); err != nil {
		log.Fatal(err)
	}
}
