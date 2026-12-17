package editor

import (
	"fmt"
	"net/http"
	"path/filepath"
)

// editorSettings is what the editor's Settings dialog shows. For now that
// is the AI providers' keys, which the playtest bots use. Keys only go one
// way: the page learns whether each is set, never the key.
type editorSettings struct {
	Providers []botProvider `json:"providers"`
	// EnvFile is where keys are saved, and Problem why there is nowhere.
	EnvFile string `json:"envFile,omitempty"`
	Problem string `json:"problem,omitempty"`
}

func (b *bots) settings(worldDir string) editorSettings {
	setup := b.setup(worldDir)
	s := editorSettings{Providers: setup.Providers, Problem: setup.Problem}
	if setup.Folder != "" {
		s.EnvFile = filepath.Join(filepath.Dir(setup.Folder), ".env")
	}
	return s
}

func (b *bots) settingsRoutes(mux *http.ServeMux, worldDir func() string) {
	type request struct {
		Provider string `json:"provider"`
		Key      string `json:"key"`
	}
	// provider reads the request and finds its provider, with the .env file
	// its key goes in.
	provider := func(rw http.ResponseWriter, r *http.Request, req *request) (botProvider, string, bool) {
		if !decode(rw, r, req) {
			return botProvider{}, "", false
		}
		s := b.settings(worldDir())
		for _, p := range s.Providers {
			if p.Name == req.Provider && s.EnvFile != "" {
				return p, s.EnvFile, true
			}
		}
		fail(rw, http.StatusNotFound, fmt.Errorf("no provider named %q in the playtest folder", req.Provider))
		return botProvider{}, "", false
	}
	mux.HandleFunc("GET /api/settings", func(rw http.ResponseWriter, _ *http.Request) {
		writeJSON(rw, http.StatusOK, b.settings(worldDir()))
	})
	// POST /api/settings/key saves a provider's key to .env, or removes it
	// when empty.
	mux.HandleFunc("POST /api/settings/key", func(rw http.ResponseWriter, r *http.Request) {
		var req request
		p, envFile, ok := provider(rw, r, &req)
		if !ok {
			return
		}
		if err := saveKey(envFile, p.KeyEnv, req.Key); err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		writeJSON(rw, http.StatusOK, b.settings(worldDir()))
	})
	// Connect: the page asks for the approval URL (opened in the system
	// browser by the desktop app), the provider sends the browser back to
	// the callback, and the editor swaps the code for a key.
	mux.HandleFunc("POST /api/settings/connect", func(rw http.ResponseWriter, r *http.Request) {
		var req request
		p, envFile, ok := provider(rw, r, &req)
		if !ok {
			return
		}
		u, err := b.conn.begin(r.Host, p.Name, p.KeyEnv, envFile)
		if err != nil {
			fail(rw, http.StatusUnprocessableEntity, err)
			return
		}
		opened := OpenBrowser != nil && OpenBrowser(u) == nil
		writeJSON(rw, http.StatusOK, map[string]any{"url": u, "opened": opened})
	})
	mux.HandleFunc("GET /api/settings/connect/callback", func(rw http.ResponseWriter, r *http.Request) {
		name, err := b.conn.finish(r.URL.Query().Get("state"), r.URL.Query().Get("code"))
		connectPage(rw, name, err)
	})
}
