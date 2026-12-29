package engine

import (
	"context"
	_ "embed"
	"net/url"
	"regexp"
	"strings"
)

//go:embed data/official_summaries.json
var summaryData []byte

// summary covers a medicine with no usable US label. It holds our own short
// wording of another regulator's or manufacturer's document, plus the link.
type summary struct {
	Ingredient, Title, Country, Date, Section, URL string
	Statements                                     []statement
}

// statement applies to the named medicines and to any with these ATC prefixes.
type statement struct {
	Term       string
	Names, ATC []string
	Summary    string
	NoIssue    bool
}

type Label struct {
	Title   string
	Country string
	URL     string
	Date    string
	Uses    string // the start of its indications
	Parts   []Passage
	More    []Passage // answers questions; not searched for interactions
}

type Passage struct {
	Section string
	Text    string
}

// Sections that can hold interaction information, most specific first.
var sections = []struct{ key, name string }{
	{"boxed_warning", "Boxed warning"},
	{"contraindications", "Contraindications"},
	{"drug_interactions", "Drug interactions"},
	{"do_not_use", "Do not use"},
	{"ask_doctor_or_pharmacist", "Ask a doctor or pharmacist"},
	{"ask_doctor", "Ask a doctor"},
	{"warnings_and_cautions", "Warnings and precautions"},
	{"warnings", "Warnings"},
	{"precautions", "Precautions"},
	{"general_precautions", "General precautions"},
}

// askSections are read only when someone asks a question.
var askSections = []struct{ key, name string }{
	{"adverse_reactions", "Side effects"},
	{"stop_use", "Stop use"},
	{"information_for_patients", "Advice for patients"},
	{"pregnancy", "Pregnancy"},
	{"pregnancy_or_breast_feeding", "Pregnancy or breast-feeding"},
	{"use_in_specific_populations", "Specific groups"},
	{"geriatric_use", "Older adults"},
	{"drug_abuse_and_dependence", "Abuse and dependence"},
	{"overdosage", "Overdose"},
}

func sectionRank(name string) int {
	for i, s := range sections {
		if s.name == name {
			return i
		}
	}
	return len(sections)
}

// labels returns one prescription and one over-the-counter US label when they
// exist. They carry different warnings, so both are searched.
func (e *Engine) labels(ctx context.Context, in Ingredient) ([]Label, error) {
	var out []Label
	for _, kind := range []string{"HUMAN PRESCRIPTION DRUG", "HUMAN OTC DRUG"} {
		name := in.Name
		if n := labelNames[name]; n != "" {
			name = n
		}
		l, err := e.usLabel(ctx, name, kind)
		if err != nil {
			return nil, err
		}
		if l != nil {
			out = append(out, *l)
		}
	}
	return out, nil
}

func (e *Engine) usLabel(ctx context.Context, name, kind string) (*Label, error) {
	base := `openfda.substance_name:"` + strings.ReplaceAll(name, `"`, "") + `" AND openfda.product_type:"` + kind + `"`
	// Prefer oral products: a skin cream's label says little about tablets.
	for _, q := range []string{base + ` AND openfda.route:"ORAL"`, base} {
		var r struct {
			Results []map[string]any `json:"results"`
		}
		if _, err := e.getJSON(ctx, e.OpenFDA+"?limit=20&sort=effective_time:desc&search="+url.QueryEscape(q), &r); err != nil {
			return nil, err
		}
		var best *Label
		bestScore := -1
		for _, raw := range r.Results {
			fda, _ := raw["openfda"].(map[string]any)
			if len(strs(fda["substance_name"])) != 1 {
				continue // combination products mix in other ingredients' warnings
			}
			l, score := parseLabel(raw, fda)
			if score > bestScore {
				best, bestScore = &l, score
			}
		}
		if best != nil && len(best.Parts) > 0 {
			return best, nil
		}
	}
	return nil, nil
}

func parseLabel(raw, fda map[string]any) (Label, int) {
	setID, _ := raw["set_id"].(string)
	date, _ := raw["effective_time"].(string)
	l := Label{Country: "US", Date: date, URL: "https://dailymed.nlm.nih.gov/dailymed/drugInfo.cfm?setid=" + setID}
	if b := strs(fda["brand_name"]); len(b) > 0 {
		l.Title = b[0]
	}
	score := 0
	for _, s := range sections {
		text := strings.Join(strs(raw[s.key]), " ")
		if text == "" {
			continue
		}
		score++
		if s.key == "drug_interactions" {
			score += 5
		}
		for _, p := range split(text) {
			l.Parts = append(l.Parts, Passage{s.name, p})
		}
	}
	for _, s := range askSections {
		for _, p := range split(strings.Join(strs(raw[s.key]), " ")) {
			l.More = append(l.More, Passage{s.name, p})
		}
	}
	for _, key := range []string{"indications_and_usage", "purpose"} {
		if l.Uses == "" {
			l.Uses = labelUses(strings.Join(strs(raw[key]), " "))
			if homeopathicRE.MatchString(l.Uses) {
				l.Uses = ""
			}
		}
	}
	return l, score
}

// Homeopathic labels carry an ingredient's name but not its accepted use.
var homeopathicRE = regexp.MustCompile(`(?i)homeopath|due to sensitivity to`)

func strs(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

var sentenceEnd = regexp.MustCompile(`[.!?]\)?\s+|\s+[•●]\s*`)

// split groups whole sentences into passages of roughly 500 characters, each
// starting with the last sentence of the one before so context is not lost.
func split(text string) []string {
	sents := sentences(text)
	var out []string
	cur, fresh := "", false
	for _, s := range sents {
		if fresh && len(cur)+len(s) > 500 {
			out = append(out, cur)
			cur, fresh = lastSentence(cur), false
		}
		cur = strings.TrimSpace(cur + " " + s)
		fresh = true
	}
	if fresh {
		out = append(out, cur)
	}
	return out
}

func sentences(text string) []string {
	text = strings.Join(strings.Fields(text), " ")
	var sents []string
	start := 0
	for _, m := range sentenceEnd.FindAllStringIndex(text, -1) {
		if s := strings.TrimSpace(text[start:m[1]]); s != "" {
			sents = append(sents, s)
		}
		start = m[1]
	}
	if s := strings.TrimSpace(text[start:]); s != "" {
		sents = append(sents, s)
	}
	return sents
}

func lastSentence(s string) string {
	m := sentenceEnd.FindAllStringIndex(s, -1)
	if len(m) == 0 {
		return ""
	}
	last := strings.TrimSpace(s[m[len(m)-1][1]:])
	if len(last) > 200 {
		return ""
	}
	return last
}
