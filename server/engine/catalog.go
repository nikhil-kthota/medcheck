package engine

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// Built by "medcheck build-list" from the lists named in catalogSources.
//
//go:embed data/medicines.tsv.gz
var catalogData []byte

// Content is one ingredient as the source lists it.
type Content struct {
	Name     string `json:"name"`
	Strength string `json:"strength,omitempty"`
}

// Item is one medicine someone can search for.
type Item struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Maker        string    `json:"maker,omitempty"`
	Country      string    `json:"country"`            // empty for a plain ingredient
	Contents     []Content `json:"contents,omitempty"` // empty means they are looked up when opened
	Partial      bool      `json:"partial,omitempty"`  // the source left some ingredients out
	Discontinued bool      `json:"discontinued,omitempty"`

	url, uses string
	key       string  // searchable form of the name
	checked   *origin // set when the contents were checked by hand
	whole     *Uses
	shelf     bool
}

// The two letters before the colon in an ID say which list it came from.
var catalogSources = map[string]struct{ country, title, url string }{
	"in": {"India", "Indian Medicine Dataset, an unofficial list copied from a pharmacy site", "https://github.com/junioralive/Indian-Medicine-Dataset"},
	"ca": {"Canada", "Health Canada's Drug Product Database", "https://health-products.canada.ca/dpd-bdpp/"},
	"eu": {"Europe", "the European Medicines Agency", ""},
	"us": {"US", "RxNorm, the US medicine names database", "https://mor.nlm.nih.gov/RxNav/search?searchBy=RXCUI&searchTerm="},
	"gn": {"", "RxNorm, the US medicine names database", "https://mor.nlm.nih.gov/RxNav/search?searchBy=String&searchTerm="},
}

type catalog struct {
	items []Item
	byID  map[string]int
}

var loadCatalog = sync.OnceValues(func() (*catalog, error) {
	c, err := readCatalog(catalogData)
	if err != nil {
		return nil, err
	}
	return c, c.addChecked(checkedData)
})

func readCatalog(data []byte) (*catalog, error) {
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	c := &catalog{byID: map[string]int{}}
	sc := bufio.NewScanner(z)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 7 {
			return nil, fmt.Errorf("medicine list line %d has %d fields", len(c.items)+1, len(f))
		}
		src, _, _ := strings.Cut(f[0], ":")
		it := Item{ID: f[0], Name: f[1], Maker: f[2], Country: catalogSources[src].country,
			Partial: strings.Contains(f[3], "p"), Discontinued: strings.Contains(f[3], "d"), url: f[5], uses: f[6], key: searchKey(f[1])}
		if f[4] != "" {
			for _, x := range strings.Split(f[4], ";") {
				n, s, _ := strings.Cut(x, "|")
				it.Contents = append(it.Contents, Content{n, s})
			}
		}
		c.byID[it.ID] = len(c.items)
		c.items = append(c.items, it)
	}
	return c, sc.Err()
}

// searchKey keeps letters and digits, so "Pan-D" and "pan d" find each other.
// A dot stays only after a digit: "2.5mg", but "Liv.52" is also "liv 52".
func searchKey(s string) string {
	prev := ' '
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		keep := unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' && unicode.IsDigit(prev)
		prev = r
		return !keep
	}), " ")
}

type SearchResult struct {
	Items []Item `json:"items"`
	Total int    `json:"total"`
	Close bool   `json:"close"` // nothing matched as typed; these are similar names
}

// Search reads only the list on this computer. Better matches come first and
// the lists' own order, which puts common medicines early, breaks ties.
func (e *Engine) Search(query, country string, limit int) SearchResult {
	res := SearchResult{Items: []Item{}}
	q := searchKey(query)
	if q == "" {
		return res
	}
	type hit struct{ i, rank int }
	collect := func(rank func(*Item) int) (hits []hit) {
		for i := range e.catalog.items {
			it := &e.catalog.items[i]
			if country != "" && it.Country != country {
				continue
			}
			if r := rank(it); r >= 0 {
				if it.Discontinued {
					r += 100
				}
				hits = append(hits, hit{i, r})
			}
		}
		return hits
	}
	words := strings.Fields(q)
	hits := collect(func(it *Item) int { return matchRank(it, q, words) })
	if len(hits) == 0 && len(q) >= 4 {
		// Only the first word is compared: strengths and forms are rarely misspelt.
		w := words[0]
		allowed := 1
		if len(w) >= 7 {
			allowed = 2
		}
		hits = collect(func(it *Item) int {
			first, _, _ := strings.Cut(it.key, " ")
			if first == "" || w[0] != first[0] || max(len(first)-len(w), len(w)-len(first)) > allowed {
				return -1
			}
			if d := distance(w, first); d <= allowed {
				return d
			}
			return -1
		})
		res.Close = len(hits) > 0
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(a.rank, b.rank) })
	res.Total = len(hits)
	for _, h := range hits[:min(limit, len(hits))] {
		res.Items = append(res.Items, e.catalog.items[h.i])
	}
	return res
}

func matchRank(it *Item, q string, words []string) int {
	switch rest, ok := strings.CutPrefix(it.key, q); {
	case ok && rest == "":
		return 0
	case ok && rest[0] == ' ':
		return 1
	case ok:
		return 2
	}
	inName, inContents := true, true
	for _, w := range words {
		inName = inName && wordStarts(it.key, w)
		if inContents && !inName {
			inContents = slices.ContainsFunc(it.Contents, func(c Content) bool { return wordStarts(strings.ToLower(c.Name), w) }) || wordStarts(it.key, w)
		}
	}
	switch {
	case inName:
		return 3
	case inContents:
		return 4 + len(it.Contents) // the plain medicine before combinations
	}
	return -1
}

// wordStarts reports whether any word of s starts with w.
func wordStarts(s, w string) bool {
	for at := 0; ; {
		i := strings.Index(s[at:], w)
		if i < 0 {
			return false
		}
		if at += i; at == 0 || s[at-1] == ' ' || s[at-1] == '-' {
			return true
		}
		at++
	}
}

// distance counts the single-letter edits between two words. Swapping two
// neighbouring letters counts as one.
func distance(a, b string) int {
	x, y := []rune(a), []rune(b)
	prev2, prev, cur := make([]int, len(y)+1), make([]int, len(y)+1), make([]int, len(y)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(x); i++ {
		cur[0] = i
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(y)]
}

// Shelf lists the first product of each hand-checked Indian brand, and some
// common products the downloaded list leaves out.
func (e *Engine) Shelf() []Item {
	out := []Item{}
	seen := map[string]bool{}
	for _, it := range e.catalog.items {
		if it.Country != "India" || it.Discontinued {
			continue
		}
		if it.shelf {
			out = append(out, it)
		} else if b, ok := e.brands[normalize(it.Name)]; ok && !seen[b.Brand] {
			seen[b.Brand] = true
			out = append(out, it)
		}
	}
	return out
}
