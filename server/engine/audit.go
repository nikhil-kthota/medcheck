package engine

import (
	"cmp"
	"context"
	"slices"
)

// BrandAudit shows how a listed brand resolves, so a bad name is easy to spot.
type BrandAudit struct {
	Brand, SourceType string
	Ingredients       []IngredientAudit
}

type IngredientAudit struct {
	Listed, Resolved string
	Labels           int
	Summary          string // country of our own summary of an official label
}

func (e *Engine) AuditBrands(ctx context.Context) ([]BrandAudit, error) {
	var out []BrandAudit
	seen := map[string]bool{}
	for _, b := range e.brands {
		if !seen[b.Brand] {
			seen[b.Brand] = true
			out = append(out, BrandAudit{Brand: b.Brand, SourceType: b.SourceType})
		}
	}
	slices.SortFunc(out, func(a, b BrandAudit) int {
		if a.Brand < b.Brand {
			return -1
		}
		return 1
	})
	var names []string
	for i := range out {
		for _, n := range e.brands[normalize(out[i].Brand)].Ingredients {
			out[i].Ingredients = append(out[i].Ingredients, IngredientAudit{Listed: n})
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	got := make([]IngredientAudit, len(names))
	err := parallel(len(names), func(i int) error {
		got[i].Listed = names[i]
		ings, err := e.rxnorm(ctx, names[i])
		if err != nil || len(ings) != 1 {
			return err
		}
		got[i].Resolved = ings[0].Name
		l, err := e.labels(ctx, ings[0])
		got[i].Labels = len(l)
		if s, ok := e.summaries[ings[0].Name]; ok {
			got[i].Summary = s.Country
		}
		return err
	})
	for i := range out {
		for j := range out[i].Ingredients {
			out[i].Ingredients[j] = got[slices.Index(names, out[i].Ingredients[j].Listed)]
		}
	}
	return out, err
}

// Gap is an ingredient no source gives a use for.
type Gap struct {
	Name      string
	Medicines int
}

// AuditUses checks the n ingredients found in the most Indian medicines. It
// returns those without a use, and how many it could not check.
func (e *Engine) AuditUses(ctx context.Context, n int) (gaps []Gap, unchecked int) {
	all := e.common(n)
	state := make([]int, len(all))
	parallel(len(all), func(i int) error {
		med, _, err := e.Medicine(ctx, "gn:"+all[i].Name)
		if err != nil || len(med.Parts) != 1 || med.Parts[0].Unavailable {
			state[i] = 2
		} else if med.Parts[0].Uses == nil {
			state[i] = 1
		}
		return nil
	})
	for i, s := range state {
		switch s {
		case 1:
			gaps = append(gaps, all[i])
		case 2:
			unchecked++
		}
	}
	return gaps, unchecked
}

// common lists the n ingredients found in the most Indian medicines.
func (e *Engine) common(n int) []Gap {
	count := map[string]int{}
	for _, it := range e.catalog.items {
		if it.Country == "India" {
			for _, c := range it.Contents {
				count[c.Name]++
			}
		}
	}
	var all []Gap
	for name, c := range count {
		all = append(all, Gap{name, c})
	}
	slices.SortFunc(all, func(a, b Gap) int { return cmp.Or(cmp.Compare(b.Medicines, a.Medicines), cmp.Compare(a.Name, b.Name)) })
	return all[:min(n, len(all))]
}
