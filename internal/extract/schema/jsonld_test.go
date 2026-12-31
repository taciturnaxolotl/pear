package schema

import "testing"

func TestYieldPrefersDescriptiveEntry(t *testing.T) {
	for in, want := range map[string]string{
		`["1", "1 loaf (8 servings)"]`:  "1 loaf (8 servings)",
		`["6", "6 servings"]`:           "6",
		`[4]`:                           "4",
		`"2 servings"`:                  "2",
		`"4 serving(s)"`:                "4", // delish.com
		`8`:                             "8",
		`["12 cookies", "12 servings"]`: "12 cookies",
		`["1 loaf", "8 servings"]`:      "1 loaf",
		`["6", "6 to 8"]`:               "6 to 8", // loveandlemons.com
		`["4", null]`:                   "4",
		`["4", {"@type": "QuantitativeValue", "value": 4}]`: "4",
		`null`: "",
		`[]`:   "",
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
