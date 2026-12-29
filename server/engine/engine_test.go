package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"Dolo 650": "dolo", "Dolo 650mg Tablet": "dolo", "PAN-D": "pan d", "Pan 40": "pan",
		"Telma-H 40": "telma h", "Ecosprin-AV 75": "ecosprin av", "  ": "", "Ecosprin 75 mg": "ecosprin",
	} {
		if got := normalize(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

// fake serves RxNorm where "crocin" is a different substance, as it is in the
// real data.
func fake(t *testing.T, labelStatus int) *Engine {
	t.Helper()
	ids := map[string]string{"crocin": "999", "paracetamol": "161"}
	names := map[string]string{"999": "crocin", "161": "acetaminophen"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/rx/rxcui.json"):
			if id := ids[r.URL.Query().Get("name")]; id != "" {
				w.Write([]byte(`{"idGroup":{"rxnormId":["` + id + `"]}}`))
			} else {
				w.Write([]byte(`{"idGroup":{}}`))
			}
		case strings.HasSuffix(r.URL.Path, "/related.json"):
			id := strings.Split(r.URL.Path, "/")[3]
			w.Write([]byte(`{"relatedGroup":{"conceptGroup":[{"conceptProperties":[{"rxcui":"` + id + `","name":"` + names[id] + `"}]}]}}`))
		case strings.HasPrefix(r.URL.Path, "/rx/rxclass"):
			w.Write([]byte(`{}`))
		default:
			w.WriteHeader(labelStatus)
		}
	}))
	t.Cleanup(srv.Close)
	e, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	e.RxNav, e.OpenFDA = srv.URL+"/rx", srv.URL+"/fda"
	return e
}

func TestCrocinIsParacetamol(t *testing.T) {
	m, err := fake(t, 404).Resolve(context.Background(), "Crocin")
	if err != nil {
		t.Fatal(err)
	}
	if m.MatchedBy != "indian_brand" || len(m.Ingredients) != 1 || m.Ingredients[0].Name != "acetaminophen" {
		t.Fatalf("got %+v", m)
	}
}

func TestUnknownVariantIsNotGuessed(t *testing.T) {
	m, err := fake(t, 404).Resolve(context.Background(), "Crocin Pain Relief")
	if err != nil || m.Found {
		t.Fatalf("got %+v, %v", m, err)
	}
}

func TestOutageIsAnError(t *testing.T) {
	if _, err := fake(t, 500).Check(context.Background(), []string{"Crocin"}); err == nil {
		t.Fatal("an outage must not look like an empty result")
	}
}

func TestMissingLabelsAreReported(t *testing.T) {
	e, _ := New("")
	a, b := Ingredient{Name: "madeupine", ATC: []string{"V03AX"}}, Ingredient{Name: "inventol", ATC: []string{"V03AX"}}
	l := []Label{{Parts: []Passage{{"Warnings", "Nothing relevant."}}}}
	if f := e.compare(a, b, nil, nil); f.Status != Unavailable {
		t.Error(f.Status)
	}
	if f := e.compare(a, b, l, nil); f.Status != Incomplete || f.MissingLabels[0] != "inventol" {
		t.Error(f)
	}
	if f := e.compare(a, b, l, l); f.Status != NoMention {
		t.Error(f.Status)
	}
}

func TestClassMatching(t *testing.T) {
	e, _ := New("")
	warfarin := Ingredient{Name: "warfarin", ATC: []string{"B01AA"}}
	ibuprofen := Ingredient{Name: "ibuprofen", ATC: []string{"M01AE"}}
	nimesulide := Ingredient{Name: "nimesulide", ATC: []string{"M01AX"}}
	lab := func(s string) []Label { return []Label{{Parts: []Passage{{"Warnings", s}}}} }

	if ev := e.search(warfarin, ibuprofen, lab("NSAIDs raise the risk of bleeding.")); len(ev) != 1 || ev[0].ViaClass != "NSAIDs" {
		t.Errorf("group warning missed: %+v", ev)
	}
	if ev := e.search(ibuprofen, nimesulide, lab("NSAIDs may cause stomach bleeding.")); len(ev) != 0 {
		t.Errorf("a label describing its own class is not an interaction: %+v", ev)
	}
	if ev := e.search(ibuprofen, nimesulide, lab("Avoid use with other NSAIDs.")); len(ev) != 1 {
		t.Errorf("same-class warning missed: %+v", ev)
	}
}

func TestSharedClassIgnoresThirdMedicine(t *testing.T) {
	find := finder("arbs?", true)
	if m := find("Toxicity was reported during concomitant administration of lithium with ARBs."); m != "" {
		t.Errorf("matched a lithium warning: %q", m)
	}
	if find("Avoid concomitant use of an ACE inhibitor and ARB.") == "" || find("Dual blockade with ARBs is harmful.") == "" {
		t.Error("missed a warning about combining the class")
	}
}

func TestNoIssueIsFlagged(t *testing.T) {
	e, _ := New("")
	ev := e.search(Ingredient{Name: "pantoprazole"}, Ingredient{Name: "clopidogrel"},
		[]Label{{Parts: []Passage{{"Drug interactions", "Use with clopidogrel had no clinically important effect."}}}})
	if len(ev) != 1 || !ev[0].SaysNoIssue {
		t.Fatalf("got %+v", ev)
	}
}

func TestNoIssueNeverSoftensAWarning(t *testing.T) {
	if saysNoIssue("Warfarin had no significant effect on levels. However, bleeding was reported.", "Warfarin") {
		t.Fatal("a passage that also warns must not be flagged")
	}
}

func TestAnimalStudiesAreIgnored(t *testing.T) {
	e, _ := New("")
	ev := e.search(Ingredient{Name: "albuterol"}, Ingredient{Name: "propranolol"},
		[]Label{{Parts: []Passage{{"Precautions", "In rats this effect was blocked by propranolol."}}}})
	if len(ev) != 0 {
		t.Fatalf("got %+v", ev)
	}
}

func TestBrandListIsWellFormed(t *testing.T) {
	brands, err := loadBrands()
	if err != nil {
		t.Fatal(err)
	}
	for k, b := range brands {
		if k == "" || len(b.Ingredients) == 0 || !strings.HasPrefix(b.Source, "https://") ||
			(b.SourceType != "manufacturer" && b.SourceType != "pharmacy") {
			t.Errorf("bad entry: %+v", b)
		}
	}
	for _, pair := range [][2]string{{"Pan 40", "Pan-D"}, {"Telma 40", "Telma-H"}, {"Zerodol-P", "Zerodol-SP"}, {"Ecosprin 75", "Ecosprin-AV 75"}} {
		a, b := brands[normalize(pair[0])], brands[normalize(pair[1])]
		if a.Brand == "" || b.Brand == "" || a.Brand == b.Brand {
			t.Errorf("%v must be different medicines, got %q and %q", pair, a.Brand, b.Brand)
		}
	}
}

func TestOfficialSummaries(t *testing.T) {
	e, _ := New("")
	atc := regexp.MustCompile(`^([A-Z]\d\d[A-Z]{0,2}|CYP3A4)$`)
	for name, l := range e.summaries {
		if l.Country == "" || l.Title == "" || l.Section == "" || !strings.HasPrefix(l.URL, "https://") || len(l.Statements) == 0 {
			t.Errorf("%s: incomplete entry", name)
		}
		for _, s := range l.Statements {
			if s.Term == "" || s.Summary == "" || len(s.Names)+len(s.ATC) == 0 {
				t.Errorf("%s: incomplete statement %+v", name, s)
			}
			for _, c := range s.ATC {
				if !atc.MatchString(c) {
					t.Errorf("%s: bad ATC prefix %q", name, c)
				}
			}
		}
	}
	nim, ace := Ingredient{Name: "nimesulide", ATC: []string{"M01AX"}}, Ingredient{Name: "acenocoumarol", ATC: []string{"B01AA"}}
	if f := e.compare(nim, ace, nil, nil); f.Status != Mentioned || len(f.Evidence) != 2 || !f.Evidence[0].IsSummary {
		t.Errorf("got %+v", f)
	}
	if ev := e.search(nim, Ingredient{Name: "digoxin"}, nil); len(ev) != 1 || !ev[0].SaysNoIssue {
		t.Errorf("got %+v", ev)
	}
}

func TestUnknownGroupIsNotAClearResult(t *testing.T) {
	e, _ := New("")
	l := []Label{{Parts: []Passage{{"Warnings", "Nothing relevant."}}}}
	f := e.compare(Ingredient{Name: "a", ATC: []string{"V03AX"}}, Ingredient{Name: "b"}, l, l)
	if f.Status != Incomplete || len(f.UnknownGroups) != 1 {
		t.Errorf("got %+v", f)
	}
}

func effectsOf(on, text string) string {
	var ids []string
	for _, p := range Explain(Finding{Evidence: []Evidence{{Text: text, MatchedOn: on}}}) {
		ids = append(ids, p.Effect)
	}
	return strings.Join(ids, ",")
}

func TestExplainUsesOnlyWhatTheLabelTiesToThePair(t *testing.T) {
	for _, c := range []struct{ on, text, want string }{
		{"NSAIDs", "NSAIDs increase the risk of bleeding.", "bleeding"},
		{"NSAIDs", "Short studies failed to show that NSAIDs affected prothrombin time.", ""},
		{"NSAID", "NSAIDs: Increased risk of renal impairment and loss of effect ( 7 ) Do not co-administer aliskiren in patients with diabetes ( 7 )", "kidneys"},
		{"simvastatin", "These include rhabdomyolysis with simvastatin; hypoglycemia with disopyramide; and hypotension with verapamil.", "muscles"},
		{"allopurinol", "Take care in the presence of impaired renal function or with allopurinol.", ""},
		{"phenytoin", "Inducers include phenytoin. 7.2 Drugs that Increase Bleeding Risk are listed below.", ""},
		{"ibuprofen", "Use with ibuprofen needs care. Coadministration of methotrexate with nitrous oxide increases the risk of toxicity.", ""},
		{"tramadol", "Use with tramadol needs care. Concomitant use may cause respiratory depression.", "breathing"},
		{"methotrexate", "Caution should be used when NSAIDs are given with methotrexate.", "caution"},
		{"diuretics", "Hypokalemia from diuretics can worsen, especially when the recommended dose of the beta-agonist is exceeded.", "potassium"},
		{"dydrogesterone", "Phenytoin and dydrogesterone may change bleeding patterns.", ""},
	} {
		if got := effectsOf(c.on, c.text); got != c.want {
			t.Errorf("%q: got %q, want %q", c.text, got, c.want)
		}
	}
}

func TestContraindicationSectionMeansAvoid(t *testing.T) {
	for text, want := range map[string]int{
		"4 CONTRAINDICATIONS Administration to patients using organic nitrates.":        1,
		"Known hypersensitivity to other nitrates or nitrites.":                         0,
		"Patients who had asthma or allergic reactions after taking aspirin, nitrates.": 0,
	} {
		f := Finding{Evidence: []Evidence{{Section: "Contraindications", Text: text, MatchedOn: "nitrates"}}}
		if got := len(Explain(f)); got != want {
			t.Errorf("%q: %d points, want %d", text, got, want)
		}
	}
}

func TestPointsNeverReassureOrAdvise(t *testing.T) {
	bad := regexp.MustCompile(`(?i)\b(safe|harmless|no risk|you should|stop taking|fatal|deadly)\b`)
	for _, x := range effects {
		if bad.MatchString(x.Text) || !strings.HasPrefix(x.Text, "The label ") {
			t.Errorf("%s: %q", x.ID, x.Text)
		}
	}
}

func TestAskWithoutAIStillFlagsUrgentQuestions(t *testing.T) {
	e := fake(t, 404)
	e.AI.URL = "http://127.0.0.1:1"
	r, err := e.Ask(context.Background(), []string{"Crocin"}, "I took too many tablets", 3)
	if !errors.Is(err, ErrAI) || r.Urgent == "" {
		t.Errorf("got %v %+v", err, r)
	}
	if _, err := e.Check(context.Background(), []string{"Crocin", "Dolo 650"}); err != nil {
		t.Errorf("checking must not need the AI: %v", err)
	}
	if urgentRE.MatchString("Can I drink alcohol?") || !urgentRE.MatchString("my lips and face are swelling") {
		t.Error("urgent wording")
	}
}

func TestSplitKeepsAllText(t *testing.T) {
	text := strings.Repeat("Avoid use with warfarin. Monitor INR closely. ", 40)
	if n := strings.Count(strings.Join(split(text), " "), "warfarin"); n < 40 {
		t.Fatalf("lost text: %d", n)
	}
}

func TestSlowEmbeddingCarriesOnWhereItStopped(t *testing.T) {
	calls, broken := 0, true
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 2 && broken {
			w.WriteHeader(500)
			return
		}
		var in struct{ Input []string }
		json.NewDecoder(r.Body).Decode(&in)
		json.NewEncoder(w).Encode(map[string]any{"embeddings": make([][]float32, len(in.Input))})
	}))
	defer ai.Close()
	e := &Engine{CacheDir: t.TempDir(), AI: &AI{URL: ai.URL, EmbedModel: "m", HTTP: ai.Client()}}
	texts := make([]string, 40)
	if _, err := e.embedPassages(t.Context(), texts); err == nil {
		t.Fatal("the failure must be reported")
	}
	v, err := e.embedPassages(t.Context(), texts)
	if err != nil || len(v) != 40 || calls != 3 {
		t.Errorf("%d vectors, %d calls, %v", len(v), calls, err)
	}
}
