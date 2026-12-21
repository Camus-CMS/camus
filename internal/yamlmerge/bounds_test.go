package yamlmerge_test

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/camus-cms/camus/internal/yamlmerge"
)

// measured runs work and says how long it took and how much it allocated.
func measured(work func()) (time.Duration, uint64) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	began := time.Now()
	work()
	took := time.Since(began)
	runtime.ReadMemStats(&after)
	return took, after.TotalAlloc - before.TotalAlloc
}

// A draft of many fields, or of a list of many entries, is merged in steps that grow with their number: each key was
// looked up in each mapping again, and each entry in the order of the list, and 20,000 keys took 18 seconds and
// 3.5 GB while the editorial server held the lock every save waits for.
func TestAMergeOfManyKeysTakesStepsThatGrowWithTheirNumber(t *testing.T) {
	const size = 40_000
	fields := func(changed string) yaml.MapSlice {
		out := yaml.MapSlice{}
		for i := range size {
			name, value := fmt.Sprint("field", i), "same"
			if name == changed {
				value = "changed"
			}
			out = append(out, yaml.MapItem{Key: name, Value: value})
		}
		return yaml.MapSlice{{Key: "title", Value: "Many fields"}, {Key: "fields", Value: out}}
	}
	entries := func(changed int, added bool) yaml.MapSlice {
		var out []any
		for i := range size {
			text := "same"
			if i == changed {
				text = "changed"
			}
			out = append(out, yaml.MapSlice{{Key: "id", Value: fmt.Sprint("entry", i)}, {Key: "text", Value: text}})
			if added && i%2 == 0 {
				out = append(out, yaml.MapSlice{{Key: "id", Value: fmt.Sprint("added", i)}, {Key: "text", Value: "new"}})
			}
		}
		return yaml.MapSlice{{Key: "title", Value: "Many entries"}, {Key: "elements", Value: out}}
	}
	var mapped, listed yamlmerge.Result
	took, allocated := measured(func() {
		mapped = yamlmerge.Merge(fields(""), fields("field1"), fields("field2"), nil)
		listed = yamlmerge.Merge(entries(-1, false), entries(1, false), entries(2, true), nil)
	})
	t.Logf("%v, %d MB", took, allocated>>20)
	merged := mapped.Merged[1].Value.(yaml.MapSlice)
	if len(mapped.Conflicts) != 0 || merged[1].Value != "changed" || merged[2].Value != "changed" || len(merged) != size {
		t.Errorf("the fields: %d conflicts, %v %v of %d", len(mapped.Conflicts), merged[1], merged[2], len(merged))
	}
	elements := listed.Merged[1].Value.([]any)
	text := func(k int) any { return elements[k].(yaml.MapSlice)[1].Value }
	added := slices.IndexFunc(elements, func(e any) bool { return e.(yaml.MapSlice)[0].Value == "added0" })
	// entry0, added0, entry1 (ours changed it), entry2 (theirs did), added2, …
	if len(listed.Conflicts) != 0 || len(elements) != size+size/2 || added != 1 || text(2) != "changed" ||
		text(3) != "changed" {
		t.Errorf("the entries: %d conflicts, %d entries, the first added at %d", len(listed.Conflicts), len(elements), added)
	}
	if took > 20*time.Second || allocated > 2<<30 { // a third of a second and 300 MB, three with the race detector
		t.Errorf("40,000 fields and 40,000 entries took %v and %d MB", took, allocated>>20)
	}
}

// A draft nested deeper than 64 levels is merged as one value below them: each level compared all of what lay below it
// again, and a draft 4000 deep (19 KB) took 18 seconds and 24 GB. What both sides changed below is a conflict there.
func TestAMergeGoesSixtyFourLevelsDeep(t *testing.T) {
	nested := func(leaf, beside string) yaml.MapSlice {
		var value any = leaf
		for range 4000 {
			value = yaml.MapSlice{{Key: "inner", Value: value}, {Key: "beside", Value: "same"}}
		}
		value.(yaml.MapSlice)[1].Value = beside
		return yaml.MapSlice{{Key: "title", Value: "Deep"}, {Key: "fields", Value: value}}
	}
	base, ours, theirs := nested("base", "same"), nested("ours", "same"), nested("theirs", "changed")
	var result yamlmerge.Result
	var lost []string
	took, allocated := measured(func() {
		result = yamlmerge.Merge(base, ours, theirs, nil)
		lost = yamlmerge.Lost(base, theirs, ours)
	})
	t.Logf("%v, %d MB", took, allocated>>20)
	cut := "/fields" + strings.Repeat("/inner", 63)
	if len(result.Conflicts) != 1 || result.Conflicts[0].Path != cut {
		t.Errorf("conflicts: %d, %v", len(result.Conflicts), result.Conflicts)
	}
	if fields := result.Merged[1].Value.(yaml.MapSlice); fields[1].Value != "changed" {
		t.Errorf("what only theirs changed above: %v", fields[1])
	}
	if !slices.Equal(lost, []string{cut, "/fields/beside"}) {
		t.Errorf("lost: %.200v", lost)
	}
	if took > 5*time.Second || allocated > 1<<30 { // 20 ms and 14 MB, 200 with the race detector
		t.Errorf("4000 levels took %v and %d MB", took, allocated>>20)
	}
}
