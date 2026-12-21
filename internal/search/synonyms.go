package search

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Synonyms are the words the search of a site takes for one another, a list of rules per language: what the site
// sets in its settings (_site.yaml, fields.synonyms). A rule is a line:
//
//	car, automobile, auto        the words find one another
//	fruit => apple, pear         the words left of => find those right of it as well, not the other way round
//	# a note                     a line that begins with # says nothing to the search, nor does an empty one
//
// A word of a rule may be several ("New York, NYC"); they count where they stand one after the other. A query that
// holds a word of a rule (in any of its forms, see analyze.go) finds the pages that hold one it stands for as well, a
// little behind those that hold the word itself. Words in quotes are taken as written, without their synonyms; a word
// of a rule is never a stopword. A nil *Synonyms has no rules.
type Synonyms struct {
	lists map[string]*synonymList // by language
}

// synonymList is the rules of one language: the words of the rules, by the term of their first word.
type synonymList struct {
	byFirst map[string][]*synonymKey // the longest first
}

// synonymKey is a word of the rules (one or more words, as terms) and what it finds besides itself (as terms).
type synonymKey struct {
	terms []string
	finds [][]string
}

// The limits of the rules of a language.
const (
	MaxSynonymRules = 1000 // lines of a language
	maxSynonymLine  = 1000 // letters of a line
	maxSynonymWords = 5    // words of one word of a rule
	weightSynonym   = 0.9  // how much a synonym counts, against the word itself (1)
)

// SynonymProblem is a line of a list that is no rule.
type SynonymProblem struct {
	Lang    string `json:"lang"`
	Line    int    `json:"line"` // its number in the list, from 1
	Text    string `json:"text"`
	Code    string `json:"code"` // what is wrong, as one of the Problem… codes
	Message string `json:"message"`
}

// What is wrong with a line that is no rule (SynonymProblem.Code).
const (
	ProblemOneWord  = "one-word" // a single word, which finds nothing besides itself
	ProblemArrows   = "arrows"   // more than one =>
	ProblemEmpty    = "empty"    // nothing between two commas, or on one side of =>
	ProblemWords    = "words"    // a word of more than five words
	ProblemLong     = "long"     // a line of more than 1000 letters
	ProblemRules    = "rules"    // more than MaxSynonymRules rules
	ProblemLanguage = "language" // a language the site does not have
)

// problemMessages say what is wrong, by the code.
var problemMessages = map[string]string{
	ProblemOneWord:  "a rule names two words or more, apart by commas, or words => words",
	ProblemArrows:   "a rule has one => at most",
	ProblemEmpty:    "a word is missing between the commas, or on a side of =>",
	ProblemWords:    fmt.Sprintf("words taken together, as New York, are %d at most", maxSynonymWords),
	ProblemLong:     fmt.Sprintf("a line has at most %d letters", maxSynonymLine),
	ProblemRules:    fmt.Sprintf("a language has at most %d rules", MaxSynonymRules),
	ProblemLanguage: "the site has no such language",
}

// NewSynonymProblem is a problem of the code with the message that goes with it.
func NewSynonymProblem(lang string, line int, text, code string) SynonymProblem {
	return SynonymProblem{Lang: lang, Line: line, Text: text, Code: code, Message: problemMessages[code]}
}

func (p SynonymProblem) Error() string {
	return fmt.Sprintf("synonyms %s, line %d (%q): %s", p.Lang, p.Line, p.Text, p.Message)
}

// ParseSynonyms reads the rules of each language (language → lines) and returns them with the lines that are no rule,
// which it leaves out. nil without any rule.
func ParseSynonyms(lists map[string][]string) (*Synonyms, []SynonymProblem) {
	var problems []SynonymProblem
	out := &Synonyms{lists: map[string]*synonymList{}}
	langs := make([]string, 0, len(lists))
	for lang := range lists {
		langs = append(langs, lang)
	}
	slices.Sort(langs)
	for _, lang := range langs {
		list := &synonymList{byFirst: map[string][]*synonymKey{}}
		rules := 0
		for i, line := range lists[lang] {
			text := strings.TrimSpace(line)
			if text == "" || strings.HasPrefix(text, "#") {
				continue
			}
			if rules++; rules > MaxSynonymRules {
				problems = append(problems, NewSynonymProblem(lang, i+1, text, ProblemRules))
				break
			}
			from, to, code := parseRule(text, lang)
			if code != "" {
				problems = append(problems, NewSynonymProblem(lang, i+1, text, code))
				continue
			}
			for _, key := range from {
				list.add(key, to)
			}
		}
		for first, keys := range list.byFirst {
			slices.SortStableFunc(keys, func(a, b *synonymKey) int { return len(b.terms) - len(a.terms) })
			list.byFirst[first] = keys
		}
		if len(list.byFirst) > 0 {
			out.lists[lang] = list
		}
	}
	if len(out.lists) == 0 {
		return nil, problems
	}
	return out, problems
}

// parseRule reads a line: the words that find others (as terms) and the words they find; the code of the problem
// where it is no rule.
func parseRule(text, lang string) (from, to [][]string, code string) {
	if utf8.RuneCountInString(text) > maxSynonymLine {
		return nil, nil, ProblemLong
	}
	left, right, oneWay := strings.Cut(text, "=>")
	if oneWay && strings.Contains(right, "=>") {
		return nil, nil, ProblemArrows
	}
	if from, code = parseWords(left, lang); code != "" {
		return nil, nil, code
	}
	if !oneWay {
		if len(from) < 2 {
			return nil, nil, ProblemOneWord
		}
		return from, from, ""
	}
	if to, code = parseWords(right, lang); code != "" {
		return nil, nil, code
	}
	return from, to, ""
}

// parseWords reads the words of one side of a rule, apart by commas, each as its terms.
func parseWords(side, lang string) ([][]string, string) {
	var out [][]string
	for entry := range strings.SplitSeq(side, ",") {
		var terms []string
		words(entry, func(word string, _, _ int) { terms = append(terms, term(word, lang)) })
		switch {
		case len(terms) == 0:
			return nil, ProblemEmpty
		case len(terms) > maxSynonymWords:
			return nil, ProblemWords
		}
		if !slices.ContainsFunc(out, func(other []string) bool { return slices.Equal(other, terms) }) {
			out = append(out, terms)
		}
	}
	return out, ""
}

// add lets key find the words of to (but itself).
func (l *synonymList) add(key []string, to [][]string) {
	var found *synonymKey
	for _, other := range l.byFirst[key[0]] {
		if slices.Equal(other.terms, key) {
			found = other
			break
		}
	}
	if found == nil {
		found = &synonymKey{terms: key}
		l.byFirst[key[0]] = append(l.byFirst[key[0]], found)
	}
	for _, words := range to {
		if !slices.Equal(words, key) &&
			!slices.ContainsFunc(found.finds, func(other []string) bool { return slices.Equal(other, words) }) {
			found.finds = append(found.finds, words)
		}
	}
}

// match finds the longest word of the rules of the languages that the words of a query begin with: how many words of
// the query it takes, the terms they are in each language that has the rule (own) and what they find besides; taken 0
// for none.
func (s *Synonyms) match(query []string, langs []string) (taken int, own, finds [][]string) {
	if s == nil || len(query) == 0 {
		return 0, nil, nil
	}
	for _, lang := range langs {
		list := s.lists[lang]
		if list == nil {
			continue
		}
		first := term(query[0], lang)
		for _, key := range list.byFirst[first] {
			if len(key.terms) > len(query) || len(key.terms) < taken || !startsWith(query, key.terms, lang) {
				continue
			}
			if len(key.terms) > taken {
				taken, own, finds = len(key.terms), nil, nil
			}
			own = appendNew(own, key.terms)
			for _, words := range key.finds {
				finds = appendNew(finds, words)
			}
			break // the longest of this language
		}
	}
	return taken, own, finds
}

// startsWith says whether the words of a query begin with the terms in a language.
func startsWith(query, terms []string, lang string) bool {
	for k, want := range terms {
		if term(query[k], lang) != want {
			return false
		}
	}
	return true
}

// appendNew appends words to a list where it holds them not yet.
func appendNew(list [][]string, words []string) [][]string {
	if slices.ContainsFunc(list, func(other []string) bool { return slices.Equal(other, words) }) {
		return list
	}
	return append(list, words)
}
