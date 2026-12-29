package main

import (
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The official lists that "build-list" downloads when they are not in the folder.
var officialLists = map[string]string{
	"ema.json":      "https://www.ema.europa.eu/en/documents/report/medicines-output-medicines_json-report_en.json",
	"rx.json":       "https://rxnav.nlm.nih.gov/REST/allconcepts.json?tty=IN+BN",
	"ca.json":       "https://health-products.canada.ca/api/drug/drugproduct/?lang=en&type=json",
	"castatus.json": "https://health-products.canada.ca/api/drug/status/?lang=en&type=json",
	"caai.json":     "https://health-products.canada.ca/api/drug/activeingredient/?lang=en&type=json",
}

type listWriter struct {
	w    io.Writer
	seen map[string]bool
	n    map[string]int
}

var spaceRE = regexp.MustCompile(`\s+`)

// add writes one line: id, name, maker, flags, contents, link, uses.
func (l *listWriter) add(id, name, maker, flags string, contents []string, link, uses string) {
	src := id[:2]
	fields := []string{id, name, maker, flags, strings.Join(contents, ";"), link, uses}
	for i := range fields {
		fields[i] = strings.TrimSpace(spaceRE.ReplaceAllString(fields[i], " "))
	}
	key := strings.ToLower(src + strings.Join(fields[1:5], "\t"))
	if fields[1] == "" || l.seen[key] {
		return
	}
	l.seen[key] = true
	l.n[src]++
	fmt.Fprintln(l.w, strings.Join(fields, "\t"))
}

// buildList turns the Indian list in folder, plus four official lists, into the
// one the app searches.
func buildList(folder, out string) error {
	client := &http.Client{Timeout: 2 * time.Minute}
	for name, url := range officialLists {
		file := filepath.Join(folder, name)
		if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
			if err := download(client, url, file); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	z, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	l := &listWriter{w: z, seen: map[string]bool{}, n: map[string]int{}}

	// Plain ingredients come first, so "paracetamol" opens paracetamol itself.
	indian, err := readIndian(filepath.Join(folder, "full.csv"))
	if err != nil {
		return err
	}
	common := map[string]int{}
	for _, r := range indian {
		for _, c := range r.contents {
			n, _, _ := strings.Cut(c, "|")
			common[n]++
		}
	}
	names := make([]string, 0, len(common))
	for n := range common {
		names = append(names, n)
	}
	slices.SortFunc(names, func(a, b string) int {
		if d := common[b] - common[a]; d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	generic := map[string]bool{}
	addGeneric := func(n string) {
		if !generic[n] {
			generic[n] = true
			l.add("gn:"+n, strings.ToUpper(n[:1])+n[1:], "", "", []string{n}, "", "")
		}
	}
	for _, n := range names {
		addGeneric(n)
	}
	var rx struct {
		MinConceptGroup struct {
			MinConcept []struct{ RxCUI, Name, TTY string }
		}
	}
	if err := readJSON(folder, "rx.json", &rx); err != nil {
		return err
	}
	for _, c := range rx.MinConceptGroup.MinConcept {
		if c.TTY == "IN" && !strings.ContainsAny(c.Name, ";|\t") {
			addGeneric(strings.ToLower(c.Name))
		}
	}
	for _, r := range indian {
		l.add("in:"+r.id, r.name, r.maker, r.flags, r.contents, "", "")
	}
	if err := addEurope(folder, l); err != nil {
		return err
	}
	if err := addCanada(folder, l); err != nil {
		return err
	}
	for _, c := range rx.MinConceptGroup.MinConcept {
		if c.TTY == "BN" {
			l.add("us:"+c.RxCUI, c.Name, "", "", nil, "", "")
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	log.Print("medicines: ", l.n)
	return f.Close()
}

type indianRow struct {
	id, name, maker, flags string
	contents               []string
}

var lastBracket = regexp.MustCompile(`^(.*?)\s*\(([^()]*)\)\s*$`)

func content(s string) string {
	s = strings.NewReplacer(";", ",", "|", "/").Replace(strings.TrimSpace(s))
	if m := lastBracket.FindStringSubmatch(s); m != nil && m[1] != "" {
		if m[2] == "NA" {
			m[2] = ""
		}
		return strings.ToLower(strings.TrimSpace(m[1])) + "|" + m[2]
	}
	return strings.ToLower(s) + "|"
}

func readIndian(file string) ([]indianRow, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.LazyQuotes = true
	r.ReuseRecord = true
	head, err := r.Read()
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.TrimPrefix(h, "\ufeff")] = i
	}
	for _, need := range []string{"id", "name", "manufacturer_name", "Is_discontinued", "short_composition1", "short_composition2", "salt_composition"} {
		if _, ok := col[need]; !ok {
			return nil, fmt.Errorf("the Indian list has no %q column", need)
		}
	}
	var out []indianRow
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		row := indianRow{id: strings.Clone(rec[col["id"]]), name: strings.Clone(rec[col["name"]]), maker: strings.Clone(rec[col["manufacturer_name"]])}
		if rec[col["Is_discontinued"]] == "TRUE" {
			row.flags = "d"
		}
		parts := []string{rec[col["short_composition1"]], rec[col["short_composition2"]]}
		if full := rec[col["salt_composition"]]; strings.TrimSpace(full) != "" {
			parts = strings.Split(full, " + ")
		} else if strings.TrimSpace(parts[1]) != "" && strings.HasSuffix(parts[1], " ") {
			// The list keeps two ingredients and cuts the rest, which leaves a
			// trailing space. It did so in 657 of the 663 rows with a known
			// longer list, and in none of the 1,606 with exactly two.
			row.flags += "p"
		}
		for _, p := range parts {
			if strings.TrimSpace(p) != "" {
				row.contents = append(row.contents, content(p))
			}
		}
		out = append(out, row)
	}
}

func addEurope(folder string, l *listWriter) error {
	var list struct{ Data []map[string]string }
	if err := readJSON(folder, "ema.json", &list); err != nil {
		return err
	}
	for _, m := range list.Data {
		if m["category"] != "Human" || m["medicine_status"] != "Authorised" {
			continue
		}
		var contents []string
		for _, s := range strings.FieldsFunc(m["active_substance"], func(r rune) bool { return r == ';' || r == '/' }) {
			if s = strings.TrimSpace(s); s != "" {
				contents = append(contents, strings.ToLower(strings.ReplaceAll(s, "|", " "))+"|")
			}
		}
		l.add("eu:"+strings.ReplaceAll(strings.TrimPrefix(m["ema_product_number"], "EMEA/H/"), "/", "-"), m["name_of_medicine"],
			m["marketing_authorisation_developer_applicant_holder"], "", contents, m["medicine_url"], m["therapeutic_indication"])
	}
	return nil
}

func addCanada(folder string, l *listWriter) error {
	var products []struct {
		Code    int    `json:"drug_code"`
		Class   string `json:"class_name"`
		Brand   string `json:"brand_name"`
		Company string `json:"company_name"`
	}
	var status []struct {
		Code   int    `json:"drug_code"`
		Status string `json:"status"`
	}
	var active []struct {
		Code     int    `json:"drug_code"`
		Name     string `json:"ingredient_name"`
		Strength string `json:"strength"`
		Unit     string `json:"strength_unit"`
	}
	if err := errors.Join(readJSON(folder, "ca.json", &products), readJSON(folder, "castatus.json", &status), readJSON(folder, "caai.json", &active)); err != nil {
		return err
	}
	marketed := map[int]bool{}
	for _, s := range status {
		marketed[s.Code] = marketed[s.Code] || s.Status == "Marketed"
	}
	contents := map[int][]string{}
	for _, a := range active {
		name, _, _ := strings.Cut(a.Name, " (") // "VITAMIN E (D-ALPHA TOCOPHEROL)"
		clean := strings.NewReplacer(";", ",", "|", "/").Replace(name)
		contents[a.Code] = append(contents[a.Code], strings.ToLower(clean)+"|"+strings.TrimSpace(a.Strength+" "+strings.ToLower(a.Unit)))
	}
	for _, p := range products {
		if marketed[p.Code] && p.Class == "Human" && len(contents[p.Code]) > 0 {
			l.add(fmt.Sprintf("ca:%d", p.Code), p.Brand, p.Company, "", contents[p.Code],
				fmt.Sprintf("https://health-products.canada.ca/dpd-bdpp/info?lang=eng&code=%d", p.Code), "")
		}
	}
	return nil
}

func readJSON(folder, name string, v any) error {
	f, err := os.Open(filepath.Join(folder, name))
	if err != nil {
		return err
	}
	defer f.Close()
	if err := json.NewDecoder(f).Decode(v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func download(client *http.Client, url, file string) error {
	res, err := client.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	return os.WriteFile(file, b, 0o644)
}
