package editor

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	worldpb "hotel-bellweather/internal/world/worldpbv2"
)

// dist holds the built UI (editor/, built with npm into this folder). A
// checkout without it still builds and tests; the page then says how to
// build it.
//
//go:embed all:dist
var dist embed.FS

// maxBody caps a request. The largest requests carry every entity once (a
// batch edit of all rows, or undoing the delete of all rows), and the world
// file is capped at maxFile as textproto, so this leaves room for JSON's
// extra quoting and escapes. A delete whose undo would not fit is refused.
var maxBody = 8 * maxFile // a var so tests can lower it

// Handler serves the UI and its API for one workspace.
func Handler(w *Workspace) http.Handler {
	mux := http.NewServeMux()
	schema := BuildSchema()
	// Entity changes carry the revision the client last saw, so a second
	// tab can't overwrite edits it never loaded. writes keeps the check and
	// the change together.
	var writes sync.Mutex
	fresh := func(next http.HandlerFunc) http.HandlerFunc {
		return func(rw http.ResponseWriter, r *http.Request) {
			writes.Lock()
			defer writes.Unlock()
			if h := r.Header.Get("X-Bellweather-Revision"); h != "" {
				if rev, err := strconv.Atoi(h); err != nil || rev != w.Revision() {
					respond(rw, w, ErrStale)
					return
				}
			}
			next(rw, r)
		}
	}
	mux.HandleFunc("GET /api/schema", func(rw http.ResponseWriter, _ *http.Request) { writeJSON(rw, http.StatusOK, schema) })
	mux.HandleFunc("GET /api/state", func(rw http.ResponseWriter, _ *http.Request) { respond(rw, w, nil) })
	// PUT replaces entities, all or none: one edit, or a batch edit across
	// selected rows. restore is undo or redo: put versions back exactly.
	mux.HandleFunc("PUT /api/entities", fresh(func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Entities []json.RawMessage `json:"entities"`
			Restore  bool              `json:"restore"`
		}
		if !decode(rw, r, &req) {
			return
		}
		es := make([]*worldpb.Entity, len(req.Entities))
		for i, raw := range req.Entities {
			e, err := decodeEntity(raw)
			if err != nil {
				fail(rw, http.StatusBadRequest, err)
				return
			}
			es[i] = e
		}
		if req.Restore {
			respond(rw, w, w.Restore(es...))
			return
		}
		respond(rw, w, w.Update(es...))
	}))
	// POST creates an entity from a template, or with restore puts deleted
	// entities back (undo), all or none.
	mux.HandleFunc("POST /api/entities", fresh(func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			NewEntity
			Restore []struct {
				Index  int             `json:"index"`
				Entity json.RawMessage `json:"entity"`
			} `json:"restore"`
		}
		if !decode(rw, r, &req) {
			return
		}
		if req.Restore != nil {
			rs := make([]Removed, len(req.Restore))
			for i, x := range req.Restore {
				e, err := decodeEntity(x.Entity)
				if err != nil {
					fail(rw, http.StatusBadRequest, err)
					return
				}
				rs[i] = Removed{Index: x.Index, Entity: e}
			}
			respond(rw, w, w.Insert(rs...))
			return
		}
		_, err := w.Create(req.NewEntity)
		respond(rw, w, err)
	}))
	// POST /api/entities/move puts an entity at another place in the file.
	mux.HandleFunc("POST /api/entities/move", fresh(func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
			To int    `json:"to"`
		}
		if !decode(rw, r, &req) {
			return
		}
		_, err := w.Move(req.ID, req.To)
		respond(rw, w, err)
	}))
	// POST /api/entities/delete removes entities, all or none, and returns
	// them so they can be put back.
	mux.HandleFunc("POST /api/entities/delete", fresh(func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			IDs []string `json:"ids"`
		}
		if !decode(rw, r, &req) {
			return
		}
		// Undo sends the removed entities back in one request; don't delete
		// what that request couldn't carry.
		var out []restoreItem
		_, err := w.DeleteIf(func(rs []Removed) error {
			var err error
			out, err = undoBody(rs)
			return err
		}, req.IDs...)
		if err != nil {
			respond(rw, w, err)
			return
		}
		s, err := w.State()
		if err != nil {
			fail(rw, http.StatusInternalServerError, err)
			return
		}
		writeJSON(rw, http.StatusOK, map[string]any{"state": s, "removed": out})
	}))
	// GET /api/text?id=a&id=b shows entities as world.textproto holds them.
	mux.HandleFunc("GET /api/text", func(rw http.ResponseWriter, r *http.Request) {
		text, err := w.Text(r.URL.Query()["id"]...)
		if err != nil {
			fail(rw, status(err), err)
			return
		}
		rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = rw.Write(text)
	})
	// GET /api/dialogue?file= reads a dialogue file's working copy.
	mux.HandleFunc("GET /api/dialogue", func(rw http.ResponseWriter, r *http.Request) {
		d, err := w.Dialogue(r.URL.Query().Get("file"))
		if err != nil {
			fail(rw, status(err), err)
			return
		}
		data, err := marshal.Marshal(d)
		if err != nil {
			fail(rw, http.StatusInternalServerError, err)
			return
		}
		writeJSON(rw, http.StatusOK, map[string]any{"dialogue": json.RawMessage(data)})
	})
	// PUT /api/dialogue replaces a dialogue file's working copy; restore is
	// undo or redo.
	mux.HandleFunc("PUT /api/dialogue", fresh(func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			File     string          `json:"file"`
			Dialogue json.RawMessage `json:"dialogue"`
			Restore  bool            `json:"restore"`
		}
		if !decode(rw, r, &req) {
			return
		}
		d := &worldpb.Dialogue{}
		if err := unmarshal.Unmarshal(req.Dialogue, d); err != nil {
			fail(rw, http.StatusBadRequest, err)
			return
		}
		if req.Restore {
			respond(rw, w, w.RestoreDialogue(req.File, d))
			return
		}
		respond(rw, w, w.UpdateDialogue(req.File, d))
	}))
	// POST /api/dialogue/new makes an empty dialogue file, saved with the
	// rest.
	mux.HandleFunc("POST /api/dialogue/new", fresh(func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			File string `json:"file"`
		}
		if !decode(rw, r, &req) {
			return
		}
		respond(rw, w, w.NewDialogue(req.File))
	}))
	// POST /api/hear tries a phrase on the NPC who speaks a dialogue file
	// and says which topic it heard, and why.
	mux.HandleFunc("POST /api/hear", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			File   string   `json:"file"`
			Phrase string   `json:"phrase"`
			Known  []string `json:"known"`
			All    bool     `json:"all"`
		}
		if !decode(rw, r, &req) {
			return
		}
		h, err := w.Hear(req.File, req.Phrase, req.Known, req.All)
		if err != nil {
			fail(rw, status(err), err)
			return
		}
		writeJSON(rw, http.StatusOK, h)
	})
	// GET /api/dialogue/text?file= shows a dialogue file as Save writes it.
	mux.HandleFunc("GET /api/dialogue/text", func(rw http.ResponseWriter, r *http.Request) {
		text, err := w.DialogueText(r.URL.Query().Get("file"))
		if err != nil {
			fail(rw, status(err), err)
			return
		}
		rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = rw.Write(text)
	})
	// GET /api/placement suggests plots for unplaced rooms; it changes nothing.
	mux.HandleFunc("GET /api/placement", func(rw http.ResponseWriter, _ *http.Request) {
		writeJSON(rw, http.StatusOK, map[string]any{"plots": w.Placement()})
	})
	(&playtest{}).routes(mux, w)
	(&bots{}).routes(mux, w)
	mux.HandleFunc("POST /api/save", func(rw http.ResponseWriter, _ *http.Request) { respond(rw, w, w.Save()) })
	mux.HandleFunc("POST /api/revert", func(rw http.ResponseWriter, _ *http.Request) { respond(rw, w, w.Revert()) })
	ui, _ := fs.Sub(dist, "dist")
	files := http.FileServerFS(ui)
	mux.HandleFunc("GET /", func(rw http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(ui, "index.html"); err != nil {
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(rw, notBuilt)
			return
		}
		files.ServeHTTP(rw, r)
	})
	return guard(mux)
}

const notBuilt = `<!doctype html><meta charset="utf-8"><title>World editor</title>
<p style="font:15px system-ui;margin:3em">This editor binary was built without its UI.
Run <code>make editor</code>, or <code>npm run build</code> in <code>editor/</code> and rebuild.</p>`

// guard keeps other websites out. The editor writes files, so a page on
// another origin must not be able to drive it: requests must name a loopback
// host (against DNS rebinding), and writes must come from the editor's own
// origin with its header, which a cross-site form can't send.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if !loopback(r.Host) {
			http.Error(rw, "the world editor only answers on localhost", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("X-Bellweather-Editor") != "1" {
				http.Error(rw, "missing editor header", http.StatusForbidden)
				return
			}
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || u.Host != r.Host {
					http.Error(rw, "cross-origin request refused", http.StatusForbidden)
					return
				}
			}
		}
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		rw.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		next.ServeHTTP(rw, r)
	})
}

func loopback(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// respond answers a change with the new state, or with the error and the
// state, so the UI always shows what the working copy holds.
func respond(rw http.ResponseWriter, w *Workspace, err error) {
	s, serr := w.State()
	if serr != nil {
		fail(rw, http.StatusInternalServerError, serr)
		return
	}
	if err != nil {
		writeJSON(rw, status(err), map[string]any{"error": err.Error(), "state": s})
		return
	}
	writeJSON(rw, http.StatusOK, s)
}

func status(err error) int {
	if errors.Is(err, ErrNotFound) {
		return http.StatusNotFound
	}
	if errors.Is(err, ErrStale) {
		return http.StatusConflict
	}
	if errors.Is(err, errTooLargeToUndo) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusUnprocessableEntity
}

func fail(rw http.ResponseWriter, code int, err error) {
	writeJSON(rw, code, map[string]any{"error": err.Error()})
}

func writeJSON(rw http.ResponseWriter, code int, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(code)
	_ = json.NewEncoder(rw).Encode(v)
}

// decode reads a JSON request body of at most maxBody bytes into v, or
// answers with the error and returns false.
func decode(rw http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, int64(maxBody))).Decode(v)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		fail(rw, http.StatusRequestEntityTooLarge, fmt.Errorf("request exceeds %d bytes", maxBody))
	case err != nil:
		fail(rw, http.StatusBadRequest, err)
	default:
		return true
	}
	return false
}

// restoreItem is one deleted entity as the client gets it and sends it back.
type restoreItem struct {
	Index  int             `json:"index"`
	Entity json.RawMessage `json:"entity"`
}

// errTooLargeToUndo refuses a delete whose undo request would exceed maxBody.
var errTooLargeToUndo = errors.New("deleting this many entities at once would be too large to undo; delete fewer")

// undoBody encodes removed entities for the client, and checks that the
// request that puts them back (the same items, reversed) fits in maxBody.
func undoBody(rs []Removed) ([]restoreItem, error) {
	out := make([]restoreItem, len(rs))
	for i, x := range rs {
		entity, err := marshal.Marshal(x.Entity)
		if err != nil {
			return nil, err
		}
		out[i] = restoreItem{Index: x.Index, Entity: entity}
	}
	back := slices.Clone(out)
	slices.Reverse(back)
	body, err := json.Marshal(map[string]any{"restore": back})
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, errTooLargeToUndo
	}
	return out, nil
}
