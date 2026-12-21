package render

import (
	"reflect"
	"testing"
)

// What a ticket shop tells of the tickets of a page reaches a template as sold_out, left and url, and only as far as
// it is something to show: no address but one of the web, no count below one.
func TestTheAvailabilityAShopTellsIsChecked(t *testing.T) {
	for _, tc := range []struct {
		answer any
		want   map[string]any
	}{
		{
			map[string]any{"left": 3.0, "url": "https://shop.example/a"},
			map[string]any{"sold_out": false, "left": 3, "url": "https://shop.example/a"},
		},
		{map[string]any{"sold_out": true}, map[string]any{"sold_out": true, "left": 0, "url": ""}},
		{map[string]any{"left": -2.0, "url": "javascript:alert(1)"}, nil},
		{map[string]any{"left": 0.0}, nil},
		{"sold out", nil},
		{nil, nil},
	} {
		if got := availabilityOf(tc.answer); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v: %v, want %v", tc.answer, got, tc.want)
		}
	}
}
