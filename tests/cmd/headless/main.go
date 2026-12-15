// A terminal runner for the test-owned client, useful for two-person playtests.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"hotel-bellweather/internal/protocol"
	"hotel-bellweather/tests/client"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

func main() {
	url := flag.String("url", "ws://127.0.0.1:3000/ws", "Server WebSocket URL")
	name := flag.String("name", "Visitor", "Temporary display name")
	token := flag.String("token", "", "Private reconnect token (optional)")
	flag.Parse()
	if err := run(*url, *name, *token); err != nil {
		log.Fatal(err)
	}
}

func run(url, name, token string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, err := client.Dial(ctx, url)
	if err != nil {
		return err
	}
	defer c.Close()
	requestCtx, timeout := context.WithTimeout(ctx, 5*time.Second)
	var v protocol.SessionView
	if token == "" {
		v, err = c.Login(requestCtx, name)
	} else {
		v, err = c.Resume(requestCtx, token)
	}
	timeout()
	if err != nil {
		return err
	}
	fmt.Printf("Logged in as %s.\n", v.Name)
	if v.Token != "" {
		fmt.Printf("Private reconnect token (keep it private): %s\n", v.Token)
	}
	if v.Game != nil {
		fmt.Printf("Restored game %s in %s.\n", v.Game.Code, v.Game.Room.ID)
	}
	var worlds []string
	for _, w := range v.Worlds {
		worlds = append(worlds, w.ID+" ("+w.Name+")")
	}
	fmt.Printf("Worlds: %s.\n", strings.Join(worlds, ", "))
	fmt.Println("Start Game: /create [WORLD]. Join Game: /join CODE. Also /sync and /quit; game commands include help and start.")
	var printMu sync.Mutex
	printEvents := func() {
		printMu.Lock()
		defer printMu.Unlock()
		for _, e := range c.DrainEvents() {
			fmt.Printf("[%s] %s\n", e.Stream, e.Text)
		}
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				printEvents()
			}
		}
	}()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 1024), 8192)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if line == "/quit" {
			break
		}
		rctx, stop := context.WithTimeout(ctx, 5*time.Second)
		switch {
		case line == "/create" || strings.HasPrefix(line, "/create "):
			v, err = c.CreateIn(rctx, strings.TrimSpace(strings.TrimPrefix(line, "/create")))
		case strings.HasPrefix(line, "/join "):
			v, err = c.Join(rctx, strings.TrimSpace(strings.TrimPrefix(line, "/join ")))
		case line == "/sync":
			v, err = c.Sync(rctx)
		default:
			v, err = c.Command(rctx, line)
		}
		stop()
		printEvents()
		if err != nil {
			fmt.Printf("[command] %v\n", err)
			continue
		}
		if strings.HasPrefix(line, "/create") || strings.HasPrefix(line, "/join ") {
			fmt.Printf("Invite code: %s\n", v.Game.Code)
		}
		if line == "/sync" {
			data, _ := json.MarshalIndent(v, "", "  ")
			fmt.Println(string(data))
		}
	}
	return scanner.Err()
}
