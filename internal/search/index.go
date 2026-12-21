package search

import (
	"cmp"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// The fields of a document a search looks through, and how much a word in each counts (see Document).
const (
	fieldTitle = iota
	fieldKeywords
	fieldDescription
	fieldText
	fieldCount
)

var fieldWeights = [fieldCount]float64{4, 3, 2, 1}

// The parameters of BM25: how fast more of the same word stops counting (k1), and how much a long page is held against
// its words (b).
const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

// How much a word counts that only stands for the word of a query: one that begins with it, one that ends with it (a
// compound: "Versammlung" finds "Mitgliederversammlung"), one with a typo (one letter wrong, missing, too many or two
// swapped; two of them in a word of eight letters or more).
const (
	weightPrefix = 0.7
	weightSuffix = 0.6
	weightTypo1  = 0.5
	weightTypo2  = 0.3
	minPrefix    = 3    // letters a word needs before the words beginning with it count
	minSuffix    = 4    // letters a word needs before the words ending with it count
	minTypo      = 4    // letters a word needs before one with a typo counts
	minTypo2     = 8    // letters a word needs before one with two typos counts
	maxPrefixed  = 64   // words beginning with a word of a query that count, the most frequent first
	maxWords     = 10   // words of a query that count, phrases of a query that count, and words of a phrase
	maxText      = 1000 // letters of a query that are read; what comes after them is left out
)

// Index is what a search looks through: the documents of a site (or of every site, in the editorial UI), with the
// pages each term stands in.
type Index struct {
	docs   []Document
	terms  map[string]postings
	vocab  []string // the terms, sorted: for the words beginning with a word
	vocabR []string // the terms written backwards, sorted: for the words ending with a word
	length []float64
	avg    float64
	// seqs are the terms of each document in their order, by their number (postings.id), its fields parted by a 0:
	// for the phrases.
	seqs   [][]uint32
	langs  []string          // the languages of the documents
	shared []string          // the languages of the documents found in every language (Document.AllLanguages)
	pages  map[string]string // language → the address of the search page in it
}

// postings are the documents a term stands in, ascending, and how often, weighted by field; and its number.
type postings struct {
	id   uint32
	docs []int32
	tf   []float32
}

// Build makes the index of documents.
func Build(docs []Document) *Index {
	index := &Index{
		docs: docs, length: make([]float64, len(docs)), seqs: make([][]uint32, len(docs)), pages: map[string]string{},
	}
	counts := map[string]map[int32]float32{}
	ids := map[string]uint32{}
	langs, shared := map[string]bool{}, map[string]bool{}
	total := 0.0
	for i := range docs {
		doc := &docs[i]
		langs[doc.Lang] = true
		if doc.AllLanguages {
			shared[doc.Lang] = true
		}
		if doc.Type == TypeSearch && index.pages[doc.Lang] == "" {
			index.pages[doc.Lang] = doc.URL
		}
		var seq []uint32
		for field, text := range [fieldCount]string{doc.Title, doc.Keywords, doc.Description, doc.Text} {
			weight := fieldWeights[field]
			words(text, func(word string, _, _ int) {
				wordTerm := term(word, doc.Lang)
				if counts[wordTerm] == nil {
					counts[wordTerm] = map[int32]float32{}
					//nolint:gosec // G115: the number of a term; far fewer than 2³²
					ids[wordTerm] = uint32(len(ids) + 1)
				}
				//nolint:gosec // G115: the number of a document; an index holds far fewer
				counts[wordTerm][int32(i)] += float32(weight)
				index.length[i] += weight
				seq = append(seq, ids[wordTerm])
			})
			seq = append(seq, 0)
		}
		index.seqs[i] = slices.Clip(seq)
		total += index.length[i]
	}
	if len(docs) > 0 {
		index.avg = total / float64(len(docs))
	}
	index.terms = make(map[string]postings, len(counts))
	for termOf, byDoc := range counts {
		list := postings{id: ids[termOf], docs: make([]int32, 0, len(byDoc)), tf: make([]float32, 0, len(byDoc))}
		for doc := range byDoc {
			list.docs = append(list.docs, doc)
		}
		slices.Sort(list.docs)
		for _, doc := range list.docs {
			list.tf = append(list.tf, byDoc[doc])
		}
		index.terms[termOf] = list
		index.vocab = append(index.vocab, termOf)
	}
	sort.Strings(index.vocab)
	for _, t := range index.vocab {
		index.vocabR = append(index.vocabR, reverse(t))
	}
	sort.Strings(index.vocabR)
	for lang := range langs {
		index.langs = append(index.langs, lang)
	}
	sort.Strings(index.langs)
	for lang := range shared {
		index.shared = append(index.shared, lang)
	}
	sort.Strings(index.shared)
	return index
}

// Len is the number of documents.
func (x *Index) Len() int { return len(x.docs) }

// Documents returns the documents of the index (to be read, not changed).
func (x *Index) Documents() []Document { return x.docs }

// Page returns the address of the search page in a language, else that of the first language that has one; "" for an
// index without one (a site without a search page has no search).
func (x *Index) Page(lang string) string {
	if x == nil {
		return ""
	}
	if address := x.pages[lang]; address != "" {
		return address
	}
	for _, other := range x.langs {
		if address := x.pages[other]; address != "" {
			return address
		}
	}
	return ""
}

// Query is a search.
type Query struct {
	Text string
	// Lang is the language of the words and of the pages: a search finds only pages in it ("": in every language, the
	// words read by the rules of each).
	Lang string
	// Shows says whether the one who searches may see a page (see package access); nil: every one.
	Shows func(*Document) bool
	All   bool // also the pages the search of a site does not show (Document.Unlisted): the editorial UI
	// Now is when the search is made: a file whose rights expired before it is not found (Document.Until); zero: every
	// file is.
	Now time.Time
	// Synonyms are the words of the site that stand for one another (see Synonyms); nil: none.
	Synonyms *Synonyms
	// Offset and Limit choose the hits to return, the best first (Limit 0: 10).
	Offset, Limit int
}

// Results is what a search found.
type Results struct {
	Query string `json:"query"`
	Total int    `json:"total"` // the pages found
	// Partial: no page holds every word of the query; the hits hold some of them, those with the most first.
	Partial bool  `json:"partial,omitempty"`
	Hits    []Hit `json:"hits"`
}

// Hit is a page a search found: its document, its title and a passage of it with what was found marked.
type Hit struct {
	Doc     *Document `json:"-"`
	Score   float64   `json:"-"`
	Title   Marked    `json:"title"`
	Snippet Marked    `json:"snippet"`
}

// queryWord is a word of a query: as written (in small letters and folded) and as a term in each language; exact for
// a word of a phrase, which stands only for its own terms.
type queryWord struct {
	raw   string
	terms []string
	stop  bool
	exact bool
	// synonyms are the terms of the words a rule of the site lets it find (see Synonyms); seqs the words of several
	// terms that stand for it where they stand one after the other: itself, where a rule takes several words of the
	// query ("New York"), and its synonyms of several words.
	synonyms []string
	seqs     []sequence
}

// sequence is words of several terms that stand for a word of a query, and how much they count.
type sequence struct {
	terms  []string
	weight float64
}

// phrase is a phrase of a query (words in quotes): its words, and the numbers of their terms in each language (nil
// where a word is in no document).
type phrase struct {
	words []string
	ids   map[string][]uint32
}

// Search returns what the query finds.
func (x *Index) Search(query Query) *Results {
	results := &Results{Query: strings.TrimSpace(query.Text), Hits: []Hit{}}
	if x == nil || results.Query == "" {
		return results
	}
	parsed, phrases := x.parse(query)
	if len(parsed) == 0 {
		return results
	}
	matched := map[string]bool{} // every term that counts for a word: what the passages mark
	expanded := make([]map[string]float64, len(parsed))
	for i, word := range parsed {
		expanded[i] = x.expand(word)
		for t := range expanded[i] {
			matched[t] = true
		}
	}
	scores := x.score(expanded)
	x.scoreSequences(scores, parsed, matched)
	found, partial := x.rank(scores, len(parsed), phrases, query)
	results.Total, results.Partial = len(found), partial
	limit := query.Limit
	if limit <= 0 {
		limit = 10
	}
	from := min(max(query.Offset, 0), len(found))
	for _, doc := range found[from:min(from+limit, len(found))] {
		d := &x.docs[doc.index]
		results.Hits = append(results.Hits, Hit{
			Doc: d, Score: doc.score, Title: mark(d.Title, d.Lang, matched), Snippet: snippet(d, matched),
		})
	}
	return results
}

// parse reads the words of a query: each once, without the stopwords unless there is nothing else, at most maxWords,
// with what the rules of the site let them find (see Synonyms); and its phrases, with every word (see splitPhrases),
// each once and at most maxWords of them. It reads the first maxText letters of the query: a query of a megabyte, with
// thousands of phrases, which a search would check for every page it finds, costs no more than one a person types.
func (x *Index) parse(query Query) ([]queryWord, []*phrase) {
	langs := x.langs
	if query.Lang != "" {
		langs = append([]string{query.Lang}, x.shared...) // a file found in every language is read in its own
	}
	var parsed []queryWord
	seen := map[string]bool{}
	content := false
	// take adds a word (or the words a rule takes together); nil where the query has it already, or enough words
	take := func(group []string, exact bool) *queryWord {
		lower := strings.ToLower(strings.Join(group, " "))
		raw := fold(lower)
		if seen[raw] || len(parsed) >= maxWords {
			return nil
		}
		seen[raw] = true
		parsed = append(parsed, queryWord{raw: raw, exact: exact})
		last := &parsed[len(parsed)-1]
		last.stop = len(group) == 1
		for _, lang := range langs {
			if len(group) > 1 {
				break // a rule takes them: they count one after the other (see takeRule)
			}
			if t := term(group[0], lang); !slices.Contains(last.terms, t) {
				last.terms = append(last.terms, t)
			}
			last.stop = last.stop && isStopword(lower, lang)
		}
		content = content || !last.stop
		return last
	}
	// takeRule adds words of the query that a rule of the site names: never a stopword, as many as it takes in one,
	// with what it finds besides
	takeRule := func(group []string, own, finds [][]string) {
		word := take(group, false)
		if word == nil {
			return
		}
		word.stop, content = false, true
		if len(group) > 1 {
			for _, terms := range own {
				word.seqs = append(word.seqs, sequence{terms: terms, weight: 1})
			}
		}
		for _, terms := range finds {
			if len(terms) == 1 {
				word.synonyms = append(word.synonyms, terms[0])
			} else {
				word.seqs = append(word.seqs, sequence{terms: terms, weight: weightSynonym})
			}
		}
	}
	rest, quoted := splitPhrases(firstLetters(query.Text, maxText))
	var phrases []*phrase
	seenPhrases := map[string]bool{}
	for _, text := range quoted {
		if len(phrases) == maxWords {
			break
		}
		current := &phrase{ids: map[string][]uint32{}}
		words(text, func(word string, _, _ int) {
			if len(current.words) < maxWords {
				current.words = append(current.words, word)
				take([]string{word}, true)
			}
		})
		key := fold(strings.ToLower(strings.Join(current.words, " ")))
		if len(current.words) > 0 && !seenPhrases[key] {
			seenPhrases[key] = true
			phrases = append(phrases, current)
		}
	}
	var plain []string
	words(rest, func(word string, _, _ int) { plain = append(plain, word) })
	for i := 0; i < len(plain); {
		taken, own, finds := query.Synonyms.match(plain[i:], langs)
		if taken == 0 {
			take(plain[i:i+1], false)
			i++
			continue
		}
		takeRule(plain[i:i+taken], own, finds)
		i += taken
	}
	if content {
		parsed = slices.DeleteFunc(parsed, func(word queryWord) bool { return word.stop })
	}
	return parsed, phrases
}

// firstLetters is the beginning of text, at most n letters of it.
func firstLetters(text string, n int) string {
	for i := range text {
		if n == 0 {
			return text[:i]
		}
		n--
	}
	return text
}

// quotes are the marks that begin and end a phrase: straight, German, English and French quotation marks.
const quotes = `"„“”«»`

// splitPhrases parts the text of a query into what stands in quotes (the phrases) and the rest. A quote that is not
// closed makes no phrase (its words are being typed); a quote mark alone ("") neither.
func splitPhrases(text string) (rest string, phrases []string) {
	var outside, inside strings.Builder
	open := false
	for _, char := range text {
		switch {
		case strings.ContainsRune(quotes, char) && open:
			if strings.TrimSpace(inside.String()) != "" {
				phrases = append(phrases, inside.String())
			}
			inside.Reset()
			outside.WriteByte(' ')
			open = false
		case strings.ContainsRune(quotes, char):
			outside.WriteByte(' ')
			open = true
		case open:
			inside.WriteRune(char)
		default:
			outside.WriteRune(char)
		}
	}
	if open {
		outside.WriteString(" " + inside.String())
	}
	return outside.String(), phrases
}

// holds says whether a document holds the words of a phrase one after the other (a field ends a phrase).
func (x *Index) holds(doc int32, quoted *phrase) bool {
	lang := x.docs[doc].Lang
	ids, known := quoted.ids[lang]
	if !known {
		for _, word := range quoted.words {
			list, ok := x.terms[term(word, lang)]
			if !ok {
				ids = nil
				break
			}
			ids = append(ids, list.id)
		}
		quoted.ids[lang] = ids
	}
	return x.holdsIDs(doc, ids)
}

// holdsIDs says whether a document holds the terms of the numbers one after the other.
func (x *Index) holdsIDs(doc int32, ids []uint32) bool {
	if len(ids) == 0 {
		return false
	}
	seq := x.seqs[doc]
next:
	for i := 0; i+len(ids) <= len(seq); i++ {
		for k, id := range ids {
			if seq[i+k] != id {
				continue next
			}
		}
		return true
	}
	return false
}

// expand returns the terms that stand for a word of a query and how much each counts: its own terms, its synonyms of
// one word, the terms that begin with it, and the terms with a typo or two.
func (x *Index) expand(word queryWord) map[string]float64 {
	out := map[string]float64{}
	add := func(t string, weight float64) {
		if out[t] < weight {
			out[t] = weight
		}
	}
	for _, t := range word.terms {
		if _, ok := x.terms[t]; ok {
			add(t, 1)
		}
	}
	for _, t := range word.synonyms {
		if _, ok := x.terms[t]; ok {
			add(t, weightSynonym)
		}
	}
	if word.exact || len(word.terms) == 0 {
		return out
	}
	for _, prefix := range append([]string{word.raw}, word.terms...) {
		if utf8.RuneCountInString(prefix) < minPrefix {
			continue
		}
		for _, t := range x.prefixed(prefix) {
			add(t, weightPrefix)
		}
	}
	for _, own := range word.terms {
		if utf8.RuneCountInString(own) >= minSuffix {
			for _, other := range x.suffixed(own) {
				add(other, weightSuffix)
			}
		}
		x.typos(own, add)
	}
	return out
}

// prefixed returns the terms beginning with prefix, those that stand in the most pages first, at most maxPrefixed.
func (x *Index) prefixed(prefix string) []string {
	var out []string
	for i := sort.SearchStrings(x.vocab, prefix); i < len(x.vocab) && strings.HasPrefix(x.vocab[i], prefix); i++ {
		if x.vocab[i] != prefix {
			out = append(out, x.vocab[i])
		}
	}
	return x.mostFrequent(out)
}

// mostFrequent returns the terms that stand in the most pages first, at most maxPrefixed.
func (x *Index) mostFrequent(terms []string) []string {
	if len(terms) > maxPrefixed {
		slices.SortStableFunc(terms, func(a, b string) int {
			return cmp.Compare(len(x.terms[b].docs), len(x.terms[a].docs))
		})
		terms = terms[:maxPrefixed]
	}
	return terms
}

// suffixed returns the terms ending with suffix (and longer than it), those that stand in the most pages first, at most
// maxPrefixed.
func (x *Index) suffixed(suffix string) []string {
	backwards := reverse(suffix)
	var out []string
	for i := sort.SearchStrings(x.vocabR, backwards); i < len(x.vocabR); i++ {
		if !strings.HasPrefix(x.vocabR[i], backwards) {
			break
		}
		if x.vocabR[i] != backwards {
			out = append(out, reverse(x.vocabR[i]))
		}
	}
	return x.mostFrequent(out)
}

func reverse(s string) string {
	letters := []rune(s)
	slices.Reverse(letters)
	return string(letters)
}

// typos calls add with every term that differs from own by a typo or two, as far as own is long enough for them.
func (x *Index) typos(own string, add func(string, float64)) {
	letters := []rune(own)
	allowed := 0
	switch n := len(letters); {
	case n >= minTypo2:
		allowed = 2
	case n >= minTypo:
		allowed = 1
	}
	if allowed == 0 {
		return
	}
	for _, other := range x.vocab {
		if other == own {
			continue
		}
		n := utf8.RuneCountInString(other)
		if n < minTypo || abs(n-len(letters)) > allowed {
			continue
		}
		switch d := distance(letters, []rune(other), allowed); {
		case d > allowed:
		case d == 1:
			add(other, weightTypo1)
		default:
			add(other, weightTypo2)
		}
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// distance is the number of typos between a and b (Damerau-Levenshtein, as optimal string alignment: a letter wrong,
// missing or too many, or two swapped), or limit+1 once it is more than limit.
func distance(from, to []rune, limit int) int {
	prev2 := make([]int, len(to)+1)
	prev := make([]int, len(to)+1)
	cur := make([]int, len(to)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(from); i++ {
		cur[0] = i
		best := cur[0]
		for j := 1; j <= len(to); j++ {
			cost := 1
			if from[i-1] == to[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && from[i-1] == to[j-2] && from[i-2] == to[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
			best = min(best, cur[j])
		}
		if best > limit {
			return limit + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return min(prev[len(to)], limit+1)
}

// score returns, per document, how well it matches each word of a query (BM25 of the best term that stands for it,
// times how much that term counts; 0 where none stands in it).
func (x *Index) score(expanded []map[string]float64) map[int32][]float64 {
	scores := map[int32][]float64{}
	for i, terms := range expanded {
		for t, weight := range terms {
			list := x.terms[t]
			for k, doc := range list.docs {
				perWord := perWordOf(scores, doc, len(expanded))
				perWord[i] = max(perWord[i], weight*x.bm25(list, k))
			}
		}
	}
	return scores
}

// scoreSequences adds to the scores of the documents how well they match the words of a query of several terms (see
// queryWord.seqs): BM25 of the terms as one, where a document holds them one after the other, times how much the words
// count. Their terms count for what the passages mark (matched) where a document holds them so.
func (x *Index) scoreSequences(scores map[int32][]float64, parsed []queryWord, matched map[string]bool) {
	type holding struct {
		doc int32
		tf  float64
	}
	for i, word := range parsed {
		for _, seq := range word.seqs {
			lists := make([]postings, 0, len(seq.terms))
			ids := make([]uint32, 0, len(seq.terms))
			for _, t := range seq.terms {
				if list, ok := x.terms[t]; ok {
					lists, ids = append(lists, list), append(ids, list.id)
				}
			}
			if len(lists) < len(seq.terms) {
				continue // a term stands in no document
			}
			rarest := slices.MinFunc(lists, func(a, b postings) int { return cmp.Compare(len(a.docs), len(b.docs)) })
			var found []holding
			for _, doc := range rarest.docs {
				if tf := x.occurrences(doc, ids); tf > 0 {
					found = append(found, holding{doc, tf})
				}
			}
			idf := x.idf(len(found))
			for _, hold := range found {
				perWord := perWordOf(scores, hold.doc, len(parsed))
				perWord[i] = max(perWord[i], seq.weight*x.bm25Of(idf, hold.tf, hold.doc))
			}
			if len(found) > 0 {
				for _, t := range seq.terms {
					matched[t] = true
				}
			}
		}
	}
}

// occurrences is how often a document holds the terms of the numbers one after the other, each time weighted by its
// field (see fieldWeights); 0 where it does not.
func (x *Index) occurrences(doc int32, ids []uint32) float64 {
	seq := x.seqs[doc]
	field, total := 0, 0.0
next:
	for i := 0; i+len(ids) <= len(seq); i++ {
		if seq[i] == 0 {
			field++
			continue
		}
		for k, id := range ids {
			if seq[i+k] != id {
				continue next
			}
		}
		total += fieldWeights[min(field, fieldCount-1)]
	}
	return total
}

// perWordOf returns the scores of a document for each of n words of a query, made where it has none yet.
func perWordOf(scores map[int32][]float64, doc int32, n int) []float64 {
	perWord := scores[doc]
	if perWord == nil {
		perWord = make([]float64, n)
		scores[doc] = perWord
	}
	return perWord
}

// bm25 is the BM25 of a term in the k-th document of its postings.
func (x *Index) bm25(list postings, k int) float64 {
	return x.bm25Of(x.idf(len(list.docs)), float64(list.tf[k]), list.docs[k])
}

// idf is how rare a term is that stands in df documents.
func (x *Index) idf(df int) float64 {
	return math.Log(1 + (float64(len(x.docs))-float64(df)+0.5)/(float64(df)+0.5))
}

// bm25Of is the BM25 of a term as rare as idf that stands tf times in a document (weighted by field).
func (x *Index) bm25Of(idf, tf float64, doc int32) float64 {
	norm := bm25K1 * (1 - bm25B + bm25B*x.length[doc]/x.avg)
	return idf * tf * (bm25K1 + 1) / (tf + norm)
}

// ranked is a document found, with its score and the number of words of the query it holds.
type ranked struct {
	index int32
	score float64
	words int
}

// rank returns the documents the query finds, the best first: those that hold every phrase and every word, or, where
// none holds every word, those that hold the most (partial). Only the documents the one who searches may see count,
// in the language asked for, and no file whose rights expired.
func (x *Index) rank(scores map[int32][]float64, words int, phrases []*phrase, query Query) ([]ranked, bool) {
	var found []ranked
	most := 0
	for doc, perWord := range scores {
		document := &x.docs[doc]
		if !query.All && (document.Unlisted || document.Type == TypeSearch) ||
			query.Lang != "" && document.Lang != query.Lang && !document.AllLanguages ||
			expired(document, query.Now) ||
			slices.ContainsFunc(phrases, func(p *phrase) bool { return !x.holds(doc, p) }) {
			continue
		}
		hit := ranked{index: doc}
		for _, s := range perWord {
			if s > 0 {
				hit.words++
				hit.score += s
			}
		}
		if hit.words < most || query.Shows != nil && !query.Shows(document) {
			continue
		}
		most = hit.words
		found = append(found, hit)
	}
	found = slices.DeleteFunc(found, func(hit ranked) bool { return hit.words < most })
	slices.SortFunc(found, func(one, other ranked) int {
		if c := cmp.Compare(other.score, one.score); c != 0 {
			return c
		}
		if c := cmp.Compare(x.docs[other.index].Date, x.docs[one.index].Date); c != 0 {
			return c // the newer first
		}
		return cmp.Compare(x.docs[one.index].URL, x.docs[other.index].URL)
	})
	return found, len(found) > 0 && most < words
}

// expired says whether the rights of a file expired at now (see Document.Until); never for a zero now.
func expired(doc *Document, now time.Time) bool {
	if doc.Until == "" || now.IsZero() {
		return false
	}
	until, err := time.Parse(time.RFC3339, doc.Until)
	return err == nil && !now.Before(until)
}
