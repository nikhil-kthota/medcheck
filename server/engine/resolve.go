// Package engine matches medicine names to ingredients and finds what official
// labels say about each pair. It reports label text; it never judges safety.
package engine

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
)

//go:embed data/indian_brands.json
var brandData []byte

type Brand struct {
	Brand       string   `json:"brand"`
	Aliases     []string `json:"aliases"`
	Ingredients []string `json:"ingredients"`
	SourceType  string   `json:"sourceType"` // "manufacturer" or "pharmacy"
	Source      string   `json:"source"`
}

type Ingredient struct {
	Name    string   `json:"name"`              // name used by US labels when known
	Aliases []string `json:"aliases,omitempty"` // other names, such as Indian generic names
	RxCUI   string   `json:"rxcui,omitempty"`
	ATC     []string `json:"atc,omitempty"`
	Classes []string `json:"classes,omitempty"` // names of those ATC groups
}

// Match is what an entered name was understood to mean. The UI must show it to
// the user for confirmation before relying on the results.
type Match struct {
	Input       string       `json:"input"`
	Name        string       `json:"name"`
	Partial     bool         `json:"partial,omitempty"` // some ingredients are not known
	Found       bool         `json:"found"`
	MatchedBy   string       `json:"matchedBy,omitempty"` // "indian_brand" or "rxnorm"
	SourceURL   string       `json:"sourceUrl,omitempty"`
	SourceType  string       `json:"sourceType,omitempty"`
	Ingredients []Ingredient `json:"ingredients"`
	Source      string       `json:"source,omitempty"`
	Official    bool         `json:"official,omitempty"`

	listed []packLine
}

var (
	strengthRE = regexp.MustCompile(`\b\d+(\.\d+)?\s*(mg|mcg|g|ml|iu|%)?(\s|$)`)
	formRE     = regexp.MustCompile(`\b(tablets?|tabs?|capsules?|caps?|syrup|inhaler)\b`)
	punctRE    = regexp.MustCompile(`[^a-z0-9.%]+`)
)

// normalize removes strength and form but keeps suffixes: "Pan-D" and "Pan"
// are different medicines, so there is deliberately no prefix or fuzzy match.
func normalize(s string) string {
	s = punctRE.ReplaceAllString(strings.ToLower(s), " ")
	s = strengthRE.ReplaceAllString(s, " ")
	s = formRE.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

func loadBrands() (map[string]Brand, error) {
	var list []Brand
	if err := json.Unmarshal(brandData, &list); err != nil {
		return nil, err
	}
	m := make(map[string]Brand, len(list))
	for _, b := range list {
		for _, name := range append([]string{b.Brand}, b.Aliases...) {
			k := normalize(name)
			if _, dup := m[k]; dup {
				return nil, fmt.Errorf("duplicate brand %q", name)
			}
			m[k] = b
		}
	}
	return m, nil
}

// Resolve checks Indian brands before RxNorm, because some Indian brand names
// mean something else there (Crocin is one).
func (e *Engine) Resolve(ctx context.Context, input string) (Match, error) {
	if i, ok := e.catalog.byID[input]; ok {
		return e.resolveItem(ctx, e.catalog.items[i])
	}
	m := Match{Input: input, Name: input, Ingredients: []Ingredient{}}
	key := normalize(input)
	if key == "" {
		return m, nil
	}
	if b, ok := e.brands[key]; ok {
		m.Found, m.MatchedBy, m.SourceURL, m.SourceType = true, "indian_brand", b.Source, b.SourceType
		for _, name := range b.Ingredients {
			ings, err := e.rxnorm(ctx, name)
			if err != nil {
				return m, err
			}
			if len(ings) == 0 {
				ings = []Ingredient{{Name: name}}
			}
			m.Ingredients = append(m.Ingredients, ings...)
		}
		return m, nil
	}
	ings, err := e.rxnorm(ctx, key)
	if err != nil {
		return m, err
	}
	if len(ings) > 0 {
		m.Found, m.MatchedBy, m.Ingredients = true, "rxnorm", ings
		m.SourceURL = "https://mor.nlm.nih.gov/RxNav/search?searchBy=String&searchTerm=" + url.QueryEscape(key)
	}
	return m, nil
}

// resolveItem finds the label names of a listed medicine's ingredients.
func (e *Engine) resolveItem(ctx context.Context, it Item) (Match, error) {
	src, code, _ := strings.Cut(it.ID, ":")
	from := catalogSources[src]
	m := Match{Input: it.ID, Name: it.Name, Found: true, MatchedBy: "list", Partial: it.Partial, Ingredients: []Ingredient{},
		Source: from.title, SourceURL: from.url, Official: src != "in"}
	switch {
	case it.checked != nil:
		m.SourceURL, m.SourceType = it.checked.Source, it.checked.SourceType
		m.Source, m.Official = it.checked.describe()
	case it.url != "":
		m.SourceURL = it.url
	case src == "us" || src == "gn":
		m.SourceURL += url.QueryEscape(code)
	}
	contents := it.Contents
	// The hand-checked brands have a better source, and fill in what the list cut.
	if b, ok := e.brands[normalize(it.Name)]; ok && src == "in" && it.checked == nil && covers(b.Ingredients, contents) {
		m.SourceURL, m.SourceType, m.Partial = b.Source, b.SourceType, false
		m.Source, m.Official = origin{b.Source, b.SourceType}.describe()
		contents = fill(contents, b.Ingredients)
	}
	if src == "us" { // the US list gives brand names only
		ings, err := e.ingredientsOf(ctx, code, "")
		if err != nil {
			return m, err
		}
		for _, in := range ings {
			m.listed = append(m.listed, packLine{Content{Name: in.Name}, []Ingredient{in}})
		}
	} else {
		m.listed = make([]packLine, len(contents))
		if err := parallel(len(contents), func(i int) error {
			ings, err := e.lookUp(ctx, contents[i].Name)
			m.listed[i] = packLine{contents[i], ings}
			return err
		}); err != nil {
			return m, err
		}
	}
	for _, l := range m.listed {
		for _, in := range l.is {
			if !slices.ContainsFunc(m.Ingredients, func(x Ingredient) bool { return x.Name == in.Name }) {
				m.Ingredients = append(m.Ingredients, in)
			}
		}
	}
	return m, nil
}

// covers reports whether every listed ingredient is in the checked brand, so a
// different product that shares its name is not mistaken for it.
func covers(brand []string, contents []Content) bool {
	return !slices.ContainsFunc(contents, func(c Content) bool {
		return !slices.ContainsFunc(brand, func(n string) bool { return sameName(c.Name, n) })
	})
}

func sameName(a, b string) bool {
	a, b = plainName(a), plainName(b)
	return a == b || strings.HasPrefix(a, b+" ") || strings.HasPrefix(b, a+" ")
}

// spellings fixes names in the Indian list that RxNorm does not know.
var spellings = map[string]string{
	"tazobactum": "tazobactam", "amoxycillin": "amoxicillin", "levo-carnitine": "levocarnitine", "levo carnitine": "levocarnitine",
	"paracetamol/acetaminophen": "paracetamol", "oxetacaine": "oxethazaine", "menotrophin": "menotropins",
	"l-ornithine l-aspartate": "ornithine", "human insulin/soluble insulin": "insulin, regular, human",
	"docosahexanoic acid(dha)": "docosahexaenoic acid", "dehydroepiandrosterone": "prasterone", "trioxasalen": "trioxsalen",
	"methyl sulfonyl methane": "dimethyl sulfone", "recombinant follicle stimulating hormone": "follitropin",
	"sultamicillin tosilate": "sultamicillin", "vitamin d3": "cholecalciferol",
}

var (
	bracketRE = regexp.MustCompile(`\s*\([^)]*\)`)
	saltRE    = regexp.MustCompile(`\s+(hydrochloride|dihydrochloride|hydrobromide|sodium|potassium|calcium|magnesium|maleate|mesylate|besylate|tosylate|tosilate|succinate|tartrate|bitartrate|fumarate|citrate|phosphate|sulph?ate|acetate|nitrate|proxetil|axetil|etabonate|pivoxil|monohydrate|dihydrate|trihydrate)$`)
)

func plainName(s string) string {
	s = strings.TrimSpace(bracketRE.ReplaceAllString(strings.ToLower(s), ""))
	if fix := spellings[s]; fix != "" {
		return fix
	}
	return s
}

// lookUp finds an ingredient by name, then without its salt. A name RxNorm does
// not know is kept as it is, so the app can say it has no label for it.
func (e *Engine) lookUp(ctx context.Context, name string) ([]Ingredient, error) {
	n := plainName(name)
	for {
		ings, err := e.rxnorm(ctx, n)
		if err != nil || len(ings) > 0 {
			return ings, err
		}
		short := saltRE.ReplaceAllString(n, "")
		if short == n {
			return []Ingredient{{Name: plainName(name)}}, nil
		}
		n = short
	}
}

// labelNames lists ingredients that RxNorm and US labels name differently.
// Without these the label looks missing. "medcheck brands" helps spot more.
var labelNames = map[string]string{
	"mefenamate":       "mefenamic acid",
	"ursodeoxycholate": "ursodiol",
}

func (e *Engine) rxnorm(ctx context.Context, name string) ([]Ingredient, error) {
	var id struct {
		IDGroup struct {
			RxnormID []string `json:"rxnormId"`
		} `json:"idGroup"`
	}
	if _, err := e.getJSON(ctx, e.RxNav+"/rxcui.json?search=2&name="+url.QueryEscape(name), &id); err != nil {
		return nil, err
	}
	if len(id.IDGroup.RxnormID) == 0 {
		return nil, nil
	}
	return e.ingredientsOf(ctx, id.IDGroup.RxnormID[0], name)
}

// ingredientsOf lists the ingredients of an RxNorm entry. name is what the
// person knows it by, if that could be another name for a single ingredient.
func (e *Engine) ingredientsOf(ctx context.Context, rxcui, name string) ([]Ingredient, error) {
	var rel struct {
		RelatedGroup struct {
			ConceptGroup []struct {
				ConceptProperties []struct{ RxCUI, Name string }
			}
		}
	}
	if _, err := e.getJSON(ctx, e.RxNav+"/rxcui/"+rxcui+"/related.json?tty=IN", &rel); err != nil {
		return nil, err
	}
	var out []Ingredient
	for _, g := range rel.RelatedGroup.ConceptGroup {
		for _, c := range g.ConceptProperties {
			out = append(out, Ingredient{Name: strings.ToLower(c.Name), RxCUI: c.RxCUI})
		}
	}
	// Only a single-ingredient result can treat the typed name as an alias.
	if len(out) == 1 && name != "" && out[0].Name != name {
		out[0].Aliases = []string{name}
	}
	for i := range out {
		atc, classes, err := e.atc(ctx, out[i].RxCUI)
		if err != nil {
			return nil, err
		}
		out[i].ATC, out[i].Classes = atc, classes
		if n := labelNames[out[i].Name]; n != "" && !slices.Contains(out[i].Aliases, n) {
			out[i].Aliases = append(out[i].Aliases, n)
		}
	}
	return out, nil
}

func (e *Engine) atc(ctx context.Context, rxcui string) (codes, names []string, err error) {
	var r struct {
		RxclassDrugInfoList struct {
			RxclassDrugInfo []struct {
				MinConcept struct {
					RxCUI string `json:"rxcui"`
				} `json:"minConcept"`
				RxclassMinConceptItem struct {
					ClassID   string `json:"classId"`
					ClassName string `json:"className"`
				} `json:"rxclassMinConceptItem"`
			} `json:"rxclassDrugInfo"`
		} `json:"rxclassDrugInfoList"`
	}
	if _, err := e.getJSON(ctx, e.RxNav+"/rxclass/class/byRxcui.json?relaSource=ATC&rxcui="+rxcui, &r); err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for _, d := range r.RxclassDrugInfoList.RxclassDrugInfo {
		// Skip classes that belong to combination products.
		if d.MinConcept.RxCUI == rxcui && !seen[d.RxclassMinConceptItem.ClassID] {
			seen[d.RxclassMinConceptItem.ClassID] = true
			codes = append(codes, d.RxclassMinConceptItem.ClassID)
			names = append(names, strings.ToLower(d.RxclassMinConceptItem.ClassName))
		}
	}
	sort.Strings(codes)
	return codes, names, nil
}
