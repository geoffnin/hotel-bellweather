package main

import (
	"context"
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
	// Register before startup: a stop request during startup (such as a wait for the lease)
	// abandons it, and one at any point after "ready" takes the checkpoint path.
	stopping, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	server, err := app.Start(stopping, app.Config{WorldDirectory: *world, Store: store.Config{Project: *project, Database: *database, Deployment: *deployment, LeaseWait: *wait}, Address: *addr})
	if err != nil {
		log.Fatal(err)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"type": "ready", "url": server.URL, "world": server.WorldName})
	select {
	case <-stopping.Done():
	case <-server.Lost():
		log.Print("another server took over this deployment's games; shutting down")
	}
	stop() // A second stop signal now ends the process at once, even mid-shutdown.
	if err := server.Close(); err != nil {
		log.Fatal(err)
	}
}
