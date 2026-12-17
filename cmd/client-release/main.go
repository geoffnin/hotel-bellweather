// Command client-release prepares a desktop client release's update files:
// it copies each resource pack under a content-hashed name, writes
// manifest.textproto naming them, and signs the manifest when
// CLIENT_UPDATE_SIGNING_KEY holds an RSA private key in PEM.
//
// With -server, it also publishes the game server zip for a platform.
//
//	client-release -build 0.4.2 -engine 4.7.2 -frozen 1 -notes notes.txt -out dist \
//	  -server linux-x86_64=server-linux-x86_64.zip fonts.pck app.pck
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"hotel-bellweather/internal/clientupdate"
)

func main() {
	build := flag.String("build", "", "Client build, dot-separated numbers (required)")
	engine := flag.String("engine", "", "Godot version the packs were exported with (required)")
	notesPath := flag.String("notes", "", "File of release notes, one per line")
	out := flag.String("out", "dist", "Directory to write the packs, manifest and signature to")
	frozen := flag.Int("frozen", 0, "FROZEN_VERSION of client/boot/updater.gd the packs need (required, 1 or more)")
	var servers []string
	flag.Func("server", "PLATFORM=ZIP: the game server zip for a platform, such as linux-x86_64=server.zip (repeatable)", func(v string) error {
		if !strings.Contains(v, "=") {
			return fmt.Errorf("want PLATFORM=ZIP, got %q", v)
		}
		servers = append(servers, v)
		return nil
	})
	unsigned := flag.Bool("unsigned", false, "Write no signature, even if a key is set (for local tests)")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: client-release -build B -engine E -frozen N [flags] <pack>... (in load order)")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *build == "" || *engine == "" || *frozen < 1 || flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	var notes []string
	if *notesPath != "" {
		f, err := os.Open(*notesPath)
		if err != nil {
			log.Fatal(err)
		}
		notes, err = clientupdate.ReadNotes(f)
		f.Close()
		if err != nil {
			log.Fatal(err)
		}
	}
	keyPEM := os.Getenv("CLIENT_UPDATE_SIGNING_KEY")
	if keyPEM == "" && !*unsigned {
		log.Fatal("CLIENT_UPDATE_SIGNING_KEY is not set; pass -unsigned for a local test")
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	m, err := clientupdate.Publish(*build, *engine, notes, flag.Args(), *out)
	if err != nil {
		log.Fatal(err)
	}
	m.FrozenVersion = int32(*frozen)
	for _, v := range servers {
		platform, zip, _ := strings.Cut(v, "=")
		if err := clientupdate.AddServer(m, platform, zip, *out); err != nil {
			log.Fatal(err)
		}
	}
	data, err := clientupdate.Marshal(m)
	if err != nil {
		log.Fatal(err)
	}
	manifest := filepath.Join(*out, "manifest.textproto")
	if err := os.WriteFile(manifest, data, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println("wrote", manifest)
	if keyPEM == "" || *unsigned {
		// Don't leave an earlier run's signature beside the new manifest.
		if err := os.Remove(manifest + ".sig"); err != nil && !os.IsNotExist(err) {
			log.Fatal(err)
		}
		return
	}
	key, err := clientupdate.LoadKey([]byte(keyPEM))
	if err != nil {
		log.Fatal(err)
	}
	sig, err := clientupdate.Sign(key, data)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(manifest+".sig", sig, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println("wrote", manifest+".sig")
}
