package engine

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestCheckedList(t *testing.T) {
	var list checkedList
	if err := json.Unmarshal(checkedData, &list); err != nil {
		t.Fatal(err)
	}
	c, err := loadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	okSource := func(name string, o origin) {
		if u, err := url.Parse(o.Source); err != nil || u.Host == "" || (o.SourceType != "manufacturer" && o.SourceType != "pharmacy") {
			t.Errorf("%s: bad source %+v", name, o)
		}
	}
	for _, p := range list.Products {
		okSource(p.Name, p.origin)
		if len(p.Contents) == 0 || p.Maker == "" {
			t.Errorf("%s has no contents or maker", p.Name)
		}
		if u := p.Uses; u != nil && (u.Text == "" || u.Source == "" || !strings.HasPrefix(u.URL, "https://")) {
			t.Errorf("%s: bad uses %+v", p.Name, u)
		}
	}
	for _, r := range list.Recipes {
		okSource(r.Names[0], r.origin)
		for _, n := range r.Names {
			i := slices.IndexFunc(c.items, func(it Item) bool { return it.Name == n && it.checked != nil && it.Country == "India" })
			if i < 0 {
				t.Errorf("the recipe for %q was not used", n)
			} else if it := c.items[i]; it.Partial || len(it.Contents) < len(r.Ingredients) {
				t.Errorf("%q is still incomplete: %+v", n, it.Contents)
			}
		}
	}
}

func TestRecipeNeedsMatchingContents(t *testing.T) {
	c := &catalog{byID: map[string]int{}, items: []Item{
		{ID: "in:1", Name: "Same Name", Country: "India", Partial: true, Contents: []Content{{"caffeine", "30mg"}, {"aspirin", ""}}},
		{ID: "in:2", Name: "Same Name", Country: "India", Partial: true, Contents: []Content{{"caffeine", "30mg"}, {"paracetamol", ""}}},
	}}
	err := c.addChecked([]byte(`{"recipes":[{"names":["Same Name"],"ingredients":["paracetamol","caffeine","phenylephrine"],"source":"https://x.example","sourceType":"pharmacy"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if a := c.items[0]; !a.Partial || len(a.Contents) != 2 {
		t.Errorf("a different product must keep its own contents: %+v", a)
	}
	if b := c.items[1]; b.Partial || len(b.Contents) != 3 || b.Contents[0].Strength != "30mg" || b.Contents[2] != (Content{Name: "phenylephrine"}) {
		t.Errorf("got %+v", b)
	}
}

func TestCommonShopProductsAreFound(t *testing.T) {
	e, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{"becosules": "Becosules Capsule", "shelcal": "Shelcal 500 Tablet", "volini gel": "Volini Gel", "dettol liquid": "Dettol Antiseptic Liquid",
		"i pill": "i-pill Tablet", "liv 52": "Liv.52 Tablet", "vicks": "Vicks VapoRub", "eno": "Eno Fruit Salt", "omnigel": "Omnigel"} {
		if r := e.Search(q, "India", 5); len(r.Items) == 0 || r.Items[0].Name != want {
			t.Errorf("%q: got %+v", q, r.Items)
		}
	}
	if r := e.Search("paracetamol", "", 1); r.Items[0].Country != "" {
		t.Errorf("the plain ingredient must stay first, got %s", r.Items[0].Name)
	}
}

func TestSupplementIsNotDescribedAsAnotherProduct(t *testing.T) {
	e := fake(t, 404)
	for _, n := range []string{"copper", "niacinamide"} {
		u, err := e.uses(t.Context(), Ingredient{Name: n, RxCUI: "1"}, n, -1)
		if err != nil || u == nil || !u.IsSummary {
			t.Errorf("%s: %+v, %v", n, u, err)
		}
	}
	if !homeopathicRE.MatchString("For relief of headache due to sensitivity to or exposure to glutamate.") {
		t.Error("a homeopathic label must be skipped")
	}
}
