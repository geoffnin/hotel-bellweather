// Command editor serves the world editor for one world: its web page and
// an API that reads the world's files and writes world.textproto back one
// entity at a time. It listens on localhost only.
package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"

	"hotel-bellweather/components"
	"hotel-bellweather/internal/core"
	"hotel-bellweather/internal/editor"
)

func main() {
	world := flag.String("world", "worlds/hotel", "The world's directory: its world.textproto and components/")
	addr := flag.String("addr", "127.0.0.1:4000", "Address to listen on")
	ui := flag.String("ui", "editor/dist", "The editor's built web page (npm run build in editor/); empty for the API alone")
	std := flag.String("std", "components/std", "The standard packages' directory, read afresh so changes to their card.tsx show at once; if it is missing, the ones built into the editor")
	container := flag.Bool("container", false, "Running in a container whose port is published on the host's loopback only, so any -addr is allowed")
	flag.Parse()
	if !core.IsWorld(*world) {
		log.Fatalf("%s isn't a world: it needs a %s that says it is a bellweather.core.v1.World", *world, core.WorldFile)
	}
	dir, err := filepath.Abs(*world)
	if err != nil {
		log.Fatal(err)
	}
	s := &editor.Server{Dir: dir, Std: components.Std()}
	if st, err := os.Stat(*std); err == nil && st.IsDir() {
		s.Std = os.DirFS(*std)
	}
	if *ui != "" {
		if st, err := os.Stat(filepath.Join(*ui, "index.html")); err == nil && !st.IsDir() {
			s.UI = os.DirFS(*ui)
		} else {
			log.Printf("no built page in %s: serving the API alone (run npm run build in editor/, or npm run dev)", *ui)
		}
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		log.Fatal(err)
	}
	if ip := net.ParseIP(host); !*container && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		log.Fatalf("the editor writes your files, so it listens on localhost only, not %s", host)
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("editing %s at http://%s", dir, l.Addr())
	log.Fatal(http.Serve(l, s.Handler()))
}
