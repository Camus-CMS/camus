// Package a11y checks a page for what keeps people with disabilities from using it, as far as its HTML shows it:
// images, links, buttons, fields and frames without a name, tables without headers, headings that are empty or out of
// order, links whose text says nothing of where they lead, a page without a language or a title, and the images of
// the page that have no description (see Page). Each finding names its rule, the success criterion of WCAG 2.1 it is
// about, and whether it is an error, which a site can refuse to publish, or a warning, which a person has to judge.
//
// The page is checked as visitors get it (see render.Renderer.PageToCheck): the theme and the content together. The
// marks of its fields and content elements tell what lies in the content, which the editors fix, from what the theme
// shows around it, which an administrator takes to the theme (Finding.Theme). Colors, contrast and layout are not in
// the markup and not checked here; neither is whether a description says what an image shows.
package a11y

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Level says how a finding weighs.
type Level string

// The levels of a finding.
const (
	// Error: the page fails a success criterion; a site that requires accessibility does not publish it (see
	// site.Site.Accessibility).
	Error Level = "error"
	// Warning: the page likely fails one, which a person has to judge.
	Warning Level = "warning"
)

// The rules of the check, as findings name them.
const (
	RulePageLang         = "page-lang"          // the page names no language (<html lang>)
	RulePageTitle        = "page-title"         // the page has no title (<title>)
	RuleImageDescription = "image-description"  // an image of the page has no description, nor is it decoration
	RuleImageAlt         = "image-alt"          // an image has no alt attribute at all
	RuleImageFilename    = "image-alt-filename" // the description of an image is the name of its file
	RuleLinkName         = "link-name"          // a link without text
	RuleLinkText         = "link-text"          // the text of a link says nothing of where it leads, or is an address
	RuleLinkSameText     = "link-same-text"     // links with the same text lead to different places
	RuleButtonName       = "button-name"        // a button without text
	RuleFieldLabel       = "field-label"        // a field of a form without a label
	RuleFrameTitle       = "frame-title"        // an embedded frame (a video, a map) without a title
	RuleTableHeaders     = "table-headers"      // a table without header cells
	RuleEmptyHeading     = "empty-heading"      // a heading without text
	RuleHeadingOrder     = "heading-order"      // a heading skips a level (h2, then h4)
	RulePageHeading      = "page-heading"       // the page has no heading of the first level
	RuleVideoCaptions    = "video-captions"     // a video with sound to it has no captions (<track kind=captions>)
)

// rules are the level and the success criterion of WCAG 2.1 of each rule.
var rules = map[string]struct {
	level Level
	wcag  string
}{
	RulePageLang:         {Error, "3.1.1"},
	RulePageTitle:        {Error, "2.4.2"},
	RuleImageDescription: {Error, "1.1.1"},
	RuleImageAlt:         {Error, "1.1.1"},
	RuleImageFilename:    {Warning, "1.1.1"},
	RuleLinkName:         {Error, "2.4.4"},
	RuleLinkText:         {Warning, "2.4.4"},
	RuleLinkSameText:     {Warning, "2.4.4"},
	RuleButtonName:       {Error, "4.1.2"},
	RuleFieldLabel:       {Error, "3.3.2"},
	RuleFrameTitle:       {Error, "4.1.2"},
	RuleTableHeaders:     {Error, "1.3.1"},
	RuleEmptyHeading:     {Error, "2.4.6"},
	RuleHeadingOrder:     {Warning, "1.3.1"},
	RulePageHeading:      {Warning, "1.3.1"},
	RuleVideoCaptions:    {Warning, "1.2.2"},
}

// Finding is one thing the check found.
type Finding struct {
	Rule  string `json:"rule"`
	Level Level  `json:"level"`
	WCAG  string `json:"wcag"` // the success criterion, "2.4.4"
	// Text is what the finding is about, as the page has it: the text of a link or a heading, the description of an
	// image, the address a link without text leads to, the file of an image (at most maxText characters).
	Text string `json:"text,omitempty"`
	// Tag is the HTML element it is about ("a", "img", "h3"), empty for the page as a whole.
	Tag string `json:"tag,omitempty"`
	// Field and Element: the field of the page and the content element it lies in, as the editor names them
	// ("fields.body", "fields.elements.2"); From: the page an element it lies in comes from, which the page inherits.
	Field   string `json:"field,omitempty"`
	Element string `json:"element,omitempty"`
	From    string `json:"from,omitempty"`
	// Theme: the theme or an extension writes it, not the content: it lies around the content, or it is a text of a
	// content element that none of its fields holds (see templateText).
	Theme bool `json:"theme,omitempty"`
	// Levels: of a heading out of order, the level before it and its own.
	Levels []int `json:"levels,omitempty"`
}

// Report is what the check found on a page.
type Report struct {
	Lang     string    `json:"lang,omitempty"` // the language the page names
	Findings []Finding `json:"findings"`
}

// Counts are the errors and the warnings of the report in the content of the page (not in the theme).
func (r *Report) Counts() (errors, warnings int) {
	for _, finding := range r.Findings {
		switch {
		case finding.Theme:
		case finding.Level == Error:
			errors++
		default:
			warnings++
		}
	}
	return errors, warnings
}

// Sorted are the findings in the order a list shows them: the errors in the content first, then its warnings, then
// what the theme writes; within each in the order of the page.
func Sorted(findings []Finding) []Finding {
	weight := func(finding Finding) int {
		switch {
		case finding.Theme:
			return 2
		case finding.Level == Error:
			return 0
		}
		return 1
	}
	out := slices.Clone(findings)
	slices.SortStableFunc(out, func(x, y Finding) int { return weight(x) - weight(y) })
	return out
}

// Options are what the check needs to know beyond the page.
type Options struct {
	// VagueLinks gives the texts of links that say nothing of where they lead, in lower case, in a language (see
	// langpack.Formats.VagueLinks); nil: none.
	VagueLinks func(lang string) []string
}

// maxText is how many characters a finding quotes of what it is about.
const maxText = 80

// Check checks the HTML of a page.
func Check(page []byte, opts Options) *Report {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return &Report{Findings: []Finding{}}
	}
	check := &checker{
		byID: map[string]*html.Node{}, labelFor: map[string]bool{}, report: &Report{Findings: []Finding{}},
	}
	check.index(doc)
	if root := find(doc, atom.Html); root != nil {
		check.report.Lang = strings.TrimSpace(attr(root, "lang"))
	}
	if check.report.Lang == "" {
		check.add(RulePageLang, nil, "")
	}
	if title := find(doc, atom.Title); title == nil || check.text(title) == "" {
		check.add(RulePageTitle, nil, "")
	}
	if opts.VagueLinks != nil {
		check.vague = map[string]bool{}
		for _, text := range opts.VagueLinks(check.report.Lang) {
			check.vague[strings.ToLower(text)] = true
		}
	}
	if body := find(doc, atom.Body); body != nil {
		check.walk(body)
	}
	if check.headings > 0 && !check.firstLevel {
		check.add(RulePageHeading, nil, "")
	}
	check.sameText()
	return check.report
}

// checker walks the elements of a page.
type checker struct {
	report   *Report
	byID     map[string]*html.Node
	labelFor map[string]bool // the ids <label for> names
	vague    map[string]bool

	lastLevel  int  // of the heading before
	headings   int  // how many there are
	firstLevel bool // one of the first level is there
	links      []link
}

// link is a link of the page with a text, for the links with the same text (see sameText).
type link struct {
	node *html.Node
	text string
	href string
}

// index notes the elements by id and the ids the labels name.
func (c *checker) index(node *html.Node) {
	if node.Type == html.ElementNode {
		if id := attr(node, "id"); id != "" {
			c.byID[id] = node
		}
		if node.DataAtom == atom.Label {
			if target := attr(node, "for"); target != "" && c.text(node) != "" {
				c.labelFor[target] = true
			}
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		c.index(child)
	}
}

// walk checks the elements below node that people perceive: those hidden from everybody are left out.
func (c *checker) walk(node *html.Node) {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || hidden(child) {
			continue
		}
		c.element(child)
		switch child.DataAtom {
		case atom.Script, atom.Style, atom.Template, atom.Noscript:
		default:
			c.walk(child)
		}
	}
}

// element checks one element.
func (c *checker) element(node *html.Node) {
	role := attr(node, "role")
	switch node.DataAtom {
	case atom.Img:
		c.image(node, role)
	case atom.A:
		if hasAttr(node, "href") {
			c.link(node)
		}
	case atom.Button:
		if c.name(node) == "" {
			c.add(RuleButtonName, node, "")
		}
	case atom.Input:
		c.input(node)
	case atom.Select, atom.Textarea:
		if !c.labeled(node) {
			c.add(RuleFieldLabel, node, attr(node, "name"))
		}
	case atom.Iframe:
		if strings.TrimSpace(attr(node, "title")) == "" && strings.TrimSpace(attr(node, "aria-label")) == "" {
			c.add(RuleFrameTitle, node, attr(node, "src"))
		}
	case atom.Video:
		if !hasCaptions(node) && !(hasAttr(node, "muted") && !hasAttr(node, "controls")) {
			c.add(RuleVideoCaptions, node, fileOf(attr(node, "src")))
		}
	case atom.Table:
		if role != "presentation" && role != "none" && rows(node) > 1 && find(node, atom.Th) == nil {
			c.add(RuleTableHeaders, node, "")
		}
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		c.heading(node, int(node.Data[1]-'0'))
	default:
		if role == "button" && c.name(node) == "" {
			c.add(RuleButtonName, node, "")
		}
	}
}

// fileName is a description that is the name of a file: "IMG_2041.jpg", "dsc0042", "stage.png".
var fileName = regexp.MustCompile(
	`(?i)(\.(jpe?g|png|gif|webp|avif|svg|tiff?|heic|bmp)$)|^(img|dsc|dscf|dscn|pxl|p|photo)[_-]?\d{3,}`)

// image checks an image that is not decoration: it needs a description, and one that is not the name of its file.
func (c *checker) image(node *html.Node, role string) {
	if role == "presentation" || role == "none" {
		return
	}
	if !hasAttr(node, "alt") {
		if strings.TrimSpace(attr(node, "aria-label")) == "" && attr(node, "aria-labelledby") == "" {
			c.add(RuleImageAlt, node, baseName(attr(node, "src")))
		}
		return
	}
	if alt := strings.TrimSpace(attr(node, "alt")); alt != "" && fileName.MatchString(alt) {
		c.add(RuleImageFilename, node, alt)
	}
}

// link checks the text of a link: it needs one, and one that says where it leads, not "more" or an address; the
// links with a text are kept to find texts that lead to different places (sameText).
func (c *checker) link(node *html.Node) {
	text := c.name(node)
	if text == "" {
		c.add(RuleLinkName, node, attr(node, "href"))
		return
	}
	plain := strings.ToLower(strings.TrimFunc(text, func(r rune) bool {
		return unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsSpace(r)
	}))
	switch {
	case c.vague[plain]:
		c.add(RuleLinkText, node, text)
		return
	case strings.HasPrefix(plain, "http://") || strings.HasPrefix(plain, "https://") ||
		strings.HasPrefix(plain, "www."):
		c.add(RuleLinkText, node, text)
		return
	}
	c.links = append(c.links, link{node: node, text: plain, href: sameTarget(attr(node, "href"))})
}

// sameTarget is an address as far as it names a target: without its fragment and a slash at the end.
func sameTarget(href string) string {
	href, _, _ = strings.Cut(strings.TrimSpace(href), "#")
	if len(href) > 1 {
		href = strings.TrimSuffix(href, "/")
	}
	return href
}

// sameText adds a finding for each text of links that lead to different places: at the first link with it, one in the
// content of the page where there is one.
func (c *checker) sameText() {
	targets := map[string]map[string]bool{}
	first := map[string]*html.Node{}
	var order []string
	for _, entry := range c.links {
		if targets[entry.text] == nil {
			targets[entry.text] = map[string]bool{}
			order = append(order, entry.text)
		}
		targets[entry.text][entry.href] = true
		if first[entry.text] == nil || (inTheme(first[entry.text]) && !inTheme(entry.node)) {
			first[entry.text] = entry.node
		}
	}
	for _, text := range order {
		if len(targets[text]) > 1 {
			c.add(RuleLinkSameText, first[text], c.name(first[text]))
		}
	}
}

// notFields are the inputs that need no label of their own: the buttons, which their value names, and what is hidden.
var notFields = map[string]bool{"hidden": true, "submit": true, "reset": true, "button": true, "image": true}

// input checks a field of a form: an image button needs a description, a button a name, every other field a label.
func (c *checker) input(node *html.Node) {
	typ := strings.ToLower(attr(node, "type"))
	switch {
	case typ == "image":
		if strings.TrimSpace(attr(node, "alt")) == "" && c.name(node) == "" {
			c.add(RuleImageAlt, node, baseName(attr(node, "src")))
		}
	case typ == "button" || typ == "submit" || typ == "reset":
		if typ == "button" && strings.TrimSpace(attr(node, "value")) == "" && c.name(node) == "" {
			c.add(RuleButtonName, node, "")
		}
	case !notFields[typ] && !c.labeled(node):
		c.add(RuleFieldLabel, node, attr(node, "name"))
	}
}

// labeled says whether a field has a label: a <label> around it or naming it, or aria-label, aria-labelledby or a
// title.
func (c *checker) labeled(node *html.Node) bool {
	if strings.TrimSpace(attr(node, "aria-label")) != "" || strings.TrimSpace(attr(node, "title")) != "" ||
		c.labelledBy(node) != "" {
		return true
	}
	if id := attr(node, "id"); id != "" && c.labelFor[id] {
		return true
	}
	for up := node.Parent; up != nil; up = up.Parent {
		if up.Type == html.ElementNode && up.DataAtom == atom.Label {
			return true
		}
	}
	return false
}

// heading checks a heading: it needs a text, and its level comes at most one below the heading before it, which
// people with a screen reader move by.
func (c *checker) heading(node *html.Node, level int) {
	c.headings++
	if c.name(node) == "" {
		c.add(RuleEmptyHeading, node, "")
		return
	}
	if level == 1 {
		c.firstLevel = true
	}
	if c.lastLevel > 0 && level > c.lastLevel+1 {
		finding := c.add(RuleHeadingOrder, node, c.name(node))
		finding.Levels = []int{c.lastLevel, level}
	}
	c.lastLevel = level
}

// add adds a finding of the rule about node (nil: the page as a whole).
func (c *checker) add(rule string, node *html.Node, text string) *Finding {
	finding := Finding{Rule: rule, Level: rules[rule].level, WCAG: rules[rule].wcag, Text: clip(text)}
	if node != nil {
		finding.Tag = node.Data
		var kind string
		finding.Field, kind, finding.Element, finding.From = marks(node)
		if templateText[rule] && (finding.Field == "" || !textKinds[kind]) {
			finding.Field, finding.Element, finding.From = "", "", ""
		}
		finding.Theme = finding.Field == "" && finding.Element == "" && finding.From == ""
	} else {
		finding.Theme = true
	}
	c.report.Findings = append(c.report.Findings, finding)
	return &c.report.Findings[len(c.report.Findings)-1]
}

// templateText are the rules about a text, which outside a field the editors write is the text of a template, of the
// theme or of an extension, which they cannot change: "Read more" below a teaser in a content element, the headings of
// a list of events, the address of a field of a link, which the template shows as its text.
var templateText = map[string]bool{
	RuleLinkName: true, RuleLinkText: true, RuleLinkSameText: true, RuleButtonName: true, RuleEmptyHeading: true,
	RuleHeadingOrder: true,
}

// textKinds are the kinds of fields whose text the editors write (see render.Env.Field); "" where a mark names none.
var textKinds = map[string]bool{"": true, "text": true, "plain": true, "blocks": true}

// marks are the field and its kind, the content element and the page of an inherited element that node lies in.
func marks(node *html.Node) (field, kind, element, from string) {
	for up := node; up != nil; up = up.Parent {
		if up.Type != html.ElementNode {
			continue
		}
		if field == "" {
			field, kind = attr(up, "data-camus-field"), attr(up, "data-camus-kind")
		}
		if element == "" {
			element = attr(up, "data-camus-element")
		}
		if from == "" {
			from = attr(up, "data-camus-from-path")
		}
	}
	return field, kind, element, from
}

// inTheme says whether node lies outside the content of the page.
func inTheme(node *html.Node) bool {
	field, _, element, from := marks(node)
	return field == "" && element == "" && from == ""
}

// name is the accessible name of an element, simplified: aria-labelledby, aria-label, its text (with the descriptions
// of its images), its title.
func (c *checker) name(node *html.Node) string {
	if text := c.labelledBy(node); text != "" {
		return text
	}
	if label := collapse(attr(node, "aria-label")); label != "" {
		return label
	}
	if text := c.text(node); text != "" {
		return text
	}
	return collapse(attr(node, "title"))
}

// labelledBy is the text of the elements aria-labelledby names.
func (c *checker) labelledBy(node *html.Node) string {
	var parts []string
	for _, id := range strings.Fields(attr(node, "aria-labelledby")) {
		if target := c.byID[id]; target != nil {
			if text := c.text(target); text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.Join(parts, " ")
}

// text is the text of node as it reads: its text and the descriptions of its images, without what is hidden.
func (c *checker) text(node *html.Node) string {
	var out strings.Builder
	var collect func(*html.Node)
	collect = func(part *html.Node) {
		switch part.Type {
		case html.TextNode:
			out.WriteString(part.Data)
			return
		case html.ElementNode:
			if part != node && hidden(part) {
				return
			}
			switch part.DataAtom {
			case atom.Script, atom.Style, atom.Template:
				return
			case atom.Img, atom.Area:
				out.WriteString(" " + attr(part, "alt") + " ")
				return
			case atom.Input:
				if strings.EqualFold(attr(part, "type"), "image") {
					out.WriteString(" " + attr(part, "alt") + " ")
				}
				return
			case atom.Svg:
				if label := attr(part, "aria-label"); label != "" {
					out.WriteString(" " + label + " ")
					return
				}
			}
		}
		for child := part.FirstChild; child != nil; child = child.NextSibling {
			collect(child)
		}
	}
	collect(node)
	return collapse(out.String())
}

// hidden says whether nobody perceives node: hidden, aria-hidden or display: none.
func hidden(node *html.Node) bool {
	if hasAttr(node, "hidden") || attr(node, "aria-hidden") == "true" {
		return true
	}
	if node.DataAtom == atom.Input && strings.EqualFold(attr(node, "type"), "hidden") {
		return true
	}
	style := strings.ReplaceAll(strings.ToLower(attr(node, "style")), " ", "")
	return strings.Contains(style, "display:none")
}

// rows is how many rows a table has, those of tables inside it left out.
func rows(table *html.Node) int {
	count := 0
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != html.ElementNode || child.DataAtom == atom.Table {
				continue
			}
			if child.DataAtom == atom.Tr {
				count++
			}
			walk(child)
		}
	}
	walk(table)
	return count
}

// find is the first element of a kind below node, node itself included.
// hasCaptions: does the video have a track of captions or subtitles (a warning is all the check can give: whether the
// video has sound, or the captions say what it does, it cannot tell). A video without controls that plays muted is an
// image that moves, and needs none.
func hasCaptions(video *html.Node) bool {
	for child := video.FirstChild; child != nil; child = child.NextSibling {
		kind := strings.ToLower(attr(child, "kind"))
		if child.DataAtom == atom.Track && (kind == "captions" || kind == "subtitles") {
			return true
		}
	}
	return false
}

// fileOf is the name of the file an address leads to, without its query and anchor.
func fileOf(address string) string {
	if cut := strings.IndexAny(address, "?#"); cut >= 0 {
		address = address[:cut]
	}
	return address[strings.LastIndex(address, "/")+1:]
}

// find is the first element of a kind in a tree, the node itself included; nil when there is none.
func find(node *html.Node, kind atom.Atom) *html.Node {
	if node.Type == html.ElementNode && node.DataAtom == kind {
		return node
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if found := find(child, kind); found != nil {
			return found
		}
	}
	return nil
}

// attr is the value of an attribute of an element; "" when it has none.
func attr(node *html.Node, name string) string {
	for _, a := range node.Attr {
		if a.Namespace == "" && a.Key == name {
			return a.Val
		}
	}
	return ""
}

// hasAttr says whether an element has an attribute, empty or not: alt="" marks an image as decoration.
func hasAttr(node *html.Node, name string) bool {
	for _, a := range node.Attr {
		if a.Namespace == "" && a.Key == name {
			return true
		}
	}
	return false
}

// collapse trims a text and makes every run of white space in it one space.
func collapse(text string) string { return strings.Join(strings.Fields(text), " ") }

// clip shortens a text to maxText characters.
func clip(text string) string {
	runes := []rune(collapse(text))
	if len(runes) <= maxText {
		return string(runes)
	}
	return string(runes[:maxText-1]) + "…"
}

// baseName is the name of the file of an address, without its query: "stage.jpg".
func baseName(address string) string {
	address, _, _ = strings.Cut(address, "?")
	if slash := strings.LastIndex(address, "/"); slash >= 0 {
		address = address[slash+1:]
	}
	return address
}
