package engine

import (
	"context"
	"regexp"
	"slices"
	"strings"
)

// Answer is a label passage that is close in meaning to a question. It is
// shown as it is: the app does not claim that it answers the question.
type Answer struct {
	Medicine   string  `json:"medicine"`
	LabelTitle string  `json:"labelTitle"`
	Country    string  `json:"country"`
	LabelDate  string  `json:"labelDate,omitempty"`
	Section    string  `json:"section"`
	Text       string  `json:"text"`
	IsSummary  bool    `json:"isSummary"`
	URL        string  `json:"url"`
	Score      float64 `json:"score"`
}

// minScore was set from tests: real health questions scored 0.28 or more and
// unrelated ones 0.14 or less.
const minScore = 0.2

var urgentRE = regexp.MustCompile(`(?i)\b(hurt(ing)? myself|kill(ing)? myself|suicid\w*|end (my|it all)|want to die|overdos\w*|too many (tablets|pills)|can'?t breathe|trouble breathing|chest pain|(face|lips?|tongue|throat)[^.]{0,20}swell\w*|swollen (face|lips?|tongue|throat)|unconscious|passed out)\b`)

const urgentText = "This may need help right now. In India call 112 for an emergency, or Tele-MANAS on 14416 if you are thinking of harming yourself. Do not wait for an answer here."

// Urgent returns a help message for questions that sound like an emergency. It
// needs no search, so it can be shown before any answer.
func Urgent(question string) string {
	if urgentRE.MatchString(strings.ReplaceAll(question, "’", "'")) {
		return urgentText
	}
	return ""
}

type AskReport struct {
	Urgent        string   `json:"urgent,omitempty"` // show this first
	Matches       []Match  `json:"matches"`
	Answers       []Answer `json:"answers"`
	MissingLabels []string `json:"missingLabels,omitempty"`
}

// Ask finds the label passages of the entered medicines closest in meaning to
// a question. Similarity scores were measured to be too weak for deciding
// whether two medicines interact, so Check never uses them.
func (e *Engine) Ask(ctx context.Context, names []string, question string, perMedicine int) (AskReport, error) {
	rep := AskReport{Matches: make([]Match, len(names)), Answers: []Answer{}}
	if err := parallel(len(names), func(i int) (err error) {
		rep.Matches[i], err = e.Resolve(ctx, names[i])
		return err
	}); err != nil {
		return rep, err
	}
	rep.Urgent = Urgent(question)
	q, err := e.AI.embed(ctx, []string{"task: search result | query: " + question})
	if err != nil {
		return rep, err
	}
	seen := map[string]bool{}
	for _, m := range rep.Matches {
		for _, in := range m.Ingredients {
			if seen[in.Name] {
				continue
			}
			seen[in.Name] = true
			cands, err := e.passages(ctx, in)
			if err != nil {
				return rep, err
			}
			if len(cands) == 0 {
				rep.MissingLabels = append(rep.MissingLabels, in.Name)
				continue
			}
			texts := make([]string, len(cands))
			for i, c := range cands {
				texts[i] = c.Text
			}
			vecs, err := e.embedPassages(ctx, texts)
			if err != nil {
				return rep, err
			}
			for i := range cands {
				cands[i].Score = cosine(q[0], vecs[i])
			}
			slices.SortStableFunc(cands, byScore)
			for _, c := range cands[:min(perMedicine, len(cands))] {
				if c.Score >= minScore {
					rep.Answers = append(rep.Answers, c)
				}
			}
		}
	}
	slices.SortStableFunc(rep.Answers, byScore)
	return rep, nil
}

func byScore(a, b Answer) int {
	switch {
	case a.Score > b.Score:
		return -1
	case a.Score < b.Score:
		return 1
	}
	return 0
}

func (e *Engine) passages(ctx context.Context, in Ingredient) ([]Answer, error) {
	labels, err := e.labels(ctx, in)
	if err != nil {
		return nil, err
	}
	var out []Answer
	seen := map[string]bool{}
	for _, l := range labels {
		for _, p := range slices.Concat(l.Parts, l.More) {
			if seen[p.Text] || len(p.Text) < 40 || animalRE.MatchString(p.Text) {
				continue
			}
			seen[p.Text] = true
			out = append(out, Answer{Medicine: in.Name, LabelTitle: l.Title, Country: l.Country, LabelDate: l.Date,
				Section: p.Section, Text: strings.TrimSpace(p.Text), URL: l.URL})
		}
	}
	if l, ok := e.summaries[in.Name]; ok {
		for _, s := range l.Statements {
			out = append(out, Answer{Medicine: in.Name, LabelTitle: l.Title, Country: l.Country, LabelDate: l.Date,
				Section: l.Section, Text: s.Summary, IsSummary: true, URL: l.URL})
		}
	}
	return out, nil
}
