package render

import (
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/camus-cms/camus/internal/model"
)

// Alphabet is the pages of a folder from A to Z, for a register: every letter of the alphabet in its order, those
// without a page too (a template shows them, but links none), and what begins with another sign (a digit, another
// script) under "#" at the front.
type Alphabet struct {
	Letters []*AlphabetLetter
	Count   int // the entries, the other names included
}

// AlphabetLetter is a letter of a register and its entries in their order.
type AlphabetLetter struct {
	Letter string // "A", or "#" for what begins with no letter of the alphabet
	ID     string // for an anchor: "a", or "other"
	Items  []*AlphabetItem
}

// AlphabetItem is an entry of a register: a page under its title, or under another name of it.
type AlphabetItem struct {
	Title string       // the title of the page, or its other name
	Model *model.Model // the page
	Alias bool         // an entry under another name of the page ("Perso", which leads to "Personalausweis")
	key   string       // what it is sorted by (see sortKey)
}

const defaultAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// Alphabetical returns the pages of a folder from A to Z, for a register of services, terms or people:
//
//	{{ $r := .Env.Alphabetical (dict "source" "/services" "type" "service" "aliases" "aliases") }}
//	<nav>{{ range $r.Letters }}
//	  {{ if .Items }}<a href="#{{.ID}}">{{.Letter}}</a>{{ else }}<span>{{.Letter}}</span>{{ end }}
//	{{ end }}</nav>
//	{{ range $r.Letters }}{{ if .Items }}<h2 id="{{.ID}}">{{.Letter}}</h2>
//	  {{ range .Items }}<a href="{{$.Env.URL .Model}}">{{.Title}}</a>{{ end }}{{ end }}{{ end }}
//
// options: source (content path, default "/"; subfolders count), type (only pages of this type; default every type),
// aliases (a field of the pages, a list or a text with one name per line: further names under which each is listed as
// well), letters (the alphabet, default A to Z). The entries are sorted as a list of words is
// sorted in German (DIN 5007): a letter with a mark as the letter without it (Ä as A, é as e), ß as ss, without regard
// to case; so are they put under their letters. An alphabet of its own, in which Å follows Z as in Swedish, is not
// known.
func (e *Env) Alphabetical(opts map[string]any) (*Alphabet, error) {
	source := optText(opts, "source", "/")
	typ := optText(opts, "type", "")
	aliasField := optText(opts, "aliases", "")
	letters := strings.ToUpper(optText(opts, "letters", defaultAlphabet))

	models, err := e.gather(source, e.collectFolder)
	if err != nil {
		return nil, err
	}
	var items []*AlphabetItem
	for _, pageModel := range models {
		if typ != "" && pageModel.Type != typ {
			continue
		}
		if title := strings.TrimSpace(pageModel.Title); title != "" {
			items = append(items, &AlphabetItem{Title: title, Model: pageModel, key: sortKey(title)})
		}
		if aliasField != "" {
			for _, alias := range aliasNames(pageModel.Fields[aliasField]) {
				items = append(items, &AlphabetItem{Title: alias, Model: pageModel, Alias: true, key: sortKey(alias)})
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].key != items[j].key {
			return items[i].key < items[j].key
		}
		return items[i].Title < items[j].Title
	})

	alphabet := &Alphabet{Count: len(items)}
	other := &AlphabetLetter{Letter: "#", ID: "other"}
	byLetter := map[rune]*AlphabetLetter{}
	for _, letter := range letters {
		if byLetter[letter] == nil {
			byLetter[letter] = &AlphabetLetter{Letter: string(letter), ID: strings.ToLower(string(letter))}
			alphabet.Letters = append(alphabet.Letters, byLetter[letter])
		}
	}
	for _, item := range items {
		key := []rune(strings.ToUpper(item.key))
		if len(key) > 0 && byLetter[key[0]] != nil {
			byLetter[key[0]].Items = append(byLetter[key[0]].Items, item)
		} else {
			other.Items = append(other.Items, item)
		}
	}
	if len(other.Items) > 0 {
		alphabet.Letters = append([]*AlphabetLetter{other}, alphabet.Letters...)
	}
	return alphabet, nil
}

// aliasNames reads the further names of a page: a list, or a text with one name per line.
func aliasNames(value any) []string {
	var names []string
	add := func(s string) {
		for _, line := range strings.Split(s, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				names = append(names, line)
			}
		}
	}
	switch value := value.(type) {
	case string:
		add(value)
	case []any:
		for _, v := range value {
			if s, ok := v.(string); ok {
				add(s)
			}
		}
	case []string:
		for _, s := range value {
			add(s)
		}
	}
	return names
}

// sortKey is what a title is sorted and put under its letter by: in lower case, without the marks of its letters, ß
// as ss, and without what precedes its first letter or digit (quotation marks, a bracket).
func sortKey(title string) string {
	// the marks off the letters (é → e, Ä → A); a transformer of its own, since one keeps state
	unmark := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	key, _, err := transform.String(unmark, strings.ToLower(title))
	if err != nil {
		key = strings.ToLower(title)
	}
	key = strings.ReplaceAll(key, "ß", "ss")
	return strings.TrimLeftFunc(key, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
