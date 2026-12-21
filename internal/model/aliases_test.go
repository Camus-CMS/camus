package model

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
)

// aliasBomb is YAML of a few hundred bytes whose aliases, written out, make fanout^levels copies of a reference (a
// "billion laughs"), below key: each level a list of the one before it, fanout times.
func aliasBomb(head, key string, levels, fanout int) string {
	var doc strings.Builder
	fmt.Fprintf(&doc, "%s%s:\n  a0: &a0 \"ref:/media/a.jpg\"\n", head, key)
	for i := 1; i <= levels; i++ {
		items := strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d, ", i-1), fanout), ", ")
		fmt.Fprintf(&doc, "  a%d: &a%d [%s]\n", i, i, items)
	}
	return doc.String()
}

// A document whose aliases, written out, would make it far larger than it is (a "billion laughs") is refused when it
// is read, a page and the metadata of a file as any other YAML: every walk through its values (its links, its JSON)
// would else go through every copy, a million of them from 400 bytes. Counting them takes no longer than reading the
// document, however many there would be. A few aliases are read as before, an alias in its own anchor too.
func TestADocumentWhoseAliasesWouldMakeItHugeIsRefused(t *testing.T) {
	head := "type: page\ntitle: Bomb\n"
	if _, err := Parse("/bomb.yaml", []byte(aliasBomb(head, "fields", 6, 10))); !errors.Is(err, yaml.ErrExcessiveAliasing) {
		t.Errorf("a page whose aliases make a million values: %v", err)
	}
	if _, err := ParseMeta("/_meta/a.jpg.yaml", []byte(aliasBomb("", "caption", 6, 10))); err == nil {
		t.Error("metadata whose aliases make a million values were read")
	}
	began := time.Now()
	if _, err := Parse("/bomb.yaml", []byte(aliasBomb(head, "fields", 60, 10))); err == nil ||
		time.Since(began) > 2*time.Second {
		t.Errorf("a page whose aliases make 10^60 values: %v after %v", err, time.Since(began))
	}
	if _, err := Parse("/ten-thousand.yaml", []byte(aliasBomb(head, "fields", 4, 10))); err != nil {
		t.Errorf("aliases that add ten thousand values: %v", err)
	}
	if _, err := Parse("/itself.yaml", []byte(head+"fields:\n  loop: &loop [a, *loop]\n")); err != nil {
		t.Errorf("an alias in its own anchor: %v", err)
	}
	page, err := Parse("/few.yaml", []byte("type: page\ntitle: Few\nfields:\n"+
		"  base: &base {color: red, size: 2}\n  one: *base\n  two: *base\n"))
	if err != nil {
		t.Fatal(err)
	}
	if two, _ := page.Fields["two"].(map[string]any); two["color"] != "red" {
		t.Errorf("a few aliases: %v", page.Fields)
	}
}
