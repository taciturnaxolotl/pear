package schema

import "testing"

func TestYieldPrefersDescriptiveEntry(t *testing.T) {
	for in, want := range map[string]string{
		`["1", "1 loaf (8 servings)"]`: "1 loaf (8 servings)",
		`["6", "6 servings"]`:          "6",
		`[4]`:                          "4",
		`"2 servings"`:                 "2",
		`"4 serving(s)"`:               "4", // delish.com
		`8`:                            "8",
		`[]`:                           "",
	} {
		r := parseJSONLD(`{"@type":"Recipe","name":"x","recipeYield":` + in + `}`)
		if r == nil {
			t.Fatalf("recipeYield %s: no recipe parsed", in)
		}
		if r.Yield != want {
			t.Errorf("recipeYield %s = %q, want %q", in, r.Yield, want)
		}
	}
}
