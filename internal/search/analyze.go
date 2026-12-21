package search

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/blevesearch/snowballstem"
	"github.com/blevesearch/snowballstem/arabic"
	"github.com/blevesearch/snowballstem/danish"
	"github.com/blevesearch/snowballstem/dutch"
	"github.com/blevesearch/snowballstem/english"
	"github.com/blevesearch/snowballstem/finnish"
	"github.com/blevesearch/snowballstem/french"
	"github.com/blevesearch/snowballstem/german"
	"github.com/blevesearch/snowballstem/hungarian"
	"github.com/blevesearch/snowballstem/irish"
	"github.com/blevesearch/snowballstem/italian"
	"github.com/blevesearch/snowballstem/norwegian"
	"github.com/blevesearch/snowballstem/portuguese"
	"github.com/blevesearch/snowballstem/romanian"
	"github.com/blevesearch/snowballstem/russian"
	"github.com/blevesearch/snowballstem/spanish"
	"github.com/blevesearch/snowballstem/swedish"
	"github.com/blevesearch/snowballstem/tamil"
	"github.com/blevesearch/snowballstem/turkish"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// How a text becomes terms. A word is a run of letters and digits ("E-Mail" is two words, "2026" one). Its term is the
// word in small letters, reduced to its stem by the rules of its language (Snowball: "Beiträge" and "Beitrag" are both
// "beitrag", "running" and "runs" both "run"), without accents and umlauts ("café" is "cafe", "Straße" "strasse"). The
// words of a query become terms the same way, so that every form of a word finds the others. A language without rules
// of its own keeps its words as they are written (in small letters, without accents).

// stemmers are the rules of the languages Snowball knows, by their code (ISO 639-1).
var stemmers = map[string]func(*snowballstem.Env) bool{
	"ar": arabic.Stem, "da": danish.Stem, "de": german.Stem, "en": english.Stem, "es": spanish.Stem,
	"fi": finnish.Stem, "fr": french.Stem, "ga": irish.Stem, "hu": hungarian.Stem, "it": italian.Stem,
	"nb": norwegian.Stem, "nl": dutch.Stem, "nn": norwegian.Stem, "no": norwegian.Stem, "pt": portuguese.Stem,
	"ro": romanian.Stem, "ru": russian.Stem, "sv": swedish.Stem, "ta": tamil.Stem, "tr": turkish.Stem,
}

// stemmerOf returns the rules of a language ("de", "de-CH"); nil for one without.
func stemmerOf(lang string) func(*snowballstem.Env) bool {
	primary, _, _ := strings.Cut(strings.ToLower(lang), "-")
	return stemmers[primary]
}

// term is the term of a word in a language (see the top of this file).
func term(word, lang string) string {
	lower := strings.ToLower(word)
	if stem := stemmerOf(lang); stem != nil {
		env := snowballstem.NewEnv(lower)
		stem(env)
		lower = env.Current()
	}
	return fold(lower)
}

// foldMarks takes the accents off letters: "é" is "e", "ü" is "u". A transformer of its own for every word: one keeps
// state, and pages are indexed and searches answered side by side.
func foldMarks() transform.Transformer {
	return transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
}

// letters that are no letter with an accent, but are written with two others where there are no such letters
var foldLetters = strings.NewReplacer("ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "đ", "d", "ł", "l", "þ", "th")

// fold writes a word (in small letters) without accents and special letters, as the terms are.
func fold(lower string) string {
	ascii := true
	for i := range len(lower) {
		if lower[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return lower
	}
	folded, _, err := transform.String(foldMarks(), foldLetters.Replace(lower))
	if err != nil {
		return lower
	}
	return folded
}

// words calls fn with every word of text and where it stands (text[from:to]).
func words(text string, fn func(word string, from, to int)) {
	start := -1
	for i, r := range text {
		inWord := unicode.IsLetter(r) || unicode.IsDigit(r) || start >= 0 && unicode.Is(unicode.Mn, r)
		switch {
		case inWord && start < 0:
			start = i
		case !inWord && start >= 0:
			fn(text[start:i], start, i)
			start = -1
		}
	}
	if start >= 0 {
		fn(text[start:], start, len(text))
	}
}

// stopwords are the words of a language that say little about what a page is about. A query leaves them out, unless it
// holds nothing else ("Wann ist die Versammlung" looks for "Versammlung"; "The Who" for both words).
var stopwords = map[string]map[string]bool{
	"de": setOf("aber", "alle", "als", "also", "am", "an", "auch", "auf", "aus", "bei", "bin", "bis", "da", "dann",
		"das", "dass", "dem", "den", "der", "des", "die", "dies", "diese", "doch", "du", "ein", "eine", "einem",
		"einen", "einer", "eines", "er", "es", "für", "hat", "ich", "ihr", "im", "in", "ist", "ja", "kann", "man",
		"mit", "nach", "nicht", "noch", "nur", "ob", "oder", "sich", "sie", "sind", "so", "um", "und", "uns", "vom",
		"von", "vor", "war", "was", "wenn", "wer", "wie", "wir", "wird", "wo", "zu", "zum", "zur", "über"),
	"en": setOf("a", "about", "an", "and", "are", "as", "at", "be", "but", "by", "can", "do", "for", "from", "has",
		"have", "how", "i", "if", "in", "into", "is", "it", "its", "my", "no", "not", "of", "on", "or", "our", "so",
		"than", "that", "the", "their", "then", "there", "these", "this", "to", "was", "we", "what", "when",
		"where", "which", "who", "why", "will", "with", "you", "your"),
}

func setOf(list ...string) map[string]bool {
	set := make(map[string]bool, len(list))
	for _, word := range list {
		set[word] = true
	}
	return set
}

// isStopword says whether a word (in small letters) is a stopword of the language.
func isStopword(lower, lang string) bool {
	primary, _, _ := strings.Cut(strings.ToLower(lang), "-")
	return stopwords[primary][lower]
}
