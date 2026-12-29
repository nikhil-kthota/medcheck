package main

import (
	"net/http/httptest"
	"strings"
	"testing"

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
