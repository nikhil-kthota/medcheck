package engine

import (
	"context"
	"strings"
	"testing"
)

func TestSearch(t *testing.T) {
	e, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		query, country, first string
		close                 bool
	}{
		{"zerodol sp", "", "zerodol-sp", false},
		{"ZERODOL-SP", "India", "zerodol-sp", false},
		{"paracetamol", "", "paracetamol", false},
		{"tylenol", "US", "tylenol", false},
		{"zerodl", "", "zerodol", true},
	} {
		r := e.Search(c.query, c.country, 10)
		if len(r.Items) == 0 || !strings.HasPrefix(strings.ToLower(r.Items[0].Name), c.first) || r.Close != c.close {
			t.Errorf("%q in %q: total %d, close %v, first %+v", c.query, c.country, r.Total, r.Close, r.Items[:min(1, len(r.Items))])
		}
		for _, it := range r.Items {
			if c.country != "" && it.Country != c.country {
				t.Errorf("%q: %s is from %q, not %q", c.query, it.Name, it.Country, c.country)
			}
		}
	}
	if r := e.Search("qqqqxzzv", "", 10); len(r.Items) != 0 {
		t.Errorf("nonsense found %+v", r.Items[0])
	}
	if r := e.Search("  ", "", 10); len(r.Items) != 0 {
		t.Error("an empty search must find nothing")
	}
}

func TestMedicineOutageIsNotAnEmptyAnswer(t *testing.T) {
	e := fake(t, 500)
	e.MedlinePlus = e.OpenFDA // also down
	id := e.Search("paracetamol", "", 1).Items[0].ID
	med, ok, err := e.Medicine(context.Background(), id)
	if err != nil || !ok || len(med.Parts) != 1 {
		t.Fatalf("got %+v, %v, %v", med, ok, err)
	}
	if p := med.Parts[0]; p.Uses != nil || !p.Unavailable {
		t.Errorf("an outage must be marked unavailable: %+v", p)
	}
	if _, ok, _ := e.Medicine(context.Background(), "in:nope"); ok {
		t.Error("an unknown ID must not open")
	}
}

func TestPartialListIsNotReportedAsNoMention(t *testing.T) {
	e := fake(t, 404)
	e.MedlinePlus = e.OpenFDA
	var cut Item
	for _, it := range e.catalog.items {
		if it.Partial {
			cut = it
			break
		}
	}
	if cut.ID == "" {
		t.Fatal("the list has no shortened medicine")
	}
	r, err := e.Check(context.Background(), []string{cut.ID, "Crocin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Findings {
		if f.Status == NoMention {
			t.Errorf("%s has unlisted ingredients, got %+v", cut.Name, f)
		}
	}
}

func TestWrittenUses(t *testing.T) {
	for name, u := range writtenUses {
		if u.Text == "" || u.Source == "" || u.Title == "" || !strings.HasPrefix(u.URL, "https://") || !u.IsSummary || name != strings.ToLower(name) {
			t.Errorf("%s: %+v", name, u)
		}
	}
}

func TestSplitUses(t *testing.T) {
	uses, works := splitUses("Examplol is used to treat pain. It is in a class of medications called analgesics. It works by calming nerves. Take it with food.")
	if uses != "Examplol is used to treat pain." || !strings.HasPrefix(works, "It is in a class") || strings.Contains(works, "food") {
		t.Errorf("%q / %q", uses, works)
	}
}

func TestLabelUsesDropsHeadingAndReferences(t *testing.T) {
	if got := labelUses("1 INDICATIONS AND USAGE Examplol is indicated for pain [see Warnings (5.1)]."); got != "Examplol is indicated for pain." {
		t.Errorf("%q", got)
	}
}

func TestFormOf(t *testing.T) {
	if formOf("Volini Gel") == formOf("Voveran 50 Tablet") || formOf("Voveran 50 Tablet") != -1 {
		t.Error("a gel and a tablet must differ")
	}
}

func TestPlainLists(t *testing.T) {
	for in, want := range map[string]string{
		"Atorvastatin is used to    reduce the risk of heart attack  decrease cholesterol (a fat) Atorvastatin is in a class of medications called statins. It works by slowing it.": "Atorvastatin is used to reduce the risk of heart attack; decrease cholesterol (a fat).",
		"Semaglutide is used for the following:   to control blood sugar.  to assist with weight loss.\u00a0 Semaglutide is in a class of medications called incretin mimetics.":     "Semaglutide is used for the following: to control blood sugar; to assist with weight loss.",
		"Amoxicillin is used to    treat infections  eliminate H. pylori, a bacteria Amoxicillin is in a class of medications called penicillins.":                                   "Amoxicillin is used to treat infections; eliminate H. pylori, a bacteria.",
		"Ibuprofen is used to relieve pain. Ibuprofen is in a class of medications called NSAIDs.":                                                                                   "Ibuprofen is used to relieve pain.",
	} {
		if got, works := splitUses(plainLists(in)); got != want || works == "" {
			t.Errorf("got %q / %q", got, works)
		}
	}
}
