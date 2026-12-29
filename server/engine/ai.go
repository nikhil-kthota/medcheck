package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// AI finds label passages by meaning. It runs in Ollama on this computer, so
// questions and medicine lists stay here. It never writes medical text and never
// changes what Check reports.
type AI struct {
	URL, EmbedModel string
	HTTP            *http.Client
}

func NewAI() *AI {
	return &AI{
		URL:        "http://127.0.0.1:11434",
		EmbedModel: "embeddinggemma",
		HTTP:       &http.Client{Timeout: 3 * time.Minute},
	}
}

// ErrAI means the local model could not be used. The label search still works.
var ErrAI = errors.New("the local AI model is not available")

func (a *AI) post(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.URL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAI, err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 256<<20))
	if err != nil || res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: HTTP %d", ErrAI, res.StatusCode)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%w: %v", ErrAI, err)
	}
	return nil
}

func (a *AI) embed(ctx context.Context, texts []string) ([][]float32, error) {
	var out [][]float32
	for batch := range slices.Chunk(texts, 32) {
		var r struct{ Embeddings [][]float32 }
		if err := a.post(ctx, "/api/embed", map[string]any{"model": a.EmbedModel, "input": batch}, &r); err != nil {
			return nil, err
		}
		if len(r.Embeddings) != len(batch) {
			return nil, fmt.Errorf("%w: wrong number of embeddings", ErrAI)
		}
		out = append(out, r.Embeddings...)
	}
	return out, nil
}

// embedPassages keeps vectors on disk, because labels rarely change. They are
// saved in small groups, so a request that runs out of time is not wasted: the
// next one carries on from there.
func (e *Engine) embedPassages(ctx context.Context, texts []string) ([][]float32, error) {
	var out [][]float32
	for batch := range slices.Chunk(texts, 32) {
		docs := make([]string, len(batch))
		for i, t := range batch {
			docs[i] = "title: none | text: " + t
		}
		sum := sha256.Sum256([]byte(e.AI.EmbedModel + "\x00" + strings.Join(docs, "\x00")))
		name := "vec-" + hex.EncodeToString(sum[:16]) + ".json"
		v := readVectors(e.VectorDir, name, len(docs))
		if v == nil {
			v = readVectors(e.CacheDir, name, len(docs))
		}
		if v == nil {
			var err error
			if v, err = e.AI.embed(ctx, docs); err != nil {
				return nil, err
			}
			if b, err := json.Marshal(v); err == nil && e.CacheDir != "" && os.MkdirAll(e.CacheDir, 0o755) == nil {
				writeCache(filepath.Join(e.CacheDir, name), b)
			}
		}
		out = append(out, v...)
	}
	return out, nil
}

func readVectors(dir, name string, n int) [][]float32 {
	if dir == "" {
		return nil
	}
	var v [][]float32
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || json.Unmarshal(b, &v) != nil || len(v) != n {
		return nil
	}
	return v
}

// BuildVectors prepares the shelf medicines and the n most common ingredients,
// so a server without a graphics card need not. It returns how many it did.
func (e *Engine) BuildVectors(ctx context.Context, n int) (int, error) {
	var ids []string
	for _, it := range e.Shelf() {
		ids = append(ids, it.ID)
	}
	for _, g := range e.common(n) {
		ids = append(ids, "gn:"+g.Name)
	}
	matches := make([]Match, len(ids))
	if err := parallel(len(ids), func(i int) (err error) {
		matches[i], err = e.Resolve(ctx, ids[i])
		return err
	}); err != nil {
		return 0, err
	}
	to := *e
	to.CacheDir = e.VectorDir
	seen := map[string]bool{}
	for _, m := range matches {
		for _, in := range m.Ingredients {
			if seen[in.Name] {
				continue
			}
			seen[in.Name] = true
			list, err := e.passages(ctx, in)
			if err != nil {
				return len(seen), err
			}
			texts := make([]string, len(list))
			for i, p := range list {
				texts[i] = p.Text
			}
			if _, err := to.embedPassages(ctx, texts); err != nil {
				return len(seen), err
			}
		}
	}
	return len(seen), nil
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}
