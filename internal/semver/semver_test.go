package semver

import "testing"

func TestAVersionIsReadAsSemanticVersioningWritesIt(t *testing.T) {
	for _, written := range []string{
		"1.2.0", "0.0.1", "10.20.30", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-0.3.7",
		"1.0.0-x.7.z.92", "1.0.0+20130313144700", "1.0.0-beta+exp.sha.5114f85",
	} {
		version, err := Parse(written)
		if err != nil {
			t.Errorf("%s: %v", written, err)
			continue
		}
		if version.String() != written {
			t.Errorf("%s comes back as %s", written, version)
		}
	}
	for _, wrong := range []string{
		"", "1", "1.2", "1.2.3.4", "01.2.3", "1.02.3", "v1.2.3", "1.2.3-", "1.2.3-01",
		"1.2.3-a..b", "1.2.3+", "1.2.3-ä", "a.b.c", "1.2.-3",
	} {
		if _, err := Parse(wrong); err == nil {
			t.Errorf("%q was taken", wrong)
		}
	}
}

func TestVersionsAreOrderedAsSemanticVersioningOrdersThem(t *testing.T) {
	// The example of semver.org, item 11, in its order.
	ordered := []string{
		"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2",
		"1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1", "1.1.0", "2.0.0", "10.0.0",
	}
	for i := range ordered {
		for j := range ordered {
			version, _ := Parse(ordered[i])
			other, _ := Parse(ordered[j])
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := version.Compare(other); got != want {
				t.Errorf("%s against %s: %d, want %d", version, other, got, want)
			}
		}
	}
	a, _ := Parse("1.0.0+a")
	b, _ := Parse("1.0.0+b")
	if a.Compare(b) != 0 {
		t.Error("build metadata must not count")
	}
}

func TestARangeHoldsTheVersionsThatMeetAllItsConditions(t *testing.T) {
	for text, want := range map[string]map[string]bool{
		">=1.4":       {"1.3.9": false, "1.4.0": true, "1.4.0-rc.1": false, "2.0.0": true},
		">=1.4, <2":   {"1.4.2": true, "2.0.0": false, "1.9.9": true, "2.0.0-alpha": true},
		"1.2.3":       {"1.2.3": true, "1.2.4": false},
		"=1.2":        {"1.2.0": true, "1.2.1": false},
		">1, <=1.5.0": {"1.0.0": false, "1.0.1": true, "1.5.0": true, "1.5.1": false},
	} {
		parsed, err := ParseRange(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		if parsed.String() != text {
			t.Errorf("%s comes back as %s", text, parsed)
		}
		for version, in := range want {
			v, err := Parse(version)
			if err != nil {
				t.Fatal(err)
			}
			if parsed.Contains(v) != in {
				t.Errorf("%s contains %s: want %v", text, version, in)
			}
		}
	}
	for _, text := range []string{"", ">=", ">=1.4,", "~1.4", ">= 1.x", "1.2.3.4", ">=01.4"} {
		if _, err := ParseRange(text); err == nil {
			t.Errorf("%q was taken", text)
		}
	}
}
