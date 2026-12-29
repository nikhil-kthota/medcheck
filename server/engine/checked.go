package engine

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Hand-checked additions to the downloaded lists. Every entry names the page
// its contents were read from.
//
//go:embed data/indian_products.json
var checkedData []byte

// origin is the page a hand-checked entry comes from.
type origin struct {
	Source     string `json:"source"`
	SourceType string `json:"sourceType"` // "manufacturer" or "pharmacy"
}

func (o origin) describe() (title string, official bool) {
	if o.SourceType == "manufacturer" {
		return "the maker's site", true
	}
	return "an Indian pharmacy site", false
}

type checkedList struct {
	// Products are common Indian products the downloaded list leaves out.
	Products []struct {
		Name     string    `json:"name"`
		Maker    string    `json:"maker"`
		Contents []Content `json:"contents"`
		Partial  bool      `json:"partial"` // the page names only the key ingredients
		Shelf    bool      `json:"shelf"`
		Uses     *Uses     `json:"uses"` // for the whole product; without it each ingredient gets its own
		origin
	} `json:"products"`
	// Recipes give all ingredients of products the downloaded list cuts to two.
	Recipes []struct {
		Names       []string `json:"names"`
		Ingredients []string `json:"ingredients"`
		origin
	} `json:"recipes"`
}

// addChecked completes the cut-short recipes and puts the missing products
// ahead of the brand lists, behind the plain ingredients.
func (c *catalog) addChecked(data []byte) error {
	var list checkedList
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	recipes := map[string]int{}
	for i, r := range list.Recipes {
		for _, n := range r.Names {
			if _, dup := recipes[n]; dup {
				return fmt.Errorf("two recipes for %q", n)
			}
			recipes[n] = i
		}
	}
	for i := range c.items {
		it := &c.items[i]
		if !it.Partial || it.Country != "India" {
			continue
		}
		// The listed ingredients must agree, or it is another product with that name.
		if at, ok := recipes[it.Name]; ok && covers(list.Recipes[at].Ingredients, it.Contents) {
			r := list.Recipes[at]
			it.Contents, it.Partial, it.checked = fill(it.Contents, r.Ingredients), false, &r.origin
		}
	}
	var add []Item
	for _, p := range list.Products {
		if p.Uses != nil {
			p.Uses.IsSummary = true
		}
		key := searchKey(p.Name)
		add = append(add, Item{ID: "mk:" + strings.ReplaceAll(key, " ", "-"), Name: p.Name, Maker: p.Maker, Country: "India",
			Contents: p.Contents, Partial: p.Partial, key: key, checked: &p.origin, whole: p.Uses, shelf: p.Shelf})
	}
	at := max(0, slices.IndexFunc(c.items, func(it Item) bool { return it.Country != "" }))
	c.items = slices.Insert(c.items, at, add...)
	clear(c.byID)
	for i, it := range c.items {
		if _, dup := c.byID[it.ID]; dup {
			return fmt.Errorf("two medicines have the ID %q", it.ID)
		}
		c.byID[it.ID] = i
	}
	return nil
}

// fill adds the ingredients the list left out. Their strengths stay unknown.
func fill(contents []Content, all []string) []Content {
	contents = slices.Clone(contents)
	for _, n := range all {
		if !slices.ContainsFunc(contents, func(c Content) bool { return sameName(c.Name, n) }) {
			contents = append(contents, Content{Name: n})
		}
	}
	return contents
}
