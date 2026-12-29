package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sync"

	"medcheck/engine"
)

//go:embed eval.json
var evalData []byte

type evalCase struct {
	A, B   string
	Status engine.Status
	Text   string // the cited passage must contain this, so a stray mention fails
	// Plain-language lines that must, and must not, appear.
	Effects, Not []string
}

func runEval(ctx context.Context, e *engine.Engine) bool {
	var cases []evalCase
	if err := json.Unmarshal(evalData, &cases); err != nil {
		fmt.Println(err)
		return false
	}
	results := make([]string, len(cases))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, c := range cases {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = judge(ctx, e, c)
		})
	}
	wg.Wait()
	passed := 0
	for i, c := range cases {
		mark := "PASS"
		if results[i] == "" {
			passed++
		} else {
			mark = "FAIL"
		}
		fmt.Printf("%s  %-14s + %-15s %s\n", mark, c.A, c.B, results[i])
	}
	fmt.Printf("%d of %d medicine pairs passed\n", passed, len(cases))
	return askEval(ctx, e) && passed == len(cases)
}

//go:embed questions.json
var questionData []byte

// askEval checks that a relevant passage is among the top three, and that an
// unrelated question (no text) finds nothing.
func askEval(ctx context.Context, e *engine.Engine) bool {
	var cases []struct{ Medicine, Question, Text string }
	if err := json.Unmarshal(questionData, &cases); err != nil {
		fmt.Println(err)
		return false
	}
	passed := 0
	for _, c := range cases {
		rep, err := e.Ask(ctx, []string{c.Medicine}, c.Question, 3)
		if errors.Is(err, engine.ErrAI) {
			fmt.Println("questions NOT TESTED: Ollama with embeddinggemma is not running")
			return false
		}
		ok := err == nil && len(rep.Answers) == 0
		if c.Text != "" {
			re := regexp.MustCompile("(?i)" + c.Text)
			ok = err == nil && slices.ContainsFunc(rep.Answers, func(a engine.Answer) bool { return re.MatchString(a.Text) })
		}
		if ok {
			passed++
			continue
		}
		best := 0.0
		if len(rep.Answers) > 0 {
			best = rep.Answers[0].Score
		}
		fmt.Printf("FAIL  %s: %q (%d passages, best %.2f) %v\n", c.Medicine, c.Question, len(rep.Answers), best, err)
	}
	fmt.Printf("%d of %d questions passed\n", passed, len(cases))
	return passed == len(cases)
}

func judge(ctx context.Context, e *engine.Engine, c evalCase) string {
	rep, err := e.Check(ctx, []string{c.A, c.B})
	if err != nil {
		return "error: " + err.Error()
	}
	for _, m := range rep.Matches {
		if !m.Found {
			return "not recognised: " + m.Input
		}
	}
	var lines []string
	for _, f := range rep.Findings {
		for _, p := range f.Points {
			lines = append(lines, p.Effect)
		}
	}
	for _, x := range c.Effects {
		if !slices.Contains(lines, x) {
			return fmt.Sprintf("missing line %q, got %v", x, lines)
		}
	}
	for _, x := range c.Not {
		if slices.Contains(lines, x) {
			return fmt.Sprintf("wrong line %q", x)
		}
	}
	var got []engine.Status
	for _, f := range rep.Findings {
		got = append(got, f.Status)
		if f.Status != c.Status {
			continue
		}
		if c.Text == "" {
			// "Nothing found" must hold for every ingredient pair.
			if c.Status == engine.Duplicate || c.Status == engine.Mentioned || !slices.ContainsFunc(rep.Findings, func(x engine.Finding) bool { return x.Status != c.Status }) {
				return ""
			}
			continue
		}
		re := regexp.MustCompile("(?i)" + c.Text)
		for _, ev := range f.Evidence {
			if re.MatchString(ev.Text) {
				return ""
			}
		}
	}
	return fmt.Sprintf("want %s /%s/, got %v", c.Status, c.Text, got)
}
