package mailhtml

import (
	"cmp"
	"slices"
	"strings"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

// Inline writes the rules of the style sheets of an HTML document (its <style> elements) into the style attribute of
// each element of its body they apply to, as the cascade would: the rule with the higher specificity wins, of equal
// ones the later; what an element's own style attribute says wins over a rule without !important. The style sheets
// stay, for the mail programs that read them: the rules of an @media (a narrow screen) apply only there, which is why
// they need !important to win over what is now in the elements. A selector the inliner cannot match (:hover, a
// pseudo-element) is left to the style sheet.
func Inline(document string) (string, error) {
	doc, err := html.Parse(strings.NewReader(document))
	if err != nil {
		return "", err
	}
	var sheets strings.Builder
	var body *html.Node
	for node := range doc.Descendants() {
		switch {
		case node.Type == html.ElementNode && node.Data == "style":
			for child := range node.ChildNodes() {
				if child.Type == html.TextNode {
					sheets.WriteString(child.Data + "\n")
				}
			}
		case node.Type == html.ElementNode && node.Data == "body":
			body = node
		}
	}
	if body == nil {
		return render(doc)
	}
	for node, decls := range given(body, parseRules(sheets.String())) {
		applyStyle(node, decls)
	}
	return render(doc)
}

// given is what the rules say of each element of body (and of body itself), in the order of the rules.
func given(body *html.Node, rules []rule) map[*html.Node][]declaration {
	said := map[*html.Node][]declaration{}
	for order, rule := range rules {
		for _, text := range splitOutsideQuotes(rule.selector, ',') {
			selector, err := cascadia.Parse(strings.TrimSpace(text))
			if err != nil { // not one to match here: the style sheet keeps it
				continue
			}
			nodes := cascadia.QueryAll(body, selector)
			if selector.Match(body) {
				nodes = append(nodes, body)
			}
			for _, node := range nodes {
				for _, decl := range rule.declarations {
					decl.specificity, decl.order = selector.Specificity(), order
					said[node] = append(said[node], decl)
				}
			}
		}
	}
	return said
}

func render(doc *html.Node) (string, error) {
	var out strings.Builder
	if err := html.Render(&out, doc); err != nil {
		return "", err
	}
	return out.String(), nil
}

// declaration is a property and its value, with the weight of the rule it comes from.
type declaration struct {
	property, value string
	important       bool
	specificity     cascadia.Specificity
	order           int
}

type rule struct {
	selector     string
	declarations []declaration
}

// applyStyle sets the style attribute of an element: for each property the declaration that wins, with what the
// element said itself where that wins.
func applyStyle(node *html.Node, decls []declaration) {
	// the winner of each property: !important first, then specificity, then the later rule
	slices.SortStableFunc(decls, func(one, other declaration) int {
		if one.important != other.important {
			if one.important {
				return 1
			}
			return -1
		}
		if c := compareSpecificity(one.specificity, other.specificity); c != 0 {
			return c
		}
		return cmp.Compare(one.order, other.order)
	})
	winner := map[string]declaration{}
	var properties []string
	for _, decl := range decls {
		if _, ok := winner[decl.property]; !ok {
			properties = append(properties, decl.property)
		}
		winner[decl.property] = decl
	}
	var own []declaration
	for i, attr := range node.Attr {
		if attr.Key == "style" {
			own = parseDeclarations(attr.Val)
			node.Attr = slices.Delete(node.Attr, i, i+1)
			break
		}
	}
	for _, decl := range own {
		if current, ok := winner[decl.property]; ok && current.important && !decl.important {
			continue
		}
		if _, ok := winner[decl.property]; !ok {
			properties = append(properties, decl.property)
		}
		winner[decl.property] = decl
	}
	parts := make([]string, 0, len(properties))
	for _, property := range properties {
		decl := winner[property]
		value := decl.value
		if decl.important {
			value += " !important"
		}
		parts = append(parts, property+":"+value)
	}
	node.Attr = append(node.Attr, html.Attribute{Key: "style", Val: strings.Join(parts, ";")})
}

func compareSpecificity(a, b cascadia.Specificity) int {
	for i := range a {
		if c := cmp.Compare(a[i], b[i]); c != 0 {
			return c
		}
	}
	return 0
}

// parseRules reads the rules of a style sheet, in their order; the at-rules (@media, @font-face …) are left out.
func parseRules(sheet string) []rule {
	sheet = stripComments(sheet)
	var rules []rule
	for i := 0; i < len(sheet); {
		open := strings.IndexByte(sheet[i:], '{')
		if open < 0 {
			break
		}
		prelude := strings.TrimSpace(sheet[i : i+open])
		end := closing(sheet, i+open)
		if strings.HasPrefix(prelude, "@") {
			// an at-rule ends at its block, or at a semicolon before it (@import, @charset)
			if semicolon := strings.IndexByte(sheet[i:i+open], ';'); semicolon >= 0 {
				i += semicolon + 1
				continue
			}
			i = end + 1
			continue
		}
		if decls := parseDeclarations(sheet[i+open+1 : min(end, len(sheet))]); prelude != "" && len(decls) > 0 {
			rules = append(rules, rule{selector: prelude, declarations: decls})
		}
		i = end + 1
	}
	return rules
}

// closing is the index of the brace that closes the block opened at open (the end of the sheet when none does).
func closing(sheet string, open int) int {
	depth := 0
	var quote byte
	for i := open; i < len(sheet); i++ {
		switch char := sheet[i]; {
		case quote != 0:
			if char == quote {
				quote = 0
			}
		case char == '"' || char == '\'':
			quote = char
		case char == '{':
			depth++
		case char == '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(sheet)
}

// parseDeclarations reads "color: red; padding: 0 !important" (a block of a rule, a style attribute).
func parseDeclarations(block string) []declaration {
	var decls []declaration
	for _, part := range splitOutsideQuotes(block, ';') {
		property, value, ok := strings.Cut(part, ":")
		property, value = strings.ToLower(strings.TrimSpace(property)), strings.TrimSpace(value)
		if !ok || property == "" || value == "" {
			continue
		}
		important := false
		if lower := strings.ToLower(value); strings.HasSuffix(lower, "!important") {
			important, value = true, strings.TrimSpace(value[:len(value)-len("!important")])
		}
		decls = append(decls, declaration{property: property, value: value, important: important})
	}
	return decls
}

// splitOutsideQuotes splits at sep where it is in no quotes and no brackets (a url("a;b")).
func splitOutsideQuotes(text string, sep byte) []string {
	var parts []string
	var quote byte
	depth, start := 0, 0
	for i := range len(text) {
		switch char := text[i]; {
		case quote != 0:
			if char == quote {
				quote = 0
			}
		case char == '"' || char == '\'':
			quote = char
		case char == '(':
			depth++
		case char == ')':
			depth = max(depth-1, 0)
		case char == sep && depth == 0:
			parts = append(parts, text[start:i])
			start = i + 1
		}
	}
	return append(parts, text[start:])
}

func stripComments(sheet string) string {
	var out strings.Builder
	for {
		start := strings.Index(sheet, "/*")
		if start < 0 {
			out.WriteString(sheet)
			return out.String()
		}
		out.WriteString(sheet[:start])
		end := strings.Index(sheet[start+2:], "*/")
		if end < 0 {
			return out.String()
		}
		sheet = sheet[start+2+end+2:]
	}
}
