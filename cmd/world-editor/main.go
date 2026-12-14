// Command world-editor serves the local world editor for one world folder:
//
//	world-editor -world worlds/hotel
//
// then open http://localhost:4000. Edits stay in memory until Save, which
// writes only when the whole world loads.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"syscall"
	"time"

	"hotel-bellweather/internal/editor"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	dir := flag.String("world", "worlds/hotel", "world folder to edit")
	addr := flag.String("addr", "127.0.0.1:4000", "address to serve the editor on")
	author := flag.String("author", defaultAuthor(), "name recorded on text you write")
	flag.Parse()

	ws, err := editor.Open(*dir, *author)
	if err != nil {
		return fmt.Errorf("open %s: %w", *dir, err)
	}
	defer func() { _ = ws.Close() }()
	if s, err := ws.State(); err == nil && s.Problem != "" {
		log.Printf("warning: the world doesn't load yet: %s", s.Problem)
	}

	srv := &http.Server{Addr: *addr, Handler: editor.Handler(ws), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Shutdown waits for requests in flight, such as a save, before the
	// workspace closes.
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	fmt.Printf("Editing %s at http://localhost%s\n", *dir, port(*addr))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	return nil
}

func port(addr string) string {
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			return addr[i:]
		}
	}
	return ""
}

func defaultAuthor() string {
	if name := os.Getenv("BELLWEATHER_AUTHOR"); name != "" {
		return name
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return "author"
}
