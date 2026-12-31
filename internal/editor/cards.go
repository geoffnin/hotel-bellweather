package editor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

// CardFile is the file in a component package that draws the editor's
// cards for the package's components. It exports one React component per
// component it draws, named like the component's message (StateMachine).
// Components it leaves out get the generic card. It may import the
// package's other .ts and .tsx files, and .css files, which the page
// adds to its styles.
const CardFile = "card.tsx"

// The modules a card may import, which the page hands it: React itself
// and the editor's kit of shared controls.
var hostModules = map[string]string{
	"react":              "react",
	"react/jsx-runtime":  "jsxRuntime",
	"bellweather/editor": "kit",
}

// packageDir is the directory of the package with the name: the world's
// own, which replaces std's, or std's.
func (s *Server) packageDir(name string) (fs.FS, bool) {
	if !validName(name) {
		return nil, false
	}
	if st, err := os.Stat(path.Join(s.Dir, "components", name)); err == nil && st.IsDir() {
		return os.DirFS(path.Join(s.Dir, "components", name)), true
	}
	if s.Std == nil {
		return nil, false
	}
	if st, err := fs.Stat(s.Std, name); err == nil && st.IsDir() {
		sub, err := fs.Sub(s.Std, name)
		return sub, err == nil
	}
	return nil, false
}

func validName(n string) bool {
	return n != "" && !strings.ContainsAny(n, "/\\.") && n != ".."
}

// cards lists the packages with a card file, each with a version that
// changes when any of its card's files changes, so the page knows to
// load the card again.
func (s *Server) cards() map[string]string {
	names := map[string]bool{}
	if s.Std != nil {
		if es, err := fs.ReadDir(s.Std, "."); err == nil {
			for _, e := range es {
				names[e.Name()] = e.IsDir()
			}
		}
	}
	if es, err := os.ReadDir(path.Join(s.Dir, "components")); err == nil {
		for _, e := range es {
			names[e.Name()] = e.IsDir()
		}
	}
	out := map[string]string{}
	for n, dir := range names {
		if !dir {
			continue
		}
		d, ok := s.packageDir(n)
		if !ok {
			continue
		}
		if _, err := fs.Stat(d, CardFile); err != nil {
			continue
		}
		out[n] = version(d)
	}
	return out
}

func version(d fs.FS) string {
	h := sha256.New()
	var files []string
	_ = fs.WalkDir(d, ".", func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() && p != "systems.ts" && (strings.HasSuffix(p, ".tsx") || strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".css")) {
			files = append(files, p)
		}
		return nil
	})
	sort.Strings(files)
	for _, f := range files {
		b, _ := fs.ReadFile(d, f)
		fmt.Fprintf(h, "%s\x00%d\x00", f, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// card answers GET /api/cards/{package}: the package's card file and what
// it imports from its own directory, bundled into one ES module. React
// and the kit come from the page.
func (s *Server) card(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSuffix(r.PathValue("package"), ".js")
	d, ok := s.packageDir(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	js, err := bundleCard(name, d)
	if errors.Is(err, fs.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(js)
}

func bundleCard(name string, d fs.FS) ([]byte, error) {
	src, err := fs.ReadFile(d, CardFile)
	if err != nil {
		return nil, err
	}
	loaders := map[string]api.Loader{".ts": api.LoaderTS, ".tsx": api.LoaderTSX, ".css": api.LoaderJS}
	plugin := api.Plugin{
		Name: "package",
		Setup: func(b api.PluginBuild) {
			b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(a api.OnResolveArgs) (api.OnResolveResult, error) {
				if g, ok := hostModules[a.Path]; ok {
					return api.OnResolveResult{Path: g, Namespace: "host"}, nil
				}
				if !strings.HasPrefix(a.Path, "./") && !strings.HasPrefix(a.Path, "../") {
					return api.OnResolveResult{}, fmt.Errorf("a card can import only react, bellweather/editor and its own package's files, not %q", a.Path)
				}
				// Files are named from the package's directory as "/".
				p := path.Clean(path.Join("/", a.ResolveDir, a.Path))
				if path.Ext(p) == "" {
					for _, ext := range []string{".tsx", ".ts"} {
						if _, err := fs.Stat(d, strings.TrimPrefix(p, "/")+ext); err == nil {
							p += ext
							break
						}
					}
				}
				return api.OnResolveResult{Path: p, Namespace: "pkg"}, nil
			})
			b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "host"}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
				js := fmt.Sprintf("module.exports = globalThis.__bells.%s;", a.Path)
				return api.OnLoadResult{Contents: &js, Loader: api.LoaderJS}, nil
			})
			b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "pkg"}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
				b, err := fs.ReadFile(d, strings.TrimPrefix(a.Path, "/"))
				if err != nil {
					return api.OnLoadResult{}, err
				}
				s := string(b)
				l, ok := loaders[path.Ext(a.Path)]
				if !ok {
					return api.OnLoadResult{}, fmt.Errorf("a card can import only .ts, .tsx and .css files, not %s", a.Path)
				}
				if path.Ext(a.Path) == ".css" {
					// A style sheet goes into the page once, replaced
					// when the card is loaded again.
					key, _ := json.Marshal(path.Join(name, a.Path))
					css, _ := json.Marshal(s)
					s = fmt.Sprintf(`{const k=%s;let e=document.querySelector('style[data-card="'+k+'"]');if(!e){e=document.createElement("style");e.dataset.card=k;document.head.append(e)}e.textContent=%s}`, key, css)
				}
				return api.OnLoadResult{Contents: &s, Loader: l, ResolveDir: path.Dir(a.Path)}, nil
			})
		},
	}
	res := api.Build(api.BuildOptions{
		Stdin:     &api.StdinOptions{Contents: string(src), Loader: api.LoaderTSX, Sourcefile: name + "/" + CardFile, ResolveDir: "/"},
		Bundle:    true,
		Format:    api.FormatESModule,
		Target:    api.ES2022,
		JSX:       api.JSXAutomatic,
		Sourcemap: api.SourceMapInline,
		Plugins:   []api.Plugin{plugin},
		Write:     false,
		LogLevel:  api.LogLevelSilent,
	})
	if len(res.Errors) > 0 {
		var msgs []string
		for _, m := range res.Errors {
			if l := m.Location; l != nil {
				msgs = append(msgs, fmt.Sprintf("%s:%d:%d: %s", l.File, l.Line, l.Column+1, m.Text))
			} else {
				msgs = append(msgs, m.Text)
			}
		}
		return nil, errors.New(strings.Join(msgs, "\n"))
	}
	return res.OutputFiles[0].Contents, nil
}
