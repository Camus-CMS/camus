package repotest

import (
	"regexp"
	"strings"
	"testing"
)

// lightDark is a call of light-dark() with its colors; a comment that names the function writes it without them.
var lightDark = regexp.MustCompile(`light-dark\(\s*[^)\s]`)

// screenWide is a width of the whole screen (width: 100vw) or a margin out by half of it (calc(50% - 50vw)), as a band
// from edge to edge took them; a bound such as min(420px, 100vw) and the sizes of an image (50vw) are none.
var screenWide = regexp.MustCompile(`width:\s*100vw|-\s*50vw\b`)

// gridColumns is the value of grid-template-columns; boundedTrack a track with a minimum of its own, minmax(0, 1fr) or
// minmax(min(100%, 340px), 1fr), which is taken out before bareFraction looks for a track that shares the width.
var (
	gridColumns  = regexp.MustCompile(`grid-template-columns:\s*([^;]+)`)
	boundedTrack = regexp.MustCompile(`minmax\((?:[^()]|\([^()]*\))*\)`)
	bareFraction = regexp.MustCompile(`(?:^|[\s(,])[0-9.]+fr\b`)
)

// styleText is an element of the editorial UI made with its style as text: h('p', {style: 'white-space: pre-wrap'}).
var styleText = regexp.MustCompile("\\bh\\(\\s*'[a-z0-9-]+',\\s*\\{[^}]*\\bstyle:\\s*['\"`]")

// The styles of the editorial UI and of the themes set the colors of the dark scheme in a block of their own, not with
// light-dark(): Safari 18 resolved it by the system again once a link had opened another tab, though the page still
// said light, until a reload.
func TestTheStylesSetTheDarkColorsApart(t *testing.T) {
	for _, name := range trackedFiles(t, ".css", ".html", ".gohtml", ".js", ".mjs") {
		for index, line := range linesOf(t, name) {
			if lightDark.MatchString(line) {
				t.Errorf("%s:%d sets a color with light-dark(): set the dark one in a block of its own, "+
					"@media (prefers-color-scheme: dark)", name, index+1)
			}
		}
	}
}

// What reaches from edge to edge takes the width of the page (100%, or 100cqw of a container), not of the screen:
// Safari on an iPhone held across counts the margins beside the camera into 100vw, so a band of 100vw stood out of the
// page, Safari zoomed the page out to show it, and its left part lay under that margin (the highlight of Stage), and a
// lightbox of 100vw put its close button there.
func TestTheStylesTakeNoWidthOfTheScreen(t *testing.T) {
	for _, name := range trackedFiles(t, ".css", ".html", ".gohtml", ".js", ".mjs") {
		for index, line := range linesOf(t, name) {
			if screenWide.MatchString(line) {
				t.Errorf("%s:%d takes the width of the screen (100vw, 50vw): take that of the page or of a "+
					"container (100%%, 100cqw, inset: 0)", name, index+1)
			}
		}
	}
}

// The scripts of the editorial UI set a style of an element as an object, {style: {whiteSpace: 'pre-wrap'}}, which h()
// gives the element through the CSSOM: the policy of the UI (style-src 'self') refuses a style attribute set as text,
// and the browser drops it without a word but one in the console.
func TestTheEditorialUISetsNoStyleAsText(t *testing.T) {
	for _, name := range trackedFiles(t, ".js") {
		if !strings.HasPrefix(name, "internal/ui/web/") {
			continue
		}
		for index, line := range linesOf(t, name) {
			if styleText.MatchString(line) {
				t.Errorf("%s:%d sets a style as text, which the policy of the UI refuses: give it as an object, "+
					"{style: {whiteSpace: 'pre-wrap'}}", name, index+1)
			}
		}
	}
}

// A column of the editorial UI that shares the width (1fr) starts at 0, minmax(0, 1fr): a bare 1fr is at least as
// wide as its widest content, so the choice of the type of a page, with a long type among its options, made the row of
// title and type wider than a narrow form beside the preview, and the form scrolled sideways.
func TestTheGridsOfTheEditorialUIStartAtZero(t *testing.T) {
	for _, name := range trackedFiles(t, ".css") {
		if !strings.HasPrefix(name, "internal/ui/web/") {
			continue
		}
		for index, line := range linesOf(t, name) {
			match := gridColumns.FindStringSubmatch(line)
			if match != nil && bareFraction.MatchString(boundedTrack.ReplaceAllString(match[1], "")) {
				t.Errorf("%s:%d has a column of 1fr, which is as wide as its widest content: "+
					"write minmax(0, 1fr)", name, index+1)
			}
		}
	}
}
