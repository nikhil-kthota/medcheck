package engine

import (
	"regexp"
	"slices"
	"strings"
)

// Labels often name a drug group instead of the medicine. Each ATC prefix (the
// WHO drug classification) maps to the words labels use for that group.
type drugClass struct { // ID is one or more ATC prefixes separated by "|"
	ID, Name string
	Pattern  string
}

var atcClasses = []drugClass{
	{"M01A", "NSAIDs", `nsaids?|non-?\s?steroidal anti-?\s?inflammatory`},
	{"B01AA", "anticoagulants", `anticoagulants?|vitamin k antagonists?|coumarins?|blood thinn\w+`},
	{"B01AC", "antiplatelet medicines", `anti-?platelet|platelet (aggregation )?inhibitors?`},
	{"N06AB", "SSRIs", `ssris?|(selective )?serotonin re-?uptake inhibitors?`},
	{"A02BC", "proton pump inhibitors", `proton pump inhibitors?|ppis?`},
	{"C10AA", "statins", `hmg-?\s?coa reductase inhibitors?|statins?`},
	{"C09AA", "ACE inhibitors", `ace[- ]inhibitors?|angiotensin[- ]converting enzyme`},
	{"C09CA", "angiotensin receptor blockers", `angiotensin (ii )?receptor (blockers?|antagonists?)|arbs?`},
	{"C07A", "beta-blockers", `beta-?\s?(adrenergic[- ])?(receptor )?(blockers?|blocking agents?|antagonists?)`},
	{"C03", "diuretics", `diuretics?`},
	{"J01FA", "macrolide antibiotics", `macrolides?`},
	{"J02A", "azole antifungals", `azole antifungals?|antifungals?`},
	{"A10BB", "sulfonylureas", `sulfonylureas?`},
	{"A10", "diabetes medicines", `anti-?diabetic|anti-?hyperglycemic|(oral )?hypoglycemic (agents?|drugs?)`},
	{"J01C", "penicillins", `penicillins?`},
	{"G04BE", "PDE5 inhibitors", `pde-?\s?5 inhibitors?|phosphodiesterase (type )?5`},
	{"C01DA", "nitrates", `nitrates?`},
	{"H02AB", "corticosteroids", `corticosteroids?`},
	{"N02A", "opioids", `opioids?`},
	{"C01AA", "digitalis medicines", `digitalis|cardiac glycosides?`},
	{"N02CC", "triptans", `triptans?`},
	{"N06A|N02CC|A04AA|N02AX", "serotonergic medicines", `serotonergic (drugs?|medic\w+|agents?)`},
	{"J01", "antibiotics", `antibiotics?`},
	{"N05BA|N03AE", "benzodiazepines", `benzodiazepines?`},
	{"N05A|N05B|N05C|N02A|N02BF|N03AA|N03AE|M03B|R06AE", "sedating medicines",
		`(cns|central nervous system)[- ]depressants?`},
}

// extraATC adds groups that labels use or that RxNorm does not return. US labels
// treat aspirin as an NSAID; the rest have no group in RxNorm at all.
var extraATC = map[string][]string{
	"aspirin":           {"M01A"},
	"mefenamate":        {"M01AG"},
	"levothyroxine":     {"H03AA"},
	"clavulanate":       {"J01CR"},
	"serratiopeptidase": {"M09AB"},
	"ursodeoxycholate":  {"A05AA"},
}

// notIn corrects groups that are wider than the wording in labels: bupropion is
// an antidepressant that does not act on serotonin.
var notIn = map[string][]string{"bupropion": {"serotonergic medicines"}}

// groupKnown is false when warnings written for a whole group cannot be found.
func groupKnown(in Ingredient) bool { return len(in.ATC)+len(extraATC[in.Name]) > 0 }

// Strong CYP3A4 inhibitors are a property of the medicine, not an ATC group.
var strongCYP3A4 = map[string]bool{
	"clarithromycin": true, "itraconazole": true, "ketoconazole": true,
	"posaconazole": true, "ritonavir": true, "voriconazole": true,
}

var cypClass = drugClass{"CYP3A4", "strong CYP3A4 inhibitors",
	`strong (inhibitors? of )?cyp\s?3a4?( inhibitors?)?|cyp\s?3a4 inhibitors?`}

func classesOf(in Ingredient) []drugClass {
	var out []drugClass
	codes := slices.Concat(in.ATC, extraATC[in.Name])
	for _, c := range atcClasses {
		if slices.ContainsFunc(codes, func(code string) bool {
			return !slices.Contains(notIn[in.Name], c.Name) && slices.ContainsFunc(strings.Split(c.ID, "|"), func(p string) bool { return strings.HasPrefix(code, p) })
		}) {
			out = append(out, c)
		}
	}
	if strongCYP3A4[in.Name] {
		out = append(out, cypClass)
	}
	return out
}

func wordRE(pattern string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)\b(` + pattern + `)\b`)
}

// thirdDrugRE spots "administration of lithium with <class>", where the warning
// is about a third medicine.
var thirdDrugRE = regexp.MustCompile(`(?i)\bof \w+ (and|with)\b`)

// finder returns a function that finds a class in a passage. When both medicines
// share the class, the label talks about its own class throughout, so only
// wording such as "other", "concomitant" or "dual" counts.
func finder(pattern string, shared bool) func(string) string {
	if !shared {
		return wordRE(pattern).FindString
	}
	re := regexp.MustCompile(`(?i)\b(other|another|additional|dual|concomitant(ly)?|concurrent(ly)?)\b[^.]{0,80}?\b(` + pattern + `)\b`)
	return func(text string) string {
		for _, m := range re.FindAllString(text, -1) {
			if !thirdDrugRE.MatchString(m) {
				return m
			}
		}
		return ""
	}
}
