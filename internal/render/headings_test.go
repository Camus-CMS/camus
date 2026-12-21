package render

import "testing"

// A view that another one renders is headed one level below the heading its list lies under (Under), h3 where the
// template that renders it says nothing; a view within that view starts again from what its own list says, and a
// level beyond the six of HTML counts as the nearest of them.
func TestAnEmbeddedViewIsHeadedOneLevelBelowItsList(t *testing.T) {
	env := testEnv(t, offerFiles, at("2026-10-10T12:00"), 1)
	for _, tc := range []struct {
		name string
		got  int
		want int
	}{
		{"nothing said", env.child().HeadingLevel(), 3},
		{"below the title of the page", env.Under(1).child().HeadingLevel(), 2},
		{"below a heading h2", env.Under(2).child().HeadingLevel(), 3},
		{"a view within the view", env.Under(1).child().child().HeadingLevel(), 3},
		{"within it, below its title", env.Under(1).child().Under(2).child().HeadingLevel(), 3},
		{"below h6", env.Under(6).child().HeadingLevel(), 6},
		{"below nothing", env.Under(0).child().HeadingLevel(), 2},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: h%d, want h%d", tc.name, tc.got, tc.want)
		}
	}
	_ = env.Under(1)
	if env.child().HeadingLevel() != 3 {
		t.Error("Under changed the Env it was called on")
	}
}
