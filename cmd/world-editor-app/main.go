// Command world-editor-app is the world editor as one desktop app. It runs
// the same editor server as cmd/world-editor inside the app, on a free
// loopback port, and shows it in a native window (Wails, the system
// webview). Closing the window stops the server.
//
//	world-editor-app                     # asks for the world folder
//	world-editor-app -world worlds/hotel
//
// It is its own Go module so that the game's module, tests and Docker images
// don't need cgo or the webview libraries.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"hotel-bellweather/internal/editor"
)

const title = "Bellweather World Editor"

func main() {
	dir := flag.String("world", "", "world folder to edit (asks when empty)")
	author := flag.String("author", defaultAuthor(), "name recorded on text you write")
	flag.Parse()

	var e editorApp
	e.app = application.New(application.Options{
		Name: title,
		Mac:  application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		// The window loads the editor server's own URL, so the app's asset
		// server has nothing to serve.
		Assets:     application.AssetOptions{Handler: http.NotFoundHandler()},
		ShouldQuit: e.mayLeave, // Cmd+Q and the app menu
		OnShutdown: func() {
			if s := e.srv.Load(); s != nil {
				s.stop()
			}
		},
	})
	e.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		// Dialogs wait for the main thread, so they can't run on it.
		go e.start(*dir, *author)
	})
	if err := e.app.Run(); err != nil {
		log.Fatal(err)
	}
}

// editorApp is the app and, once a world is open, its editor server.
type editorApp struct {
	app *application.App
	srv atomic.Pointer[server]
	win *application.WebviewWindow
	// leaving is set once the user chose to drop unsaved edits.
	leaving atomic.Bool
}

// start opens the world and its window, or says why it can't.
func (e *editorApp) start(dir, author string) {
	s, err := serve(e.app, dir, author)
	if errors.Is(err, errCancelled) {
		e.app.Quit()
		return
	}
	if err != nil {
		// Show doesn't wait for the dialog, so the button quits.
		d := e.app.Dialog.Error().SetTitle(title).SetMessage(err.Error())
		ok := d.AddButton("Quit")
		ok.OnClick(e.app.Quit)
		d.SetDefaultButton(ok).SetCancelButton(ok).Show()
		return
	}
	e.win = e.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  title + " - " + s.name,
		Width:  1440,
		Height: 900,
		URL:    s.url,
	})
	e.win.RegisterHook(events.Common.WindowClosing, func(ev *application.WindowEvent) {
		if !e.mayLeave() {
			ev.Cancel()
		}
	})
	// Stored last, so mayLeave sees win set whenever it sees the server.
	e.srv.Store(s)
}

// mayLeave reports whether the app can close now. With unsaved edits it
// says no and asks instead, since the webview doesn't run the page's own
// beforeunload prompt; choosing to quit then quits.
func (e *editorApp) mayLeave() bool {
	s := e.srv.Load()
	if s == nil || e.leaving.Load() {
		return true
	}
	if st, err := s.ws.State(); err != nil || !st.Dirty {
		return true
	}
	go func() {
		d := e.app.Dialog.Question().
			SetTitle(title).
			SetMessage("You have unsaved changes to " + s.name + ". Quit without saving?").
			AttachToWindow(e.win)
		quit := d.AddButton("Quit without saving")
		quit.OnClick(func() {
			e.leaving.Store(true)
			e.app.Quit()
		})
		stay := d.AddButton("Keep editing")
		d.SetDefaultButton(stay).SetCancelButton(stay).Show()
	}()
	return false
}

var errCancelled = errors.New("no world folder chosen")

// server is the editor server for one world.
type server struct {
	name string // the world folder's name
	ws   *editor.Workspace
	http *http.Server
	url  string
	done chan struct{}
}

// serve opens the world, asking for its folder when dir is empty, and serves
// the editor on a free loopback port.
func serve(app *application.App, dir, author string) (*server, error) {
	if dir == "" {
		var err error
		dir, err = app.Dialog.OpenFile().
			SetTitle("Choose a world folder").
			CanChooseDirectories(true).
			CanChooseFiles(false).
			CanCreateDirectories(false).
			PromptForSingleSelection()
		if err != nil {
			return nil, err
		}
		if dir == "" {
			return nil, errCancelled
		}
	}
	ws, err := editor.Open(dir, author)
	if err != nil {
		return nil, fmt.Errorf("can't open this world folder: %w", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = ws.Close()
		return nil, err
	}
	s := &server{
		name: filepath.Base(filepath.Clean(dir)),
		ws:   ws,
		http: &http.Server{Handler: editor.Handler(ws), ReadHeaderTimeout: 10 * time.Second},
		url:  "http://" + ln.Addr().String() + "/",
		done: make(chan struct{}),
	}
	go func() {
		defer close(s.done)
		if err := s.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Print(err)
		}
	}()
	log.Printf("Editing %s at %s", dir, s.url)
	return s, nil
}

// stop waits for requests in flight, such as a save, then releases the
// world folder.
func (s *server) stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = s.http.Shutdown(ctx)
	<-s.done
	_ = s.ws.Close()
}

func defaultAuthor() string {
	if name := os.Getenv("BELLWEATHER_AUTHOR"); name != "" {
		return name
	}
	// Like `make editor`, which passes git's user name.
	if out, err := exec.Command("git", "config", "user.name").Output(); err == nil {
		if name := strings.TrimSpace(string(out)); name != "" {
			return name
		}
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return "author"
}
