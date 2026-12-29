package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type Engine struct {
	RxNav, OpenFDA, MedlinePlus string
	OpenFDAKey                  string // optional; raises openFDA's daily limit
	CacheDir                    string // empty disables the disk cache
	VectorDir                   string // vectors made ahead with "medcheck vectors"; optional
	HTTP                        *http.Client
	AI                          *AI

	catalog   *catalog
	brands    map[string]Brand
	summaries map[string]summary
	limiter   chan struct{}
}

func New(cacheDir string) (*Engine, error) {
	brands, err := loadBrands()
	if err != nil {
		return nil, err
	}
	cat, err := loadCatalog()
	if err != nil {
		return nil, err
	}
	var list []summary
	if err := json.Unmarshal(summaryData, &list); err != nil {
		return nil, err
	}
	summaries := map[string]summary{}
	for _, l := range list {
		summaries[l.Ingredient] = l
	}
	return &Engine{
		RxNav:       "https://rxnav.nlm.nih.gov/REST",
		OpenFDA:     "https://api.fda.gov/drug/label.json",
		MedlinePlus: "https://connect.medlineplus.gov/service",
		CacheDir:    cacheDir,
		HTTP:        &http.Client{Timeout: 30 * time.Second},
		AI:          NewAI(),
		catalog:     cat,
		brands:      brands,
		summaries:   summaries,
		limiter:     make(chan struct{}, 4),
	}, nil
}

const cacheAge = 7 * 24 * time.Hour

// getJSON returns false for "not found". Every other failure is an error, so a
// network problem can never look like "no warning found".
func (e *Engine) getJSON(ctx context.Context, url string, v any) (bool, error) {
	var file string
	if e.CacheDir != "" {
		sum := sha256.Sum256([]byte(url))
		file = filepath.Join(e.CacheDir, hex.EncodeToString(sum[:16])+".json")
		if st, err := os.Stat(file); err == nil && time.Since(st.ModTime()) < cacheAge {
			if b, err := os.ReadFile(file); err == nil && json.Unmarshal(b, v) == nil {
				return string(b) != "{}", nil
			}
		}
	}
	e.limiter <- struct{}{}
	defer func() { <-e.limiter }()

	var body []byte
	for try := 0; ; try++ {
		var status int
		var err error
		body, status, err = e.fetch(ctx, url)
		if err == nil && status == http.StatusOK {
			break
		}
		if err == nil && status == http.StatusNotFound {
			body = []byte("{}")
			break
		}
		if err == nil {
			err = fmt.Errorf("data source returned HTTP %d", status)
		}
		if try == 2 || ctx.Err() != nil {
			return false, err
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(time.Duration(try+1) * time.Second):
		}
	}
	if err := json.Unmarshal(body, v); err != nil {
		return false, fmt.Errorf("unreadable data source response: %w", err)
	}
	if file != "" && os.MkdirAll(e.CacheDir, 0o755) == nil {
		writeCache(file, body)
	}
	return string(body) != "{}", nil
}

// writeCache writes then renames, so a parallel reader never sees half a file.
func writeCache(file string, body []byte) {
	tmp, err := os.CreateTemp(filepath.Dir(file), "tmp-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(body)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), file) != nil {
		os.Remove(tmp.Name())
	}
}

// TrimCache deletes the oldest files until the cache is no larger than max bytes.
func (e *Engine) TrimCache(max int64) error {
	list, err := os.ReadDir(e.CacheDir)
	if err != nil {
		return err
	}
	var files []os.FileInfo
	var size int64
	for _, d := range list {
		if st, err := d.Info(); err == nil && st.Mode().IsRegular() {
			files = append(files, st)
			size += st.Size()
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().Before(files[j].ModTime()) })
	for _, f := range files {
		if size <= max {
			break
		}
		if err := os.Remove(filepath.Join(e.CacheDir, f.Name())); err != nil {
			return err
		}
		size -= f.Size()
	}
	return nil
}

func (e *Engine) fetch(ctx context.Context, url string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	// Basic auth keeps the key out of the URL, so it can't end up in an error or a cache name.
	if e.OpenFDAKey != "" && strings.HasPrefix(url, e.OpenFDA) {
		req.SetBasicAuth(e.OpenFDAKey, "")
	}
	res, err := e.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	return b, res.StatusCode, err
}

type Status string

const (
	Mentioned   Status = "mentioned"       // a label talks about this pair; read the passage
	NoMention   Status = "no_mention"      // both labels searched, nothing found; not proof of safety
	Incomplete  Status = "incomplete"      // nothing found, but a label or medicine group was missing
	Unavailable Status = "no_labels"       // no official label for either medicine
	Duplicate   Status = "same_ingredient" // both products contain it
)

type Evidence struct {
	LabelOf     string `json:"labelOf"`
	LabelTitle  string `json:"labelTitle"`
	Country     string `json:"country"`
	LabelDate   string `json:"labelDate,omitempty"`
	Section     string `json:"section"`
	Text        string `json:"text"`
	IsSummary   bool   `json:"isSummary"` // our wording, not a quotation
	MatchedOn   string `json:"matchedOn"`
	ViaClass    string `json:"viaClass,omitempty"`
	SaysNoIssue bool   `json:"saysNoIssue"` // the passage may be saying there is no important effect
	URL         string `json:"url"`

	terms []string // every way the passage names the other medicine
}

type Finding struct {
	ProductA      string     `json:"productA"`
	ProductB      string     `json:"productB"`
	IngredientA   string     `json:"ingredientA"`
	IngredientB   string     `json:"ingredientB"`
	Status        Status     `json:"status"`
	MissingLabels []string   `json:"missingLabels,omitempty"`
	UnknownGroups []string   `json:"unknownGroups,omitempty"` // group warnings could not be searched for these
	PartialLists  []string   `json:"partialLists,omitempty"`  // products with ingredients we do not know
	Points        []Point    `json:"points"`                  // plain-language lines; empty means read the evidence
	Evidence      []Evidence `json:"evidence"`
}

type Report struct {
	Matches  []Match   `json:"matches"`
	Findings []Finding `json:"findings"`
}

func (e *Engine) Check(ctx context.Context, names []string) (Report, error) {
	rep := Report{Matches: make([]Match, len(names)), Findings: []Finding{}}
	if err := parallel(len(names), func(i int) (err error) {
		rep.Matches[i], err = e.Resolve(ctx, names[i])
		return err
	}); err != nil {
		return rep, err
	}
	var uniq []Ingredient
	index := map[string]int{}
	for _, m := range rep.Matches {
		for _, in := range m.Ingredients {
			if _, ok := index[in.Name]; !ok {
				index[in.Name] = len(uniq)
				uniq = append(uniq, in)
			}
		}
	}
	labels := make([][]Label, len(uniq))
	if err := parallel(len(uniq), func(i int) (err error) {
		labels[i], err = e.labels(ctx, uniq[i])
		return err
	}); err != nil {
		return rep, err
	}
	for i := range rep.Matches {
		for j := i + 1; j < len(rep.Matches); j++ {
			for _, a := range rep.Matches[i].Ingredients {
				for _, b := range rep.Matches[j].Ingredients {
					f := e.compare(a, b, labels[index[a.Name]], labels[index[b.Name]])
					f.ProductA, f.ProductB = rep.Matches[i].Input, rep.Matches[j].Input
					// An ingredient the list left out was never searched.
					for _, m := range []Match{rep.Matches[i], rep.Matches[j]} {
						if m.Partial {
							f.PartialLists = append(f.PartialLists, m.Input)
						}
					}
					if len(f.PartialLists) > 0 && f.Status == NoMention {
						f.Status = Incomplete
					}
					rep.Findings = append(rep.Findings, f)
				}
			}
		}
	}
	return rep, nil
}

func (e *Engine) compare(a, b Ingredient, la, lb []Label) Finding {
	f := Finding{IngredientA: a.Name, IngredientB: b.Name, Points: []Point{}, Evidence: []Evidence{}}
	if a.Name == b.Name {
		f.Status = Duplicate
		return f
	}
	f.Evidence = append(f.Evidence, e.search(a, b, la)...)
	f.Evidence = append(f.Evidence, e.search(b, a, lb)...)
	for _, x := range []struct {
		in Ingredient
		l  []Label
	}{{a, la}, {b, lb}} {
		if _, ok := e.summaries[x.in.Name]; len(x.l) == 0 && !ok {
			f.MissingLabels = append(f.MissingLabels, x.in.Name)
		}
		if !groupKnown(x.in) {
			f.UnknownGroups = append(f.UnknownGroups, x.in.Name)
		}
	}
	switch {
	case len(f.Evidence) > 0:
		f.Status = Mentioned
		f.Points = Explain(f)
	case len(f.MissingLabels) == 2:
		f.Status = Unavailable
	case len(f.MissingLabels) == 1 || len(f.UnknownGroups) > 0:
		f.Status = Incomplete
	default:
		f.Status = NoMention
	}
	return f
}

var noIssueRE = regexp.MustCompile(`(?i)no clinically (important|significant|relevant|meaningful)|not clinically (important|significant|relevant|meaningful)|no dos(e|age) adjustment|did not (significantly )?(affect|alter|change)|no (significant )?(effect|interaction)`)

var cautionRE = regexp.MustCompile(`(?i)\b(however|bleed\w*|hemorrhag\w*|avoid|monitor\w*|caution|risk|serious|fatal|contraindicated|toxicity|increased?s?)\b`)

// Animal and laboratory findings are not advice about taking two medicines.
var animalRE = regexp.MustCompile(`(?i)\b(rats?|mice|mouse|rabbits?|hamsters?|dogs?|carcinogen\w*|mutagen\w*)\b`)

// saysNoIssue looks only at the text from the match onward. Any cautionary word
// there wins, so the flag can never soften a passage that also warns.
func saysNoIssue(text, matched string) bool {
	if i := strings.Index(text, matched); i >= 0 {
		text = text[i:]
	}
	return noIssueRE.MatchString(text) && !cautionRE.MatchString(text)
}

const maxPerLabel = 2

// search finds passages in owner's labels that talk about other.
func (e *Engine) search(owner, other Ingredient, labels []Label) []Evidence {
	names := append([]string{other.Name}, other.Aliases...)
	for i, n := range names {
		names[i] = regexp.QuoteMeta(n)
	}
	nameRE := wordRE(strings.Join(names, "|"))
	own := map[string]bool{}
	for _, c := range classesOf(owner) {
		own[c.ID] = true
	}
	type classRE struct {
		name string
		find func(string) string
		all  func(string) []string
	}
	var classes []classRE
	for _, c := range classesOf(other) {
		find := finder(c.Pattern, own[c.ID])
		all := func(s string) []string { return wordRE(c.Pattern).FindAllString(s, -1) }
		if own[c.ID] {
			all = func(s string) []string {
				if m := find(s); m != "" {
					return []string{m}
				}
				return nil
			}
		}
		classes = append(classes, classRE{c.Name, find, all})
	}

	var out []Evidence
	for _, l := range labels {
		type hit struct {
			Evidence
			score int
		}
		var hits []hit
		for _, p := range l.Parts {
			if animalRE.MatchString(p.Text) {
				continue
			}
			ev := Evidence{LabelOf: owner.Name, LabelTitle: l.Title, Country: l.Country, LabelDate: l.Date,
				Section: p.Section, Text: p.Text, URL: l.URL}
			score := 20 - sectionRank(p.Section)
			named := nameRE.FindString(p.Text)
			ev.terms = nameRE.FindAllString(p.Text, -1)
			for _, c := range classes {
				ev.terms = append(ev.terms, c.all(p.Text)...)
			}
			if m := named; m != "" {
				ev.MatchedOn, ev.SaysNoIssue = m, saysNoIssue(p.Text, m)
				hits = append(hits, hit{ev, score + 100})
				continue
			}
			for _, c := range classes {
				if m := c.find(p.Text); m != "" {
					ev.MatchedOn, ev.ViaClass, ev.SaysNoIssue = m, c.name, saysNoIssue(p.Text, m)
					hits = append(hits, hit{ev, score})
					break
				}
			}
		}
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
		for i := 0; i < len(hits) && i < maxPerLabel; i++ {
			out = append(out, hits[i].Evidence)
		}
	}
	if l, ok := e.summaries[owner.Name]; ok {
		out = append(out, searchSummary(l, other)...)
	}
	return out
}

func searchSummary(l summary, other Ingredient) []Evidence {
	codes := slices.Concat(other.ATC, extraATC[other.Name])
	if strongCYP3A4[other.Name] {
		codes = append(codes, cypClass.ID)
	}
	names := append([]string{other.Name}, other.Aliases...)
	var out []Evidence
	for _, s := range l.Statements {
		ev := Evidence{LabelOf: l.Ingredient, LabelTitle: l.Title, Country: l.Country, LabelDate: l.Date,
			Section: l.Section, Text: s.Summary, IsSummary: true, SaysNoIssue: s.NoIssue, MatchedOn: s.Term, URL: l.URL}
		byName := slices.ContainsFunc(names, func(n string) bool { return slices.Contains(s.Names, n) })
		byClass := slices.ContainsFunc(codes, func(c string) bool {
			return slices.ContainsFunc(s.ATC, func(p string) bool { return strings.HasPrefix(c, p) })
		})
		if byClass && !byName {
			ev.ViaClass = s.Term
		}
		if byName || byClass {
			out = append(out, ev)
		}
	}
	return out[:min(len(out), maxPerLabel)]
}

func parallel(n int, fn func(int) error) error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { errs[i] = fn(i) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
