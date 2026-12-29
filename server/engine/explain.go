package engine

import (
	"regexp"
	"strings"
)

// Point is a plain-language line about a pair. Text is always one of the fixed
// sentences in effects. Tested local models reversed or dropped some warnings
// when they wrote or chose these lines, so exact rules do it instead.
type Point struct {
	Effect   string `json:"effect"`
	Text     string `json:"text"`
	Evidence int    `json:"evidence"` // index into the finding's evidence
	Sentence string `json:"sentence"` // the label sentence it rests on
}

type effect struct {
	ID, Text string
	re       *regexp.Regexp // the sentence must contain this
}

func eff(id, text, pattern string) effect {
	return effect{id, text, wordRE(pattern)}
}

// effects are deliberately neutral about which medicine affects which, and add
// no severity. The label sentence is always shown next to them.
var effects = []effect{
	eff("avoid", "The label advises against this combination.",
		`contraindicated|should not be (used|administered|given|taken|co-?administered|combined|prescribed)|should be avoided|not recommended|do not (use|take|administer|co-?administer)|avoid (the )?(concomitant|concurrent|combined|co-?administration|combination|use|using|this)|suspend|refrain`),
	eff("ask", "The label says to ask a doctor or pharmacist before using both.", `ask a doctor( or pharmacist)?`),
	eff("bleeding", "The label links this combination to a higher risk of bleeding.",
		`bleed\w*|ha?emorrhag\w*`),
	eff("clotting", "The label says this combination can change how blood thinners work or how blood clots.",
		`inr|prothrombin( time)?|coagulation times?|clotting|(anti-?platelet|anticoagula\w+) (effect|activity)|strengthens? anticoagulants|effects? of (oral )?anticoagulants|platelet inhibition`),
	eff("breathing", "The label warns that this combination can affect breathing.",
		`respiratory depression|bronchospasm|breathing`),
	eff("sleepiness", "The label warns of more sleepiness or slower reactions with this combination.",
		`sedation|drows\w+|somnolence|cns depress(ion|ant effects)|alertness|psychomotor \w+|coma`),
	eff("serotonin", "The label warns of serotonin syndrome, a reaction caused by too much serotonin.",
		`serotonin syndrome`),
	eff("heart_rhythm", "The label mentions effects on heart rhythm with this combination.",
		`qt|qtc|arrhythmias?|torsades?|bradycardia|heart rhythm`),
	eff("low_blood_pressure", "The label warns that blood pressure can drop with this combination.",
		`hypotens(ion|ive)|low blood pressure|decreased blood pressure|syncope`),
	eff("blood_pressure_control", "The label says this combination can make blood pressure treatment work less well.",
		`antihypertensive effects?|effect of blood pressure medicines|blood pressure effect`),
	eff("kidneys", "The label mentions kidney problems with this combination.",
		`renal (function|impairment|failure|insufficiency|toxicity)|nephrotoxic\w*|kidney (problems|risk|damage|toxicity|function)`),
	eff("potassium", "The label mentions effects on potassium levels with this combination.",
		`hyp(er|o)kal\w+|potassium (levels?|retention)|serum potassium`),
	eff("blood_sugar", "The label says this combination can affect blood sugar.",
		`hypoglyc(a)?emia|blood (sugar|glucose)|glucose|sugar-lowering|hypoglyc(a)?emic (effects?|treatment)`),
	eff("muscles", "The label warns of muscle damage with this combination.",
		`myopathy|rhabdomyolysis`),
	eff("seizures", "The label mentions seizures with this combination.",
		`convulsions?|seizures?`),
	eff("level", "The label says this combination can change how much of a medicine is in the body.",
		`(concentrations?|levels?|exposure|auc|metabolism|absorption|clearance)`),
	eff("side_effects", "The label says this combination can increase side effects.",
		`(increased?|more|enhanced?|higher|greater|rais\w+|potentiate\w*)[^.]{0,60}(toxicity|adverse (reactions|effects)|side effects)|toxicity[^.]{0,30}increas\w*`),
	eff("dose", "The label mentions a dose limit or dose change for this combination. That is for a doctor or pharmacist to decide.",
		`(adjust|reduc|decreas|exceed|limit)\w*[^.]{0,40} dos(es?|age)|dos(es?|age)[^.]{0,40}(adjust|reduc|decreas|exceed|limit)\w*`),
	eff("caution", "The label calls for caution when both are used.",
		`(with )?caution(ed|s)?`),
	eff("monitoring", "The label calls for closer checks when both are used.",
		`monitor\w*|closely`),
}

// followsOn matches a sentence that continues about the pair just named.
var followsOn = regexp.MustCompile(`(?i)^(this|the|such) (combination|concomitant use)\b|^(concomitant|combined|concurrent) use (can|may|could|increases|results|has|is|should)\b|^if (it|the combination) cannot`)

type candidate struct {
	evidence int
	sentence string
	effect   effect
}

// notAnEffect removes wording that names a condition the person already has, or
// a period pattern, so it is not mistaken for something the pair causes.
var notAnEffect = regexp.MustCompile(`(?i)\b(impaired|decreased|reduced|compromised|weaker) (hepatic |liver )?(or |and |\( ?[\d. ]+\) )*(renal|kidney)[^,.;]{0,20}|\b(with|have) (pre-?existing |severe(ly)? |moderate )*(renal|kidney)[^,.;]{0,20}|nephrotoxic (products|drugs|agents|medicines)|bleeding patterns?`)

// notADose removes "when the recommended dose is exceeded", which is a condition,
// not a dose limit for the pair.
var notADose = regexp.MustCompile(`(?i)\brecommended dos(e|age)[^.]{0,40}exceeded`)

// notALevel removes lab values that are not the amount of a medicine.
var notALevel = regexp.MustCompile(`(?i)\b(glucose|potassium|creatinine|tsh|sugar) (serum )?(concentrations?|levels?)|metabolism of serotonin`)

// noEffectRE spots a clause reporting that nothing happened.
var noEffectRE = regexp.MustCompile(`(?i)\b(failed to show|did not|was not (affected|changed)|were not (affected|changed)|has not been shown)\b`)

var clauseRE = regexp.MustCompile(`;|•|\[see[^\]]*\]|\( ?\d[\d., ]*\)`)

// headingRE splits off numbered headings such as "7.2 Drugs that ...".
var headingRE = regexp.MustCompile(`\b\d{1,2}\.\d{1,2} ([A-Z])`)

// continues matches "Can occur with ...", whose subject is the heading before it.
var continues = regexp.MustCompile(`(?i)^(can|may) (occur|be)\b`)

// maxGap keeps a warning from being taken from another entry in a long list.
const (
	maxGap   = 160
	avoidGap = 80 // "avoid" is the strongest line, so it needs the closest match
)

// candidates finds the effects a label ties to this pair: the medicine and the
// effect must be close together in the same clause.
func candidates(f Finding) []candidate {
	var out []candidate
	for i, ev := range f.Evidence {
		if ev.SaysNoIssue {
			continue
		}
		on, prev := false, ""
		for _, s := range sentences(ev.Text) {
			if continues.MatchString(s) {
				s = strings.TrimSpace(prev + " " + s)
			}
			prev = s
			named, follows := false, on && followsOn.MatchString(s)
			for _, clause := range clauseRE.Split(headingRE.ReplaceAllString(s, "; $1"), -1) {
				var at [][]int
				for _, w := range append([]string{ev.MatchedOn}, ev.terms...) {
					at = append(at, indexAll(plain(clause), plain(w))...)
				}
				named = named || len(at) > 0
				if (len(at) == 0 && !follows && !ev.IsSummary) || noIssueRE.MatchString(clause) || noEffectRE.MatchString(clause) {
					continue
				}
				text := blank(notAnEffect, plain(clause))
				for _, x := range effects {
					in, gap := text, maxGap
					switch x.ID {
					case "level":
						in = blank(notALevel, text)
					case "dose":
						in = blank(notADose, text)
					case "avoid":
						gap = avoidGap
					}
					if len(at) > 0 && x.ID == listed(clause) {
						out = append(out, candidate{i, s, x})
						continue
					}
					if x.ID == "avoid" && ev.Section == "Contraindications" && !historyRE.MatchString(clause) &&
						near(at, usingRE.FindAllStringIndex(text, -1), gap, false) {
						out = append(out, candidate{i, s, x})
						continue
					}
					if near(at, x.re.FindAllStringIndex(in, -1), gap, follows || ev.IsSummary) {
						out = append(out, candidate{i, s, x})
					}
				}
			}
			on = named || follows || ev.IsSummary
		}
	}
	return out
}

// In a contraindications section, "use of X" is itself the warning. Past
// reactions to X are about allergy, not about combining the two.
var (
	usingRE   = regexp.MustCompile(`\b(use|using|taking|receiving|administration|co-?administration)\b`)
	historyRE = regexp.MustCompile(`(?i)hypersensitiv|allerg|asthma|urticaria|reactions?\b`)
)

// listed names the effect of a list whose heading covers every entry, however
// long the list is.
func listed(clause string) string {
	switch {
	case bleedingListRE.MatchString(clause):
		return "bleeding"
	case sugarListRE.MatchString(clause):
		return "blood_sugar"
	}
	return ""
}

var (
	bleedingListRE = regexp.MustCompile(`(?i)\bdrugs that (can |may )?increase (the )?(risk of bleeding|bleeding risk)`)
	sugarListRE    = regexp.MustCompile(`(?i)\b(hypoglyc(a)?emic action|glucose-lowering effect)[^.]{0,60} (potentiated|increased|enhanced) by (certain|the following|other)`)
)

func blank(re *regexp.Regexp, s string) string {
	return re.ReplaceAllStringFunc(s, func(m string) string { return strings.Repeat("_", len(m)) })
}

func near(names, hits [][]int, gap int, anywhere bool) bool {
	for _, h := range hits {
		if anywhere {
			return true
		}
		for _, n := range names {
			if h[0]-n[1] <= gap && n[0]-h[1] <= gap {
				return true
			}
		}
	}
	return false
}

func indexAll(text, word string) [][]int {
	if word == "" {
		return nil
	}
	return regexp.MustCompile(regexp.QuoteMeta(word)).FindAllStringIndex(text, -1)
}

func plain(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// Explain returns at most four plain-language points for a finding. An empty
// result means "read the label text", never "nothing to worry about".
func Explain(f Finding) []Point {
	out := []Point{}
	cands := candidates(f)
	for _, x := range effects { // table order puts the most important first
		for _, c := range cands {
			if c.effect.ID == x.ID {
				out = append(out, Point{x.ID, x.Text, c.evidence, c.sentence})
				break
			}
		}
	}
	return out[:min(len(out), 4)]
}
