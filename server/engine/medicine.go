package engine

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Uses says what a medicine is for, in a source's words unless IsSummary.
type Uses struct {
	Text      string `json:"text"`
	Works     string `json:"works,omitempty"` // what kind of medicine it is and how it works
	Source    string `json:"source"`
	Title     string `json:"title,omitempty"` // the page's own title, which can name a form such as a gel
	URL       string `json:"url"`
	IsSummary bool   `json:"isSummary,omitempty"`
}

//go:embed data/uses.json
var usesJSON []byte

type writtenUse struct {
	Uses
	First bool // the other sources describe a different use, such as a copper coil
}

// writtenUses holds our own short summaries, by ingredient, for medicines that
// plain-language sources and US labels do not cover.
var writtenUses = func() map[string]writtenUse {
	var list []struct {
		Names []string
		writtenUse
	}
	if err := json.Unmarshal(usesJSON, &list); err != nil {
		panic(err)
	}
	out := map[string]writtenUse{}
	for _, u := range list {
		u.IsSummary = true
		for _, n := range u.Names {
			out[n] = u.writtenUse
		}
	}
	return out
}()

// Part is one ingredient of an opened medicine.
type Part struct {
	Content
	KnownAs     string `json:"knownAs,omitempty"` // its US name, when that differs
	Uses        *Uses  `json:"uses,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"` // a source could not be read, so "no uses" is unknown
	Group       string `json:"group,omitempty"`
}

type Medicine struct {
	Item
	Source    string `json:"source"` // where the contents come from
	SourceURL string `json:"sourceUrl,omitempty"`
	Official  bool   `json:"official"`
	Uses      *Uses  `json:"uses,omitempty"` // for the product itself, when its regulator gives one
	Parts     []Part `json:"parts"`
}

// Medicine opens one item from the list. ok is false when the ID is unknown.
func (e *Engine) Medicine(ctx context.Context, id string) (med Medicine, ok bool, err error) {
	i, ok := e.catalog.byID[id]
	if !ok {
		return med, false, nil
	}
	it := e.catalog.items[i]
	med = Medicine{Item: it, Parts: []Part{}}
	m, err := e.resolveItem(ctx, it)
	if err != nil {
		return med, true, err
	}
	med.Partial, med.Source, med.SourceURL, med.Official = m.Partial, m.Source, m.SourceURL, m.Official
	med.Uses = it.whole
	if it.uses != "" {
		med.Uses = &Uses{Text: tidy(it.uses), Source: "European Medicines Agency", Title: it.Name, URL: it.url}
	}
	med.Parts = make([]Part, len(m.listed))
	err = parallel(len(m.listed), func(i int) error {
		med.Parts[i] = e.part(ctx, it, m.listed[i])
		return nil
	})
	return med, true, err
}

// packLine ties an ingredient as printed on the pack to the name labels use.
type packLine struct {
	Content
	is []Ingredient
}

func (e *Engine) part(ctx context.Context, it Item, l packLine) Part {
	p := Part{Content: l.Content}
	if len(l.is) != 1 {
		if u, ok := writtenUses[strings.ToLower(l.Name)]; ok {
			p.Uses = &u.Uses
		}
		return p
	}
	in := l.is[0]
	if !strings.HasPrefix(strings.ToLower(l.Name), in.Name) {
		p.KnownAs = in.Name
	}
	// ATC names some groups only by what they are not: "other antihistamines".
	for _, c := range in.Classes {
		if !strings.Contains(c, "other ") && !strings.Contains(c, "various") && !strings.Contains(c, "topical") {
			p.Group = c
			break
		}
	}
	if it.whole != nil { // the product's own text is shown instead
		return p
	}
	uses, err := e.uses(ctx, in, l.Name, formOf(it.Name))
	p.Uses, p.Unavailable = uses, err != nil && uses == nil
	return p
}

var forms = []struct {
	words, title *regexp.Regexp
}{
	{regexp.MustCompile(`(?i)\b(eye|ophthalmic)\b`), regexp.MustCompile(`(?i)ophthalmic|eye`)},
	{regexp.MustCompile(`(?i)\b(ear|otic)\b`), regexp.MustCompile(`(?i)\botic`)},
	{regexp.MustCompile(`(?i)\bnasal\b`), regexp.MustCompile(`(?i)nasal`)},
	{regexp.MustCompile(`(?i)\b(inhaler|respules|rotacaps?|transhaler|transcaps?|inhalation|nebuli[sz]\w+|puff)\b`), regexp.MustCompile(`(?i)inhalation`)},
	{regexp.MustCompile(`(?i)\b(gel|cream|ointment|lotion|shampoo|soap|face wash|dusting powder)\b`), regexp.MustCompile(`(?i)topical`)},
	{regexp.MustCompile(`(?i)\b(injection|infusion|vial)\b`), regexp.MustCompile(`(?i)injection`)},
	{regexp.MustCompile(`(?i)\bvaginal|pessary\b`), regexp.MustCompile(`(?i)vaginal`)},
	{regexp.MustCompile(`(?i)\b(suppository|rectal)\b`), regexp.MustCompile(`(?i)rectal`)},
}

// formOf returns the index of the form a product name mentions, or -1. A gel
// and a tablet of the same medicine can be for different things.
func formOf(name string) int {
	return slices.IndexFunc(forms, func(f struct{ words, title *regexp.Regexp }) bool { return f.words.MatchString(name) })
}

// uses tries plain-language sources first, then official labels.
func (e *Engine) uses(ctx context.Context, in Ingredient, asListed string, form int) (*Uses, error) {
	var failed error
	names := []string{in.Name, strings.ToLower(asListed)}
	for _, n := range names {
		if u, ok := writtenUses[n]; ok && u.First {
			return &u.Uses, nil
		}
	}
	if in.RxCUI != "" {
		u, err := e.medlinePlus(ctx, in, form)
		if u != nil {
			return u, nil
		}
		failed = err
	}
	for _, n := range names {
		if u, ok := writtenUses[n]; ok {
			return &u.Uses, nil
		}
	}
	labels, err := e.labels(ctx, in)
	if err != nil {
		failed = err
	}
	for _, l := range labels {
		if l.Uses != "" {
			return &Uses{Text: l.Uses, Source: "US label", Title: l.Title, URL: l.URL}, nil
		}
	}
	names = append(names, in.Aliases...)
	for i := range e.catalog.items {
		it := &e.catalog.items[i]
		if it.uses != "" && len(it.Contents) == 1 && slices.Contains(names, it.Contents[0].Name) {
			return &Uses{Text: tidy(it.uses), Source: "European Medicines Agency", Title: it.Name, URL: it.url}, nil
		}
	}
	return nil, failed
}

var (
	tagRE   = regexp.MustCompile(`<[^>]*>`)
	itemRE  = regexp.MustCompile(`[.;,]?[\s\x{a0}]{2,}([a-z])`)
	classRE = regexp.MustCompile(`([^.\s])[\s\x{a0}]+([A-Z][\w-]*(?: [a-z-]+){0,3} (?:is|are) in a class of medications)`)
)

// plainLists repairs MedlinePlus lists, which arrive with their markup removed:
// items are only set apart by extra spaces, and the last one has no full stop.
func plainLists(s string) string {
	first := true
	s = itemRE.ReplaceAllStringFunc(strings.TrimSpace(s), func(m string) string {
		sep := "; "
		if first { // the gap between "is used to" and the first item
			first, sep = false, " "
		}
		return sep + m[len(m)-1:]
	})
	return tidy(classRE.ReplaceAllString(s, "$1. $2"))
}

// medlinePlus asks the US National Library of Medicine's service for linking
// health records to patient information.
func (e *Engine) medlinePlus(ctx context.Context, in Ingredient, form int) (*Uses, error) {
	type value struct {
		Value string `json:"_value"`
	}
	var r struct {
		Feed struct {
			Entry []struct {
				Title   value
				Summary value
				Link    []struct{ Href string }
			}
		}
	}
	if _, err := e.getJSON(ctx, e.MedlinePlus+"?mainSearchCriteria.v.cs=2.16.840.1.113883.6.88&knowledgeResponseType=application/json&mainSearchCriteria.v.c="+url.QueryEscape(in.RxCUI), &r); err != nil {
		return nil, err
	}
	var best *Uses
	bestScore := -1
	for _, x := range r.Feed.Entry {
		if len(x.Link) == 0 || !strings.Contains(x.Link[0].Href, "/druginfo/meds/") {
			continue
		}
		title := x.Title.Value
		score := 0
		if !strings.Contains(title, " and ") && !strings.Contains(title, ",") {
			score += 4
		}
		if form >= 0 && forms[form].title.MatchString(title) {
			score += 2
		}
		if form < 0 && !slices.ContainsFunc(forms, func(f struct{ words, title *regexp.Regexp }) bool { return f.title.MatchString(title) }) {
			score += 2
		}
		if strings.Contains(strings.ToLower(title), "actinic keratosis") {
			score-- // a gel sold for pain also has a page on this rarer use
		}
		text, works := splitUses(plainLists(tagRE.ReplaceAllString(x.Summary.Value, " ")))
		if text != "" && score > bestScore {
			link, _, _ := strings.Cut(x.Link[0].Href, "?")
			best, bestScore = &Uses{Text: text, Works: works, Source: "MedlinePlus", Title: title, URL: link}, score
		}
	}
	return best, nil
}

var (
	usedRE  = regexp.MustCompile(`(?i)\b(used|treats?|prevents?|relieves?|indicated)\b`)
	genusRE = regexp.MustCompile(`\b([A-Z])\. ([a-z])`) // "H. pylori" does not end a sentence
	worksRE = regexp.MustCompile(`(?i)\bclass of medications|\bworks? by\b`)
)

// splitUses separates "is used to…" sentences from how the medicine works.
func splitUses(text string) (uses, works string) {
	var u, w []string
	for _, s := range sentences(genusRE.ReplaceAllString(text, "$1.\u2060$2")) {
		s = strings.ReplaceAll(s, "\u2060", " ")
		switch {
		case worksRE.MatchString(s):
			w = append(w, s)
		case len(w) == 0 && len(u) < 4 && (len(u) == 0 || usedRE.MatchString(s)):
			u = append(u, s)
		}
	}
	return strings.Join(u, " "), strings.Join(w[:min(2, len(w))], " ")
}

func tidy(s string) string { return strings.Join(strings.Fields(s), " ") }

var (
	usesHeadRE = regexp.MustCompile(`(?i)^\s*(\d+(\.\d+)*\s+)?(indications?\s*(and|&)\s*usage|indications?|uses?)\b:?\s*`)
	refRE      = regexp.MustCompile(`\s*[\[(]\s*(see ([^()\[\]]|\([^)]*\))*|\d+(\.\d+)*(\s*,\s*\d+(\.\d+)*)*)\s*[\])]`)
)

// labelUses keeps the start of a label's indications without its heading and
// cross-references.
func labelUses(text string) string {
	text = refRE.ReplaceAllString(usesHeadRE.ReplaceAllString(tidy(text), ""), "")
	out := ""
	for _, s := range sentences(text) {
		if out != "" && len(out)+len(s) > 420 {
			break
		}
		out = tidy(out + " " + s)
	}
	if r := []rune(out); len(r) > 600 {
		out = strings.TrimSpace(string(r[:600])) + "…"
	}
	return out
}
