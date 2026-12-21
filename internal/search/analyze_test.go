package search

import (
	"sync"
	"testing"
)

// Pages are indexed and searches answered side by side: the words are folded at the same time and stay right.
func TestWordsAreFoldedSideBySide(t *testing.T) {
	const word = "ärztinnen-café-são"
	want := fold(word)
	if want != "arztinnen-cafe-sao" {
		t.Fatalf("the word alone: %q", want)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				if got := fold(word); got != want {
					t.Errorf("the word beside others: %q", got)
					return
				}
			}
		})
	}
	wg.Wait()
}
