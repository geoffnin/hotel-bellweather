package main

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

// The author comes from the world's own repository, not from the folder the
// app started in.
func TestDefaultAuthorReadsTheWorldsRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("BELLWEATHER_AUTHOR", "")
	repo := func(name string) string {
		dir := t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", name}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		return dir
	}
	a, b := repo("Ada"), repo("Bea")
	t.Chdir(a)
	if got := defaultAuthor(b); got != "Bea" {
		t.Errorf("defaultAuthor(world in Bea's repo) from Ada's repo = %q, want Bea", got)
	}
	t.Setenv("BELLWEATHER_AUTHOR", "Cy")
	if got := defaultAuthor(b); got != "Cy" {
		t.Errorf("with BELLWEATHER_AUTHOR = %q, want Cy", got)
	}
}

// A close check reaches the page's waiting /app/ask, and its answer comes
// back on answers.
func TestCloseCheckRoundTrip(t *testing.T) {
	e := editorApp{asks: make(chan struct{}, 1), answers: make(chan bool, 1), stopping: make(chan struct{})}
	srv := httptest.NewServer(e.handler(nil))
	defer srv.Close()
	do := func(method, path, body string) int {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("X-Bellweather-Editor", "1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	got := make(chan int)
	go func() { got <- do("GET", "/app/ask", "") }()
	e.asks <- struct{}{}
	if code := <-got; code != http.StatusOK {
		t.Fatalf("GET /app/ask = %d, want 200", code)
	}
	for body, want := range map[string]bool{"yes": true, "no": false} {
		if code := do("POST", "/app/unsaved", body); code != http.StatusNoContent {
			t.Fatalf("POST /app/unsaved = %d", code)
		}
		if unsaved := <-e.answers; unsaved != want {
			t.Errorf("answer %q read as %v", body, unsaved)
		}
	}
	// Without the editor header a page on another site can't answer.
	req, _ := http.NewRequest("POST", srv.URL+"/app/unsaved", strings.NewReader("no"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("POST without the header = %d, want 403", res.StatusCode)
	}
	close(e.stopping)
	if code := do("GET", "/app/ask", ""); code != http.StatusNoContent {
		t.Errorf("GET /app/ask while stopping = %d, want 204", code)
	}
}
