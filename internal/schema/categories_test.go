package schema

import (
	"slices"
	"strings"
	"testing"
)

// namesOf are the names of the groups, in their order.
func namesOf(groups []GroupDef) []string {
	names := make([]string, len(groups))
	for i, group := range groups {
		names[i] = group.Name
	}
	return names
}

// The core sorts its elements into categories, which the dialog that adds an element shows in their order: every core
// element is in one, and every category holds one. The element that shows a pattern is offered by the patterns of the
// site, under a heading of their own.
func TestEveryCoreElementIsInACategory(t *testing.T) {
	reg := NewRegistry(Core())
	if problems := reg.Problems(); len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	categories := reg.ElementCategories()
	want := "text media highlights lists forms structure"
	if got := strings.Join(namesOf(categories), " "); got != want {
		t.Errorf("the categories of the core are %q, want %q", got, want)
	}
	held := map[string]int{}
	for name, def := range reg.Elements() {
		if def.Category == "" && name != PatternType {
			t.Errorf("the core element %q is in no category", name)
		}
		held[def.Category]++
	}
	for _, category := range categories {
		if held[category.Name] == 0 || category.Label == "" {
			t.Errorf("the category %q holds no element, or has no label (%q)", category.Name, category.Label)
		}
	}
	if defs := reg.Elements(); defs["video"].Category != "media" || defs["form-step"].Category != "forms" {
		t.Errorf("a video is a medium, a step a part of a form: %q %q", defs["video"].Category, defs["form-step"].Category)
	}
}

// An extension puts its elements into the categories of the core or into its own, which come after those of the core.
// A category none of the sources defines is a problem (the dialog shows such an element after them all), as is a
// category defined twice, and a category of a page type, which no dialog shows.
func TestAnExtensionPutsItsElementsIntoCategories(t *testing.T) {
	src, err := ParseSource("extension x", []byte(`
element_categories:
  - {name: shop, label: Shop}
elements:
  product-list:
    title: Products
    category: lists
  basket:
    title: Basket
    category: shop
`))
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(Core(), src)
	if problems := append(src.Problems(), reg.Problems()...); len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	names := namesOf(reg.ElementCategories())
	if names[len(names)-1] != "shop" || names[0] != "text" {
		t.Errorf("the categories of the extension follow those of the core: %v", names)
	}
	if defs := reg.Elements(); defs["product-list"].Category != "lists" || defs["basket"].Category != "shop" {
		t.Errorf("the elements keep their categories: %+v", defs)
	}

	bad, err := ParseSource("extension y", []byte(`
element_categories:
  - {name: lists, label: More lists}
  - {name: Bad Name, label: Bad}
  - {name: empty}
types:
  shop:
    title: Shop
    category: lists
elements:
  banner:
    title: Banner
    category: adverts
`))
	if err != nil {
		t.Fatal(err)
	}
	problems := append(bad.Problems(), NewRegistry(Core(), bad).Problems()...)
	for _, want := range []string{
		`type "shop": only an element has a category`,
		`invalid group name "Bad Name"`,
		`group "empty": a group needs a label`,
		`element_categories: group "lists" exists already`,
		`element "banner": its category "adverts" is defined by none of the core and the extensions`,
	} {
		if !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, want) }) {
			t.Errorf("no problem says %q: %v", want, problems)
		}
	}
}
