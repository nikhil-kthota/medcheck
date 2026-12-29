package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medcheck/engine"
)

func TestAskWithoutOllamaIsAClearError(t *testing.T) {
	e, err := engine.New("")
	if err != nil {
		t.Fatal(err)
	}
	e.AI.URL = "http://127.0.0.1:1"
	post := func(path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		routes(e).ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return w
	}
	w := post("/api/ask", `{"medicines":["Crocin"],"question":"I took too many tablets"}`)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "Ollama") || !strings.Contains(w.Body.String(), "112") {
		t.Errorf("ask: %d %s", w.Code, w.Body)
	}
	if w := post("/api/urgent", `{"question":"I took too many tablets"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "112") {
		t.Errorf("urgent: %d %s", w.Code, w.Body)
	}
	if w := post("/api/check", `{"medicines":[]}`); w.Code != 400 {
		t.Errorf("empty check: %d", w.Code)
	}
}

func TestCacheIsTrimmedOldestFirst(t *testing.T) {
	dir := t.TempDir()
	for i, n := range []string{"old", "mid", "new"} {
		f := filepath.Join(dir, n)
		os.WriteFile(f, make([]byte, 100), 0o644)
		when := time.Now().Add(time.Duration(i-5) * time.Hour)
		os.Chtimes(f, when, when)
	}
	if err := (&engine.Engine{CacheDir: dir}).TrimCache(200); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 2 || left[0].Name() != "mid" || left[1].Name() != "new" {
		t.Errorf("left %v", left)
	}
}

func TestAtMostLetsRequestsThroughAgain(t *testing.T) {
	h := atMost(1, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	for range 3 {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", nil))
		if w.Code != 204 {
			t.Fatalf("got %d", w.Code)
		}
	}
}
