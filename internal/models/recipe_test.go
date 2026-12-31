package models

import (
	"slices"
	"testing"
)

func TestTidyTextCollapsesDoubledParens(t *testing.T) {
	cases := []struct{ in, want string }{
		// the real defect: a plugin bracketing an already-bracketed note
		{"7 tbsp white vinegar ((or lemon juice))", "7 tbsp white vinegar (or lemon juice)"},
		{"2 eggs ((room temperature))", "2 eggs (room temperature)"},
		{"salt ((to taste)) and pepper ((optional))", "salt (to taste) and pepper (optional)"},

		// justonecookbook.com: the doubled note has brackets of its own
		{"tofu ((9 oz; or use (momen) tofu))", "tofu (9 oz; or use (momen) tofu)"},

		// genuine nesting and ordinary brackets must survive untouched
		{"2 cups (packed) flour", "2 cups (packed) flour"},
		{"1 cup sugar (see note (below))", "1 cup sugar (see note (below))"},
		{"chicken (about 2 lb)", "chicken (about 2 lb)"},
		{"((a) or (b))", "((a) or (b))"},
		{"no brackets here", "no brackets here"},
		{"unbalanced ((oops)", "unbalanced ((oops)"},

		// escaped entities are resolved before the brackets are inspected
		{"cream &amp; sugar ((optional))", "cream & sugar (optional)"},
	}
	for _, c := range cases {
		if got := tidyText(c.in); got != c.want {
			t.Errorf("tidyText(%q)\n  got  %q\n  want %q", c.in, got, c.want)
		}
	}
}

func TestNormalizeReachesEveryField(t *testing.T) {
	r := &Recipe{
		Name:         "Mozzarella ((easy))",
		Description:  "Ready in 30 min ((really))",
		Ingredients:  []Ingredient{{RawText: "7 tbsp vinegar ((or lemon juice))", Name: "vinegar ((or lemon juice))", Group: "Dairy ((cold))"}},
		Instructions: []Instruction{{Text: "Heat milk ((to 115F))"}},
	}
	r.Normalize()
	for label, got := range map[string]string{
		"name":        r.Name,
		"description": r.Description,
		"raw text":    r.Ingredients[0].RawText,
		"ing name":    r.Ingredients[0].Name,
		"group":       r.Ingredients[0].Group,
		"instruction": r.Instructions[0].Text,
	} {
		if containsDoubled(got) {
			t.Errorf("%s still doubled: %q", label, got)
		}
	}
}

func containsDoubled(s string) bool { return doubledParens.MatchString(s) }

func TestNormalizeSplitsNumberedSteps(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		// halfbakedharvest.com: the whole method in one step, line breaks lost
		{
			"1. Combine all the spices. 2. Preheat the oven to 350° F. Line a 9×5 inch pan with parchment paper.3. Add 1 tablespoon chai spice. Bake for 60-70 minutes.4. Slice.",
			[]string{
				"Combine all the spices.",
				"Preheat the oven to 350° F. Line a 9×5 inch pan with parchment paper.",
				"Add 1 tablespoon chai spice. Bake for 60-70 minutes.",
				"Slice.",
			},
		},
		{"1) Mix\n2) Bake", []string{"Mix", "Bake"}},

		{"1. Mix. 2. (Optional) Chill. 3. 10 minutes later, shape. 4. Bake.", []string{"Mix.", "(Optional) Chill.", "10 minutes later, shape.", "Bake."}},
		{"1. Start at 4:30. 2. Bake.", []string{"Start at 4:30.", "Bake."}},

		{"1. Mix. 2. Choose: 1) red; 2) green; 3) blue. 3. Bake.", []string{"Mix.", "Choose: 1) red; 2) green; 3) blue.", "Bake."}},
		{"1. Mix. 2. Follow the pack: 4) is best.", []string{"Mix.", "Follow the pack: 4) is best."}},
		{"1.\u00a0Mix. 2.\u00a0Bake.", []string{"Mix.", "Bake."}},

		// a count that skips a step is not trusted
		{"1. Mix. 2. Knead. 4. Bake.", []string{"1. Mix. 2. Knead. 4. Bake."}},

		// ordinary steps must survive untouched
		{"Add 1.5 cups flour. 2. Stir.", []string{"Add 1.5 cups flour. 2. Stir."}},
		{"1. Mix for 2. Then rest.", []string{"1. Mix for 2. Then rest."}},
		{"1. Mix. 3. Bake.", []string{"1. Mix. 3. Bake."}},
		{"2. Preheat the oven.", []string{"2. Preheat the oven."}},
		{"Use 2 bowls. 1. Mix. 2. Bake.", []string{"Use 2 bowls. 1. Mix. 2. Bake."}},
	}
	for _, c := range cases {
		r := &Recipe{Instructions: []Instruction{{Text: c.in}}}
		r.Normalize()
		var got []string
		for _, step := range r.Instructions {
			got = append(got, step.Text)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("Normalize(%q)\n  got  %q\n  want %q", c.in, got, c.want)
		}
	}
}

func TestYieldLabel(t *testing.T) {
	for in, want := range map[string]string{
		"6":                   "Serves 6",
		"4-6":                 "Serves 4-6",
		"4 to 6":              "Serves 4 to 6",
		"1 loaf (8 servings)": "1 loaf (8 servings)",
		"4 à 6":               "Serves 4 à 6",
		"24 cookies":          "24 cookies",
		"4 personnes":         "4 personnes",
		"":                    "",
	} {
		if got := (&Recipe{Yield: in}).YieldLabel(); got != want {
			t.Errorf("YieldLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeCleansSpacingAndYield(t *testing.T) {
	r := &Recipe{
		Yield:        "Servings:8 to 10",                             // smittenkitchen.com
		Ingredients:  []Ingredient{{RawText: "2   cups    flour"}},   // food.com
		Instructions: []Instruction{{Text: "Slice. \r\n\r\nPress."}}, // marmiton.org
	}
	r.Normalize()
	if got := r.YieldLabel(); got != "Serves 8 to 10" {
		t.Errorf("yield = %q", got)
	}
	if got := r.Ingredients[0].RawText; got != "2 cups flour" {
		t.Errorf("ingredient = %q", got)
	}
	if got := r.Instructions[0].Text; got != "Slice. Press." {
		t.Errorf("step = %q", got)
	}
}

func TestTypedDashes(t *testing.T) {
	for in, want := range map[string]string{
		"Bake 20--25 minutes": "Bake 20-25 minutes",
		"Mix -- gently":       "Mix — gently",
		"all-purpose flour":   "all-purpose flour",
	} {
		if got := tidyText(in); got != want {
			t.Errorf("tidyText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeDropsTypedNumbersAndBlanks(t *testing.T) {
	cases := []struct{ in, want []string }{
		{[]string{"1.Lave a couve.", "2.Leve ao lume.", "Sirva."}, []string{"Lave a couve.", "Leve ao lume.", "Sirva."}}, // teleculinaria.pt
		{[]string{"1. Mix.", "2. 10 min rest."}, []string{"Mix.", "10 min rest."}},
		{[]string{"1. Mix.", "Bake."}, []string{"1. Mix.", "Bake."}},
		{[]string{"Mix.", "2. Bake."}, []string{"Mix.", "2. Bake."}},
		{[]string{"1.5 cups go in.", "2.5 cups stay out."}, []string{"1.5 cups go in.", "2.5 cups stay out."}},
	}
	for _, c := range cases {
		r := &Recipe{Ingredients: []Ingredient{{RawText: "egg"}, {RawText: " "}}}
		for _, text := range c.in {
			r.Instructions = append(r.Instructions, Instruction{Text: text})
		}
		r.Normalize()
		var got []string
		for _, step := range r.Instructions {
			got = append(got, step.Text)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("got %q, want %q", got, c.want)
		}
		if len(r.Ingredients) != 1 {
			t.Errorf("blank ingredient kept: %v", r.Ingredients)
		}
	}
}
