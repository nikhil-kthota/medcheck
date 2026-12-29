// Command medcheck finds what official drug labels say about medicine pairs.
//
//	medcheck check "Dolo 650" Combiflam
//	medcheck ask "Can I drink alcohol?" metformin
//	medcheck eval
//	medcheck brands
//	medcheck find "Zerodol SP"
//	medcheck uses 300
//	medcheck build-list <folder with full.csv>
//	medcheck vectors 150
//	medcheck serve
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"medcheck/engine"
)

func main() {
	log.SetFlags(0)
	e, err := engine.New(".cache")
	if err != nil {
		log.Fatal(err)
	}
	e.VectorDir = "vectors"
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	args := os.Args[1:]
	switch {
	case len(args) > 2 && args[0] == "check":
		rep, err := e.Check(ctx, args[1:])
		if err != nil {
			log.Fatal(err)
		}
		out := json.NewEncoder(os.Stdout)
		out.SetEscapeHTML(false)
		out.SetIndent("", "  ")
		if err := out.Encode(rep); err != nil {
			log.Fatal(err)
		}
	case len(args) > 2 && args[0] == "ask":
		rep, err := e.Ask(ctx, args[2:], args[1], 3)
		if err != nil {
			log.Fatal(err)
		}
		out := json.NewEncoder(os.Stdout)
		out.SetEscapeHTML(false)
		out.SetIndent("", "  ")
		if err := out.Encode(rep); err != nil {
			log.Fatal(err)
		}
	case len(args) == 1 && args[0] == "eval":
		if !runEval(ctx, e) {
			os.Exit(1)
		}
	case len(args) == 1 && args[0] == "brands":
		list, err := e.AuditBrands(ctx)
		if err != nil {
			log.Fatal(err)
		}
		for _, b := range list {
			fmt.Printf("%-14s %-12s", b.Brand, b.SourceType)
			for _, in := range b.Ingredients {
				fmt.Printf("  %s -> %s (%d labels", in.Listed, in.Resolved, in.Labels)
				if in.Summary != "" {
					fmt.Printf(", summary: %s", in.Summary)
				}
				fmt.Print(")")
			}
			fmt.Println()
		}
	case len(args) == 2 && args[0] == "uses":
		n, _ := strconv.Atoi(args[1])
		gaps, unchecked := e.AuditUses(ctx, n)
		for _, g := range gaps {
			fmt.Printf("%6d  %s\n", g.Medicines, g.Name)
		}
		fmt.Printf("%d without a use, %d could not be checked\n", len(gaps), unchecked)
	case len(args) == 2 && args[0] == "find":
		for _, it := range e.Search(args[1], "", 8).Items {
			med, _, err := e.Medicine(ctx, it.ID)
			fmt.Printf("%-14s %s [%s] %s err=%v partial=%v\n", it.ID, it.Name, it.Country, med.Source, err, med.Partial)
			for _, p := range med.Parts {
				uses := "-"
				if p.Uses != nil {
					uses = p.Uses.Source + ": " + p.Uses.Text
				}
				fmt.Printf("    %s %s (%s; %s) %s\n", p.Name, p.Strength, p.KnownAs, p.Group, uses)
			}
		}
	case len(args) == 2 && args[0] == "build-list":
		if err := buildList(args[1], "engine/data/medicines.tsv.gz"); err != nil {
			log.Fatal(err)
		}
	case len(args) == 2 && args[0] == "vectors":
		n, _ := strconv.Atoi(args[1])
		done, err := e.BuildVectors(ctx, n)
		fmt.Printf("%d ingredients ready\n", done)
		if err != nil {
			log.Fatal(err)
		}
	case len(args) == 1 && args[0] == "serve":
		serve(ctx, e)
	default:
		log.Fatal("usage: medcheck check <medicine> <medicine>... | ask <question> <medicine>... | eval | brands | find <name> | uses <count> | build-list <folder> | vectors <count> | serve")
	}
}

// A web host sets PORT. Without it the server only answers this computer.
var hosted = os.Getenv("PORT") != ""

const hostedCache = 400 << 20

func serve(ctx context.Context, e *engine.Engine) {
	addr := "127.0.0.1:8090"
	if hosted {
		addr = ":" + os.Getenv("PORT")
		e.OpenFDAKey = os.Getenv("OPENFDA_API_KEY")
		go func() {
			for {
				e.TrimCache(hostedCache)
				time.Sleep(10 * time.Minute)
			}
		}()
	}
	srv := &http.Server{Addr: addr, Handler: routes(e), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()
	log.Printf("listening on http://%s", srv.Addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

const maxMedicines = 12

// atMost turns people away once n requests are running and none finishes soon,
// so a crowd can't use up the server or the free medicine databases.
func atMost(n int, h http.HandlerFunc) http.HandlerFunc {
	slots := make(chan struct{}, n)
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			h(w, r)
		case <-time.After(20 * time.Second):
			w.Header().Set("Retry-After", "30")
			reply(w, 503, map[string]string{"error": "The help desk is busy, so nothing was checked. Try again in a minute."})
		case <-r.Context().Done():
		}
	}
}

func routes(e *engine.Engine) http.Handler {
	mux := http.NewServeMux()
	// The built frontend, when there is one. During development Vite serves it.
	mux.Handle("GET /", http.FileServer(http.Dir("../web/dist")))
	mux.HandleFunc("GET /api/shelf", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, e.Shelf())
	})
	mux.HandleFunc("POST /api/search", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Query   string `json:"query"`
			Country string `json:"country"`
			Limit   int    `json:"limit"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in) != nil || len(in.Query) > 200 {
			reply(w, 400, map[string]string{"error": "Type a shorter name."})
			return
		}
		reply(w, 200, e.Search(in.Query, in.Country, min(max(in.Limit, 1), 200)))
	})
	mux.HandleFunc("POST /api/medicine", atMost(16, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in) != nil {
			reply(w, 400, map[string]string{"error": "Send a medicine."})
			return
		}
		med, ok, err := e.Medicine(r.Context(), in.ID)
		switch {
		case !ok:
			reply(w, 404, map[string]string{"error": "This medicine isn't in the list."})
		case err != nil:
			log.Print("medicine failed: a data source could not be read")
			reply(w, 502, map[string]string{"error": "A medicine database could not be reached. Try again."})
		default:
			reply(w, 200, med)
		}
	}))
	// POST keeps medicine lists out of URLs and logs.
	mux.HandleFunc("POST /api/check", atMost(8, func(w http.ResponseWriter, r *http.Request) {
		names, _, ok := readRequest(w, r)
		if !ok {
			return
		}
		rep, err := e.Check(r.Context(), names)
		if err != nil {
			log.Print("check failed: a data source could not be read")
			reply(w, 502, map[string]string{"error": "A drug data source could not be reached, so nothing was checked. Try again."})
			return
		}
		reply(w, 200, rep)
	}))
	// Label search can be slow, so the page asks this first and shows it at once.
	mux.HandleFunc("POST /api/urgent", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Question string `json:"question"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in) != nil {
			reply(w, 400, map[string]string{"error": "Send a question."})
			return
		}
		reply(w, 200, map[string]string{"urgent": engine.Urgent(in.Question)})
	})
	mux.HandleFunc("POST /api/ask", atMost(4, func(w http.ResponseWriter, r *http.Request) {
		names, question, ok := readRequest(w, r)
		if !ok {
			return
		}
		if question == "" || len(question) > 300 {
			reply(w, 400, map[string]string{"error": "Enter a question of up to 300 characters."})
			return
		}
		rep, err := e.Ask(r.Context(), names, question, 3)
		switch {
		case errors.Is(err, engine.ErrAI):
			log.Print("ask failed: the local AI model is not available")
			msg := "Question search needs Ollama running on this computer. Checking medicines still works."
			if hosted {
				msg = "Question search isn't working right now. Checking medicines still works."
			}
			reply(w, 503, map[string]string{"error": msg, "urgent": rep.Urgent})
		case err != nil:
			log.Print("ask failed: a data source could not be read")
			reply(w, 502, map[string]string{"error": "A drug data source could not be reached. Try again.", "urgent": rep.Urgent})
		default:
			reply(w, 200, rep)
		}
	}))
	return mux
}

// readRequest replies with an error itself when it returns false.
func readRequest(w http.ResponseWriter, r *http.Request) (names []string, question string, ok bool) {
	var in struct {
		Medicines []string `json:"medicines"`
		Question  string   `json:"question"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in) != nil {
		reply(w, 400, map[string]string{"error": "Send a list of medicines."})
		return nil, "", false
	}
	for _, n := range in.Medicines {
		if n = strings.TrimSpace(n); n != "" && len(n) <= 100 {
			names = append(names, n)
		}
	}
	if len(names) == 0 || len(names) > maxMedicines {
		reply(w, 400, map[string]string{"error": fmt.Sprintf("Enter 1 to %d medicines.", maxMedicines)})
		return nil, "", false
	}
	return names, strings.TrimSpace(in.Question), true
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
