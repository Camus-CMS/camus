package theme

import (
	"html/template"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBlocks(t *testing.T) {
	got := blocks("First paragraph\nover two lines.\n\n## Heading\n\n### Sub\n\n> Quote\n> continued\n\n- one\n- two\n\n  \n\nEnd <b>no HTML</b>")
	want := []Block{
		{Kind: "p", Text: "First paragraph over two lines."},
		{Kind: "h2", Text: "Heading"},
		{Kind: "h3", Text: "Sub"},
		{Kind: "quote", Text: "Quote continued"},
		{Kind: "ul", Items: []ListItem{{Text: "one"}, {Text: "two"}}},
		{Kind: "p", Text: "End <b>no HTML</b>"}, // stays text; html/template escapes it later
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks:\n got %#v\nwant %#v", got, want)
	}
	if blocks(nil) != nil || blocks(42) != nil || blocks("   \n\n  ") != nil {
		t.Error("non-text or empty input yields no blocks")
	}
	if got := blocks("a\r\n\r\nb"); len(got) != 2 {
		t.Errorf("windows line endings: %v", got)
	}
}

func TestBlocksEscapeMarkers(t *testing.T) {
	for in, want := range map[string]string{
		`\## no heading`:      "## no heading",
		`\### nor this`:       "### nor this",
		`\> no quote`:         "> no quote",
		`\- no list item`:     "- no list item",
		`\\## with backslash`: `\## with backslash`, // a protective backslash is removed, the rest stays text
		`\n stays text`:       `\n stays text`,      // a backslash without a following character: unchanged
		"\\## two\nlines":     "## two lines",
	} {
		got := blocks(in)
		if len(got) != 1 || got[0].Kind != "p" || got[0].Text != want {
			t.Errorf("blocks(%q) = %#v, want one paragraph %q", in, got, want)
		}
	}
	if got := blocks("## real heading"); got[0].Kind != "h2" {
		t.Error("an unescaped marker still works")
	}
}

// A no-break space alone between two characters stays one; next to another space, or at an end, it counts as one.
func TestBlocksNoBreakSpace(t *testing.T) {
	for in, want := range map[string]string{
		"page\u00a05 and\np.\u00a0**bold**": "page\u00a05 and p.\u00a0**bold**",
		"a \u00a0b\u00a0 c\u00a0":           "a b c",
		"\u00a0a":                           "a",
	} {
		if got := blocks(in); len(got) != 1 || got[0].Text != want {
			t.Errorf("blocks(%q) = %#v, want %q", in, got, want)
		}
	}
	if got := blocks("> 10\u00a0km\n> away"); got[0].Text != "10\u00a0km away" {
		t.Errorf("quote: %q", got[0].Text)
	}
}

func TestTruncate(t *testing.T) {
	for _, tc := range []struct {
		n    int
		in   any
		want string
	}{
		{20, "short", "short"},
		{11, "This is one long sentence", "This is one…"},
		{10, "Antidisestablishmentarianism", "Antidisest…"}, // no space: hard cut
		{5, "äöüäöüäöü", "äöüäö…"},                          // rune-safe
		{0, "whatever", "whatever"},
		{5, nil, ""},
		{30, "wide   spaces\n\nand   breaks", "wide spaces and breaks"},
	} {
		if got := Truncate(tc.n, tc.in); got != tc.want {
			t.Errorf("Truncate(%d, %q) = %q, want %q", tc.n, tc.in, got, tc.want)
		}
	}
}

func TestReadingTimeAndConversions(t *testing.T) {
	if readingTime(nil) != 1 || readingTime("two words") != 1 || readingTime(strings.Repeat("word ", 450)) != 3 {
		t.Error("readingtime: minimum 1, 200 words per minute")
	}
	for in, want := range map[any]int{uint64(7): 7, int64(8): 8, 9: 9, 10.0: 10, " 11 ": 11, "x": 0, nil: 0} {
		if got := toInt(in); got != want {
			t.Errorf("toint(%#v) = %d, want %d", in, got, want)
		}
	}
	if defaultValue("d", "") != "d" || defaultValue("d", nil) != "d" || defaultValue("d", "v") != "v" || defaultValue("d", map[string]any{}) == "d" {
		t.Error("default: only nil, empty string and false count as empty")
	}
	if m, err := dict("a", 1, "b", "x"); err != nil || m["a"] != 1 || m["b"] != "x" {
		t.Errorf("dict: %v %v", m, err)
	}
	if _, err := dict("a"); err == nil {
		t.Error("dict with an odd number of arguments must fail")
	}
}

// Addresses in running text become links; everything else stays escaped text, and punctuation after an address is not
// part of it.
func TestInlineLinksAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"Tickets: https://tickets.example/kulturkreis-lindenhain/jazz.":      `Tickets: <a href="https://tickets.example/kulturkreis-lindenhain/jazz">https://tickets.example/kulturkreis-lindenhain/jazz</a>.`,
		"More at www.wanderbuehne.example, see you soon!":                    `More at <a href="https://www.wanderbuehne.example">www.wanderbuehne.example</a>, see you soon!`,
		"Questions to info@kulturkreis-lindenhain.example?":                  `Questions to <a href="mailto:info@kulturkreis-lindenhain.example">info@kulturkreis-lindenhain.example</a>?`,
		"Ticketshop (https://tickets.example/KKL)":                           `Ticketshop (<a href="https://tickets.example/KKL">https://tickets.example/KKL</a>)`,
		"Wiki: https://en.wikipedia.org/wiki/Set_(mathematics) to read":      `Wiki: <a href="https://en.wikipedia.org/wiki/Set_(mathematics)">https://en.wikipedia.org/wiki/Set_(mathematics)</a> to read`,
		"Search: https://example.org/?q=a&b=<c>":                             `Search: <a href="https://example.org/?q=a&amp;b=">https://example.org/?q=a&amp;b=</a>&lt;c&gt;`,
		`<script>alert("x")</script> und „https://example.org“`:              `&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt; und „<a href="https://example.org">https://example.org</a>“`,
		"javascript:alert(1) stays text, as do ftp://example.org and 12.10.": `javascript:alert(1) stays text, as do ftp://example.org and 12.10.`,
		"**Tickets:** https://tickets.example/KKL and `www.example.org`":     `<strong>Tickets:</strong> <a href="https://tickets.example/KKL">https://tickets.example/KKL</a> and <code>www.example.org</code>`,
		"": "",
	} {
		if got := string(inline(in)); got != want {
			t.Errorf("inline(%q)\n got %s\nwant %s", in, got, want)
		}
	}
}

// Inline markup: marks at the edges of words, nested, escaped; a mark inside a word or one without a partner stays
// text.
func TestInlineMarkup(t *testing.T) {
	for in, want := range map[string]string{
		"A **bold** word, an *italic* one, a ~~struck~~ one and `code`.": `A <strong>bold</strong> word, an <em>italic</em> one, a <s>struck</s> one and <code>code</code>.`,
		"**Whole sentence in bold.**":                                    `<strong>Whole sentence in bold.</strong>`,
		"**bold and *italic* inside**":                                   `<strong>bold and <em>italic</em> inside</strong>`,
		"*italic and **bold** inside*":                                   `<em>italic and <strong>bold</strong> inside</em>`,
		"***both***":                                                     `<strong><em>both</em></strong>`,
		"*a.**b***":                                                      `<em>a.<strong>b</strong></em>`,
		"**a**~~b~~":                                                     `<strong>a</strong><s>b</s>`,
		"***b** a*":                                                      `<em><strong>b</strong> a</em>`,
		"**a *b***":                                                      `<strong>a <em>b</em></strong>`,
		"*a **b***":                                                      `<em>a <strong>b</strong></em>`,
		"~~**old**~~ new":                                                `<s><strong>old</strong></s> new`,
		"**`code` bold**":                                                "<strong><code>code</code> bold</strong>",
		"_italic_ and **_both_**":                                        `<em>italic</em> and <strong><em>both</em></strong>`,
		"**a**_b_ and ~~c~~**d**":                                        `<strong>a</strong><em>b</em> and <s>c</s><strong>d</strong>`,
		// a mark inside a word, a lonely one, one next to a space: text
		"snake_case_name, _dominique_sophie and watch?v=_PNPU": `snake_case_name, _dominique_sophie and watch?v=_PNPU`,
		"Künstler*innen und Besucher*innen":                    `Künstler*innen und Besucher*innen`,
		"Käpt`n Flintbacke und Wowa`s Werke":                   "Käpt`n Flintbacke und Wowa`s Werke",
		"RESET*Landpartie, 5 * 3 * 2 and 10 €*":                `RESET*Landpartie, 5 * 3 * 2 and 10 €*`,
		"**not quite** done, ** nor this**":                    `<strong>not quite</strong> done, ** nor this**`,
		"**bold**er":                                           `**bold**er`,
		"un**bold**":                                           `un**bold**`,
		"****":                                                 `****`,
		"~ single~ and ~~ two ~~":                              `~ single~ and ~~ two ~~`,
		// code holds no marks, and its text is escaped
		"`*.example.org` and `<b>`":  `<code>*.example.org</code> and <code>&lt;b&gt;</code>`,
		"`**not bold**`":             `<code>**not bold**</code>`,
		"*italic `with *star` ends*": `<em>italic <code>with *star</code> ends</em>`,
		// a backslash makes the next mark text
		"\\*no\\* \\*\\*bold\\*\\* and \\_ \\~\\~ \\` \\\\": "*no* **bold** and _ ~~ ` \\",
		`C:\Users\Anna`:       `C:\Users\Anna`,
		"`a\\`b` and \\**c**": "<code>a`b</code> and *<em>c</em>*",
		// HTML stays text inside marks too
		`**<script>x</script>**`: `<strong>&lt;script&gt;x&lt;/script&gt;</strong>`,
	} {
		if got := string(inline(in)); got != want {
			t.Errorf("inline(%q)\n got %s\nwant %s", in, got, want)
		}
	}
}

// Highlighting is a mark like bold; superscript and subscript stand inside a word too and hold no space.
func TestInlineHighlightSuperscriptSubscript(t *testing.T) {
	for in, want := range map[string]string{
		"An ==important== word.":           `An <mark>important</mark> word.`,
		"**==both==** and ==**both**==":    `<strong><mark>both</mark></strong> and <mark><strong>both</strong></mark>`,
		"a == b, x==y and ==not here":      `a == b, x==y and ==not here`,
		"un==marked==":                     `un==marked==`,
		"10 m^2^, CO~2~ and the 1^st^":     `10 m<sup>2</sup>, CO<sub>2</sub> and the 1<sup>st</sup>`,
		"^note^ and ~low~":                 `<sup>note</sup> and <sub>low</sub>`,
		"x^2 + y^2 and a ~ b ~ c":          `x^2 + y^2 and a ~ b ~ c`,
		"^not up^ and ~not down~":          `^not up^ and ~not down~`,
		"~~struck~~, ~sub~ and a~~b~c":     `<s>struck</s>, <sub>sub</sub> and a~~b~c`,
		"^^a^^ and ~~~":                    `^^a^^ and ~~~`,
		"**m^2^** and ^**2**^":             `<strong>m<sup>2</sup></strong> and <sup><strong>2</strong></sup>`,
		"^[1](#note-1)^":                   `<sup><a href="#note-1" data-camus-link>1</a></sup>`,
		"`a^2^` stays code":                "<code>a^2^</code> stays code",
		"\\^no\\^ \\=\\=no\\=\\= \\~no\\~": "^no^ ==no== ~no~",
	} {
		if got := string(inline(in)); got != want {
			t.Errorf("inline(%q)\n got %s\nwant %s", in, got, want)
		}
	}
}

// A backslash at the end of a line of a paragraph or a quote is a line break; an escaped one is a backslash.
func TestLineBreaks(t *testing.T) {
	for in, want := range map[string]Block{
		"Main Street 1\\\nLindenhain":   {Kind: "p", Text: "Main Street 1\\\nLindenhain"},
		"a  \\  \n   b":                 {Kind: "p", Text: "a\\\nb"},
		"a\\\\\nb":                      {Kind: "p", Text: "a\\\\ b"},
		"a\\\n\\\n\\\nb":                {Kind: "p", Text: "a\\\nb"},
		"a\\":                           {Kind: "p", Text: "a\\"},
		"> Quote\\\n> – Author":         {Kind: "quote", Text: "Quote\\\n– Author"},
		"\\- not a list\\\nbut a break": {Kind: "p", Text: "- not a list\\\nbut a break"},
		"Text\\\nover lines {#here}":    {Kind: "p", Text: "Text\\\nover lines", ID: "here"},
	} {
		if got := blocks(in); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
			t.Errorf("blocks(%q) = %#v, want %#v", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"a\\\nb":                 "a<br>b",
		"**a\\\nb** and _c_\\\n": "<strong>a<br>b</strong> and <em>c</em><br>",
		"a\\\\\nb":               "a\\\nb",
	} {
		if got := string(inline(in)); got != want {
			t.Errorf("inline(%q) = %s, want %s", in, got, want)
		}
	}
	if got := PlainText("a\\\nb\n\n- c\n  1. d"); got != "a b\nc\nd" {
		t.Errorf("PlainText: %q", got)
	}
}

// Lists: numbered ones, lists inside items by indentation, and back out.
func TestBlocksLists(t *testing.T) {
	got := blocks("- a\n  - b\n    1. c\n  - d\n- e\n\n3. three\n4. four\n\n1. one\n- two\n\n- x\n      - deep\n  - less deep\n\n\\1. no list\n\n1.no list either")
	sub := func(kind string, start int, items ...ListItem) *Block {
		return &Block{Kind: kind, Start: start, Items: items}
	}
	want := []Block{
		{Kind: "ul", Items: []ListItem{
			{Text: "a", List: sub("ul", 0, ListItem{Text: "b", List: sub("ol", 1, ListItem{Text: "c"})}, ListItem{Text: "d"})},
			{Text: "e"},
		}},
		{Kind: "ol", Start: 3, Items: []ListItem{{Text: "three"}, {Text: "four"}}},
		{Kind: "ol", Start: 1, Items: []ListItem{{Text: "one"}, {Text: "two"}}},
		{Kind: "ul", Items: []ListItem{{Text: "x", List: sub("ul", 0, ListItem{Text: "deep"}, ListItem{Text: "less deep"})}}},
		{Kind: "p", Text: "1. no list"},
		{Kind: "p", Text: "1.no list either"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks:\n got %+v\nwant %+v", got, want)
	}
	for in, want := range map[string]string{
		"- a\n  - **b**\n- c": `<ul><li>a<ul><li><strong>b</strong></li></ul></li><li>c</li></ul>`,
		"3. x\n4. y":          `<ol start="3"><li>x</li><li>y</li></ol>`,
		"1. x\n   - y":        `<ol><li>x<ul><li>y</li></ul></li></ol>`,
	} {
		if got := string(listHTML(blocks(in)[0])); got != want {
			t.Errorf("list(%q) = %s, want %s", in, got, want)
		}
	}
	if got := LinkTargets("- [a](#a)\n  - [b](ref:/b)"); strings.Join(got, " ") != "#a ref:/b" {
		t.Errorf("the links of the items inside: %v", got)
	}
}

// Many marks without a partner cost no more than a moment: every place is looked at once per kind.
func TestInlineIsQuickWithManyLonelyMarks(t *testing.T) {
	text := strings.Repeat("*a **b ~~c `d ", 2000)
	start := time.Now()
	if got := string(inline(text)); !strings.HasPrefix(got, "*a **b ~~c `d") {
		t.Fatalf("lonely marks stay text: %.40s", got)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("%d characters took %v", len(text), d)
	}
}

// Marks that may open at every character ("*_*_…") are looked for 64 deep at most: a search inside each of them went as
// deep as the text was long, and a megabyte of them ran the stack out, which ends the process. js/markup.js stops
// alike (marks.test.js); marks a handful deep are all found.
func TestInlineLooksForMarksSixtyFourDeep(t *testing.T) {
	text := strings.Repeat("*_", 600_000)
	start := time.Now()
	if got := string(inline(text)); len(got) < len(text) {
		t.Errorf("600,000 marks that open: %.40s", got)
	}
	if targets := LinkTargets(text); len(targets) != 0 {
		t.Errorf("600,000 marks that open: %v", targets)
	}
	// half a second, five with the race detector, more under load; without the bound, the process ends
	if d := time.Since(start); d > 60*time.Second {
		t.Errorf("%d characters took %v", len(text), d)
	}
	nested := strings.Repeat("*_", 15) + "deep" + strings.Repeat("_*", 15)
	if got := string(inline(nested)); strings.Count(got, "<em>") != 30 || !strings.Contains(got, "deep") {
		t.Errorf("marks 30 deep: %s", got)
	}
}

// The closing brackets after an address are counted once: counted again for each one cut off, 80,000 of them took a
// tenth of a second, 800,000 ten seconds, on every view of the page.
func TestAnAddressBeforeManyClosingBracketsIsQuick(t *testing.T) {
	text := "See https://garden.example/(tour)" + strings.Repeat(")", 800_000) + "."
	start := time.Now()
	got := string(inline(text))
	want := `See <a href="https://garden.example/(tour)">https://garden.example/(tour)</a>)))`
	if !strings.HasPrefix(got, want) || !strings.HasSuffix(got, ")).") {
		t.Errorf("the address: %.120s", got)
	}
	// a twentieth of a second, one with the race detector, more under load; counted for each, twelve seconds
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("%d characters took %v", len(text), d)
	}
}

// Links with a text of their own: the allowed targets, a new window, marks in the text, and what only looks like a link
// stays text.
func TestInlineLinks(t *testing.T) {
	for in, want := range map[string]string{
		"[Text](https://example.org)":                             `<a href="https://example.org" data-camus-link>Text</a>`,
		"[new](https://x.example/?a=1&b=2){target=_blank}":        `<a href="https://x.example/?a=1&amp;b=2" target="_blank" rel="noopener" data-camus-link>new</a>`,
		"[Page](ref:/news/a#middle) and [top](#top)":              `<a href="ref:/news/a#middle" data-camus-link>Page</a> and <a href="#top" data-camus-link>top</a>`,
		"[Mail](mailto:a@b.example), [Call](tel:+49251123)":       `<a href="mailto:a@b.example" data-camus-link>Mail</a>, <a href="tel:+49251123" data-camus-link>Call</a>`,
		"**[bold](#a)** and [_italic_ `c`](#b)":                   `<strong><a href="#a" data-camus-link>bold</a></strong> and <a href="#b" data-camus-link><em>italic</em> <code>c</code></a>`,
		"[https://x.example](https://x.example) www.y.example":    `<a href="https://x.example" data-camus-link>https://x.example</a> <a href="https://www.y.example">www.y.example</a>`,
		"[Set](https://en.wikipedia.org/wiki/Set_(mathematics)).": `<a href="https://en.wikipedia.org/wiki/Set_(mathematics)" data-camus-link>Set</a>.`,
		"[a `]` b](#c)":                          `<a href="#c" data-camus-link>a <code>]</code> b</a>`,
		"[a [b](#c)":                             `[a <a href="#c" data-camus-link>b</a>`,
		"[x\\]](#a) and \\[y](#b)":               `<a href="#a" data-camus-link>x]</a> and [y](#b)`,
		"[x](#a){target=_blank} {target=_blank}": `<a href="#a" target="_blank" rel="noopener" data-camus-link>x</a> {target=_blank}`,
		"`[a](#b)`":                              `<code>[a](#b)</code>`,
		// not allowed: the text stays as it is
		"[x](javascript:alert(1)) [y](/path) [z]( https://a) [](#a) [w](#a b) [v](https://a\"b)": `[x](javascript:alert(1)) [y](/path) [z]( <a href="https://a">https://a</a>) [](#a) [w](#a b) [v](<a href="https://a">https://a</a>&#34;b)`,
	} {
		if got := string(inline(in)); got != want {
			t.Errorf("inline(%q)\n got %s\nwant %s", in, got, want)
		}
	}
	if got := LinkTargets("[a](#x) and **[b](ref:/p#y)**\n\n- [c](https://c.example)\n\n\\[d](#z) `[e](#w)`"); strings.Join(got, " ") != "#x ref:/p#y https://c.example" {
		t.Errorf("LinkTargets: %v", got)
	}
}

// An anchor ("{#name}" at the end of a paragraph, a heading or a quote) becomes the id of the block; a list has none,
// an escaped one is text.
func TestBlocksAnchors(t *testing.T) {
	got := blocks("## Title {#title}\n\nText over\ntwo lines {#t}\n\n> Quote {#q}\n\n- one {#e}\n\nNo\\{#x}\n\n{#only}\n\na {#b} {#c}")
	want := []Block{
		{Kind: "h2", Text: "Title", ID: "title"},
		{Kind: "p", Text: "Text over two lines", ID: "t"},
		{Kind: "quote", Text: "Quote", ID: "q"},
		{Kind: "ul", Items: []ListItem{{Text: "one {#e}"}}},
		{Kind: "p", Text: "No\\{#x}"},
		{Kind: "p", Text: "{#only}"},
		{Kind: "p", Text: "a {#b}", ID: "c"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks:\n got %+v\nwant %+v", got, want)
	}
	if got := Anchors("## Title {#title}\n\nText {#t}"); strings.Join(got, " ") != "title t" {
		t.Errorf("Anchors: %v", got)
	}
	if got := string(inline("No\\{#x}")); got != "No{#x}" {
		t.Errorf("an escaped brace is text: %s", got)
	}
}

// A style ("{.name}" at the end of a paragraph, a heading or a quote, alone or with an anchor) becomes the class of the
// block; braces right after "]" or ")" without an anchor belong to the span or the link.
func TestBlocksStyles(t *testing.T) {
	got := blocks("## Title {.center}\n\nLead text {#intro .lead}\n\n> Quote {.note #q}\n\nA [span]{.accent}\n\n" +
		"A [link](#a){.accent}\n\nA [link](#a) {.lead}\n\nA [link](#a){#b}\n\nBad {.a .b}\n\nBad {target=_blank}\n\n" +
		"Bad {.x y}\n\nNo\\{.x}")
	want := []Block{
		{Kind: "h2", Text: "Title", Style: "center"},
		{Kind: "p", Text: "Lead text", ID: "intro", Style: "lead"},
		{Kind: "quote", Text: "Quote", ID: "q", Style: "note"},
		{Kind: "p", Text: "A [span]{.accent}"},
		{Kind: "p", Text: "A [link](#a){.accent}"},
		{Kind: "p", Text: "A [link](#a)", Style: "lead"},
		{Kind: "p", Text: "A [link](#a)", ID: "b"},
		{Kind: "p", Text: "Bad {.a .b}"},
		{Kind: "p", Text: "Bad {target=_blank}"},
		{Kind: "p", Text: "Bad {.x y}"},
		{Kind: "p", Text: "No\\{.x}"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks:\n got %+v\nwant %+v", got, want)
	}
	for _, test := range []struct {
		block Block
		want  string
	}{
		{Block{Kind: "p"}, ""},
		{Block{Kind: "p", ID: "a", Style: "lead"}, ` id="a" class="style-lead"`},
		{Block{Kind: "h2", ID: "b", Auto: true}, ` id="b" data-camus-auto-id`},
	} {
		if got := string(attrs(test.block)); got != test.want {
			t.Errorf("attrs(%+v) = %q, want %q", test.block, got, test.want)
		}
	}
}

// A span with a style is [text]{.name}, a link with one [text](target){.name}; it stands inside a word too and holds
// marks, but no other span or link.
func TestInlineStyles(t *testing.T) {
	for in, want := range map[string]string{
		"A [colored]{.accent} word":         `A <span class="style-accent">colored</span> word`,
		"Wort[teil]{.accent}e":              `Wort<span class="style-accent">teil</span>e`,
		"[**bold** in it]{.large}":          `<span class="style-large"><strong>bold</strong> in it</span>`,
		"**[in bold]{.small}**":             `<strong><span class="style-small">in bold</span></strong>`,
		"[see www.x.example]{.accent}":      `<span class="style-accent">see <a href="https://www.x.example">www.x.example</a></span>`,
		"[link](#a){.accent}":               `<a href="#a" class="style-accent" data-camus-link>link</a>`,
		"[link](#a){target=_blank .accent}": `<a href="#a" class="style-accent" target="_blank" rel="noopener" data-camus-link>link</a>`,
		"[link](#a){.accent target=_blank}": `<a href="#a" class="style-accent" target="_blank" rel="noopener" data-camus-link>link</a>`,
		// not a span: the text stays as it is
		"[x]{target=_blank} [y]{#a} [z]{.a .b} [w]{} []{.a} \\[v]{.a} [u]\\{.a}": `[x]{target=_blank} [y]{#a} [z]{.a .b} [w]{} []{.a} [v]{.a} [u]{.a}`,
		"[a [b]{.x}]{.y}": `[a <span class="style-x">b</span>]{.y}`,
	} {
		if got := string(inline(in)); got != want {
			t.Errorf("inline(%q)\n got %s\nwant %s", in, got, want)
		}
	}
	if got := PlainText("A [colored]{.accent} [link](#a){.large} {.lead}"); got != "A colored link" {
		t.Errorf("PlainText: %q", got)
	}
	if got := LinkTargets("[a]{.x} [b](#y){.x}"); strings.Join(got, " ") != "#y" {
		t.Errorf("LinkTargets: %v", got)
	}
}

// A passage in another language than the page is [text]{lang=fr}: the screen reader reads it with that pronunciation.
// It may have a style too, and a link a language; a language the markup cannot name stays text, and so do braces with
// a language at the end of a block, which only a span has.
func TestInlineLanguages(t *testing.T) {
	for in, want := range map[string]string{
		"She said [bonjour]{lang=fr}.":         `She said <span lang="fr">bonjour</span>.`,
		"[Obrigado]{.accent lang=pt-BR}":       `<span class="style-accent" lang="pt-BR">Obrigado</span>`,
		"[Accueil](#a){lang=fr target=_blank}": `<a href="#a" lang="fr" target="_blank" rel="noopener" data-camus-link>Accueil</a>`,
		"[x]{lang=FR} [y]{lang=f} [z]{lang=fr lang=de} [w]{lang=\"fr\"}": `[x]{lang=FR} [y]{lang=f} [z]{lang=fr lang=de} ` +
			`[w]{lang=&#34;fr&#34;}`,
	} {
		if got := string(inline(in)); got != want {
			t.Errorf("inline(%q)\n got %s\nwant %s", in, got, want)
		}
	}
	got := blocks("Merci {lang=fr}\n\nA [merci]{lang=fr}")
	want := []Block{{Kind: "p", Text: "Merci {lang=fr}"}, {Kind: "p", Text: "A [merci]{lang=fr}"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks: %+v", got)
	}
	if got := PlainText("She said [bonjour]{lang=fr}."); got != "She said bonjour." {
		t.Errorf("PlainText: %q", got)
	}
}

// The styles of a theme: those of the core, with the label the theme gives one, then its own; the look of the core's
// for those the theme leaves to it.
func TestStyles(t *testing.T) {
	th := &Theme{Manifest: &Manifest{Styles: StyleSet{
		Blocks: []StyleDef{{Name: "note", Label: "Hint"}, {Name: "boxed"}},
		Text:   []StyleDef{{Name: "brand", Label: "Brand color"}},
	}}}
	got := th.Styles()
	names := func(defs []StyleDef) (out []string) {
		for _, d := range defs {
			out = append(out, d.Name+"="+d.Label)
		}
		return out
	}
	if b := strings.Join(names(got.Blocks), ","); b != "lead=Lead,note=Hint,warning=Warning,small=Small print,center=Centered,boxed=boxed" {
		t.Errorf("blocks: %s", b)
	}
	if x := strings.Join(names(got.Text), ","); x != "accent=Accent color,large=Large,small=Small,brand=Brand color" {
		t.Errorf("text: %s", x)
	}
	css := th.StyleSheet()
	if strings.Contains(css, "style-note") || !strings.Contains(css, ":where(.style-lead){") ||
		strings.Count(css, "style-small") != 1 {
		t.Errorf("style sheet: %s", css)
	}
	var none *Theme
	if len(none.Styles().Blocks) != 5 || !strings.Contains(none.StyleSheet(), "style-note") {
		t.Errorf("a theme that cannot be loaded has the styles of the core")
	}
	bad := StyleSet{Blocks: []StyleDef{{Name: "a b"}, {Name: "x"}, {Name: "x"}}}
	if p := bad.problems(); len(p) != 2 {
		t.Errorf("problems: %v", p)
	}
}

func TestPlainText(t *testing.T) {
	text := "## The **fee**\n\nIt is _30 euros_, see [the bylaws](ref:/bylaws) and `\\*`.\n\n- one\n- two"
	if got := PlainText(text); got != "The fee\nIt is 30 euros, see the bylaws and *.\none\ntwo" {
		t.Fatalf("%q", got)
	}
}

// A block whose lines all begin with "|" is a table: a row of dashes below the first row makes it the head and says how
// the columns align, one above it aligns the columns of a table without a head; the rows get as many cells as the
// widest one; a cell holds marks and links.
func TestBlocksTables(t *testing.T) {
	got := blocks("Before\n\n| Day | **Time** |\n|:--|--:|\n| Mon | 18:00 |\n| Tue |\n\n" +
		"|---|:-:|\n| a \\| b | [c](#x) |\n\n\\| not a table\n\n| one line |")
	want := []Block{
		{Kind: "p", Text: "Before"},
		{
			Kind: "table", Head: true, Align: []string{"left", "right"},
			Rows: [][]string{{"Day", "**Time**"}, {"Mon", "18:00"}, {"Tue", ""}},
		},
		{Kind: "table", Align: []string{"", "center"}, Rows: [][]string{{"a | b", "[c](#x)"}}},
		{Kind: "p", Text: "| not a table"},
		{Kind: "table", Align: []string{""}, Rows: [][]string{{"one line"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks:\n got %+v\nwant %+v", got, want)
	}
	if html := string(table(got[1]).(template.HTML)); html != `<div class="text-table"><table><thead><tr>`+
		`<th scope="col" style="text-align:left">Day</th><th scope="col" style="text-align:right"><strong>Time</strong></th>`+
		`</tr></thead><tbody><tr><td style="text-align:left">Mon</td><td style="text-align:right">18:00</td></tr>`+
		`<tr><td style="text-align:left">Tue</td><td style="text-align:right"></td></tr></tbody></table></div>` {
		t.Errorf("table: %s", html)
	}
	if html := string(table(got[2]).(template.HTML)); !strings.Contains(html, `<td>a | b</td>`) ||
		strings.Contains(html, "<thead>") || !strings.Contains(html, `data-camus-link`) {
		t.Errorf("table without a head: %s", html)
	}
	if got := PlainText("| A | *b* |\n|---|---|\n| [c](#x) | d |"); got != "A\nb\nc\nd" {
		t.Errorf("PlainText = %q", got)
	}
	if got := LinkTargets("| [a](ref:/x) | b |"); !reflect.DeepEqual(got, []string{"ref:/x"}) {
		t.Errorf("LinkTargets = %v", got)
	}
	if got := table("| a | b |\n|---|---|\n\n| c \\| d |"); !reflect.DeepEqual(got, [][]string{{"a", "b"}, {"c | d"}}) {
		t.Errorf("table TEXT = %v", got)
	}
}

// Equals signs in the first cell of the row of dashes make the first column the head of each row, with or without a
// head above; a line ": …" above the first row is the caption of the table, with its marks. Without the row of dashes,
// or with equals signs elsewhere in it, there is no head of the rows; a line ": …" alone is a paragraph.
func TestTablesWithAHeadColumnAndACaption(t *testing.T) {
	text := ": Opening *hours* of [the hall](#hall)\n| Day | Time |\n|:==|---|\n| Mon | 18:00 |\n| Tue | 19:00 |\n\n" +
		"|===|---|\n| Mon | closed |\n\n| a | b |\n|---|===|\n| c | d |\n\n: alone\n\n:no space\n| a |"
	got := blocks(text)
	want := []Block{
		{
			Kind: "table", Head: true, Side: true, Align: []string{"left", ""},
			Caption: "Opening *hours* of [the hall](#hall)",
			Rows:    [][]string{{"Day", "Time"}, {"Mon", "18:00"}, {"Tue", "19:00"}},
		},
		{Kind: "table", Side: true, Align: []string{"", ""}, Rows: [][]string{{"Mon", "closed"}}},
		{Kind: "table", Align: []string{"", ""}, Rows: [][]string{{"a", "b"}, {"---", "==="}, {"c", "d"}}},
		{Kind: "p", Text: ": alone"},
		{Kind: "p", Text: ":no space | a |"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("blocks:\n got %+v\nwant %+v", got, want)
	}
	html := string(table(got[0]).(template.HTML))
	for _, part := range []string{
		`<table><caption>Opening <em>hours</em> of <a href="#hall"`,
		`<thead><tr><th scope="col" style="text-align:left">Day</th><th scope="col">Time</th></tr></thead>`,
		`<tbody><tr><th scope="row" style="text-align:left">Mon</th><td>18:00</td></tr>`,
	} {
		if !strings.Contains(html, part) {
			t.Errorf("table lacks %s: %s", part, html)
		}
	}
	if html := string(table(got[1]).(template.HTML)); html != `<div class="text-table"><table><tbody><tr>`+
		`<th scope="row">Mon</th><td>closed</td></tr></tbody></table></div>` {
		t.Errorf("table without a head: %s", html)
	}
	if got := LinkTargets(": See [the hall](ref:/hall)\n| a | b |"); !reflect.DeepEqual(got, []string{"ref:/hall"}) {
		t.Errorf("LinkTargets = %v", got)
	}
}
