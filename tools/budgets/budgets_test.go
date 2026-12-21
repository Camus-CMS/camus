package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

const sample = `# the budgets
size.camus_bytes: 60000000  # the program

start.live_ms: 400          # a start
answer.page_ms: 2.50        # an answer
`

// The budgets file is read line by line, its comments kept when a budget is lowered; a line that is no budget, or a
// name without its unit, is refused.
func TestTheBudgetsAreReadAndWrittenWithTheirComments(t *testing.T) {
	budgets, err := parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"size.camus_bytes": 60000000, "start.live_ms": 400, "answer.page_ms": 2.5}
	if !reflect.DeepEqual(budgets, want) {
		t.Fatalf("parsed %v, want %v", budgets, want)
	}
	lowered := rewrite(sample, map[string]float64{"start.live_ms": 150, "answer.page_ms": 0.13})
	for _, line := range []string{
		"start.live_ms: 150          # a start", "answer.page_ms: 0.13        # an answer",
		"size.camus_bytes: 60000000  # the program",
	} {
		if !strings.Contains(lowered, line+"\n") {
			t.Errorf("rewritten without %q:\n%s", line, lowered)
		}
	}
	for _, wrong := range []string{"size: 1\n", "start.live: 400\n", "answer.page_ms: fast\n"} {
		if _, err := parse(wrong); err == nil {
			t.Errorf("%q was taken", wrong)
		}
	}
}

// The file in the repository is one the command reads.
func TestTheBudgetsOfTheRepository(t *testing.T) {
	text, err := os.ReadFile("budgets.yaml")
	if err != nil {
		t.Fatal(err)
	}
	budgets, err := parse(string(text))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"size.camus_bytes", "start.editorial_ms", "start.live_ms", "answer.page_ms",
		"answer.search_ms",
	} {
		if budgets[name] <= 0 {
			t.Errorf("no budget %s", name)
		}
	}
	for name := range answers {
		if budgets[name] <= 0 {
			t.Errorf("the answer %s is measured, but has no budget", name)
		}
	}
}

// A measurement over its budget fails it; a time counts only where times are checked (on the runner of the CI), the
// size everywhere.
func TestAMeasurementOverItsBudget(t *testing.T) {
	budgets := map[string]float64{"size.camus_bytes": 100, "start.live_ms": 10, "answer.page_ms": 1}
	measured := map[string]float64{"size.camus_bytes": 101, "start.live_ms": 20, "answer.page_ms": 0.5}
	over := func(results []result) []string {
		var names []string
		for _, res := range results {
			if res.Over {
				names = append(names, res.Name)
			}
		}
		return names
	}
	if got := over(compare(budgets, measured, false)); !reflect.DeepEqual(got, []string{"size.camus_bytes"}) {
		t.Errorf("elsewhere: over %v", got)
	}
	if got := over(compare(budgets, measured, true)); !reflect.DeepEqual(got,
		[]string{"size.camus_bytes", "start.live_ms"}) {
		t.Errorf("on the runner: over %v", got)
	}
}

// A budget only falls, to what was measured and some room for the noise, and only where it falls by more than a
// little; times only where they are checked.
func TestABudgetIsLoweredButNeverRaised(t *testing.T) {
	budgets := map[string]float64{
		"size.camus_bytes": 1000000, "start.live_ms": 2000, "answer.page_ms": 5, "answer.search_ms": 3,
	}
	measured := map[string]float64{
		"size.camus_bytes": 980000, // with its room 999600: less than 5 % lower, kept
		"start.live_ms":    100,    // 100 ms with at least 100 ms of room
		"answer.page_ms":   0.1,    // 0.1 ms with at least half a millisecond of room
		"answer.search_ms": 4,      // over its budget: never raised
	}
	want := map[string]float64{"start.live_ms": 200, "answer.page_ms": 0.6}
	if got := tightened(budgets, measured, true); !reflect.DeepEqual(got, want) {
		t.Errorf("lowered %v, want %v", got, want)
	}
	elsewhere := tightened(budgets, map[string]float64{"size.camus_bytes": 500000, "start.live_ms": 100}, false)
	if !reflect.DeepEqual(elsewhere, map[string]float64{"size.camus_bytes": 510000}) {
		t.Errorf("elsewhere lowered %v, want only the size", elsewhere)
	}
}

// A budget raised since a revision needs a line "Budget-Raised" naming it in a commit after it.
func TestARaisedBudgetSaysWhy(t *testing.T) {
	before := map[string]float64{"size.camus_bytes": 100, "start.live_ms": 10, "answer.page_ms": 1}
	now := map[string]float64{"size.camus_bytes": 120, "start.live_ms": 12, "answer.page_ms": 0.8, "answer.new_ms": 5}
	messages := "Camus encodes AVIF itself\n\nBudget-Raised: size.camus_bytes: the encoder of AVIF is built in\n" +
		"Budget-Raised: start.live_ms:\n" // a name without a reason is none
	if got := unexplainedRaises(before, now, messages); !reflect.DeepEqual(got, []string{"start.live_ms"}) {
		t.Errorf("unexplained %v, want [start.live_ms]", got)
	}
}

// The median of what was measured.
func TestTheMedian(t *testing.T) {
	for _, tc := range []struct {
		values []float64
		want   float64
	}{{nil, 0}, {[]float64{3, 1, 2}, 2}, {[]float64{4, 1, 3, 2}, 2.5}} {
		if got := median(tc.values); got != tc.want {
			t.Errorf("median(%v) = %v, want %v", tc.values, got, tc.want)
		}
	}
}
