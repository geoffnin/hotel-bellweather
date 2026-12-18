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
	"io"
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
	author := flag.String("author", "", "name recorded on text you write (default: BELLWEATHER_AUTHOR, the world's git user.name, or your user name)")
	flag.Parse()

	e := editorApp{asks: make(chan struct{}, 1), answers: make(chan bool, 1), stopping: make(chan struct{})}
	e.app = application.New(application.Options{
		Name: title,
		Mac:  application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		// The window loads the editor server's own URL, so the app's asset
		// server has nothing to serve.
		Assets:     application.AssetOptions{Handler: http.NotFoundHandler()},
		ShouldQuit: e.mayLeave, // Cmd+Q and the app menu
		OnShutdown: func() {
			close(e.stopping) // ends the page's waiting /app/ask
			if s := e.srv.Load(); s != nil {
				s.stop()
			}
		},
	})
	// The webview can't open browser tabs, so the Bots tab's Connect button
	// opens its approval page in the system browser.
	editor.OpenBrowser = e.app.Browser.OpenURL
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
	// leaving is set once the app may close without asking.
	leaving atomic.Bool
	// checking is set while a close waits for the page's answer.
	checking atomic.Bool
	// asks wakes the page's waiting GET /app/ask, and answers carries its
	// reply: true when it has unsaved work. See editor/src/desktop.ts.
	asks     chan struct{}
	answers  chan bool
	stopping chan struct{}
}

// start opens the world and its window, or says why it can't.
func (e *editorApp) start(dir, author string) {
	s, err := serve(e.app, dir, author, e.handler)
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

// mayLeave reports whether the app can close now. Until the page has said
// it holds no unsaved work it says no, asks the page (see handler), and
// closes or asks the user once the page answers. The webview doesn't run the page's own
// beforeunload prompt, which also knows about typing not yet committed from
// a field and edits still on their way to the server.
func (e *editorApp) mayLeave() bool {
	if e.leaving.Load() || e.srv.Load() == nil {
		return true
	}
	if !e.checking.Swap(true) {
		go e.checkThenClose()
	}
	return false
}

func (e *editorApp) checkThenClose() {
	defer e.checking.Store(false)
	s := e.srv.Load()
	// Drop an ask nobody took and an answer that came too late last time.
	select {
	case <-e.asks:
	default:
	}
	select {
	case <-e.answers:
	default:
	}
	e.asks <- struct{}{}
	var unsaved bool
	select {
	case unsaved = <-e.answers:
	case <-time.After(2 * time.Second):
		// The page didn't answer, so it may still hold typing: ask.
		unsaved = true
		log.Print("the editor page didn't answer the close check")
	}
	if st, err := s.ws.State(); err != nil || st.Dirty {
		unsaved = true
	}
	if !unsaved {
		e.quit()
		return
	}
	d := e.app.Dialog.Question().
		SetTitle(title).
		SetMessage("You have unsaved changes to " + s.name + ". Quit without saving?").
		AttachToWindow(e.win)
	d.AddButton("Quit without saving").OnClick(e.quit)
	stay := d.AddButton("Keep editing")
	d.SetDefaultButton(stay).SetCancelButton(stay).Show()
}

func (e *editorApp) quit() {
	e.leaving.Store(true)
	e.app.Quit()
}

// handler is the editor plus the page's side of the close check: GET
// /app/ask waits until a close needs an answer, and POST /app/unsaved
// carries it. Like the editor's own writes they need the editor header,
// which a page on another site can't send.
func (e *editorApp) handler(ws *editor.Workspace) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", editor.Handler(ws))
	fromEditor := func(next http.HandlerFunc) http.HandlerFunc {
		return func(rw http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Bellweather-Editor") != "1" {
				http.Error(rw, "missing editor header", http.StatusForbidden)
				return
			}
			next(rw, r)
		}
	}
	mux.HandleFunc("GET /app/ask", fromEditor(func(rw http.ResponseWriter, r *http.Request) {
		select {
		case <-e.asks:
			rw.WriteHeader(http.StatusOK)
		case <-time.After(25 * time.Second):
			rw.WriteHeader(http.StatusNoContent)
		case <-e.stopping:
			rw.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		}
	}))
	mux.HandleFunc("POST /app/unsaved", fromEditor(func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 8))
		select {
		case e.answers <- string(b) != "no":
		default:
		}
		rw.WriteHeader(http.StatusNoContent)
	}))
	return mux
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
func serve(app *application.App, dir, author string, handler func(*editor.Workspace) http.Handler) (*server, error) {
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
	if author == "" {
		author = defaultAuthor(dir)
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
		http: &http.Server{Handler: handler(ws), ReadHeaderTimeout: 10 * time.Second},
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
// world folder. The wait has no deadline: a save cut off half way would be
// lost, and nothing else stays in flight once the page's /app/ask returns.
func (s *server) stop() {
	_ = s.http.Shutdown(context.Background())
	<-s.done
	_ = s.ws.Close()
}

// defaultAuthor is the name to credit for text written in the world at dir.
func defaultAuthor(dir string) string {
	if name := os.Getenv("BELLWEATHER_AUTHOR"); name != "" {
		return name
	}
	// Like `make editor`, which passes git's user name; the world's own
	// repository decides, not the folder the app was started from.
	if out, err := exec.Command("git", "-C", dir, "config", "user.name").Output(); err == nil {
		if name := strings.TrimSpace(string(out)); name != "" {
			return name
		}
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return "author"
}
