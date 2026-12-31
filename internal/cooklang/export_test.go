package cooklang

import (
	"fmt"
	"strings"
	"testing"

	"tangled.org/dunkirk.sh/pear/internal/models"
)

func TestExportFormatsTimes(t *testing.T) {
	out := Export(&models.Recipe{PrepTime: "P0Y0M0DT1H15M0.000S", CookTime: "PT0S"})
	if !strings.Contains(out, "prepTime: 1h 15m\n") {
		t.Errorf("prep time not readable:\n%s", out)
	}
	if strings.Contains(out, "cookTime") {
		t.Errorf("zero cook time should be left out:\n%s", out)
	}
}

func TestTypedDashesDoNotHideText(t *testing.T) {
	for _, text := range []string{"Mix the dough.\n-- see notes\nBake it.", "Mix -- gently -- then Bake it."} {
		r := &models.Recipe{Instructions: []models.Instruction{{Text: text}}}
		r.Normalize()
		if out := RenderStepHTML(NewIndex(r).Annotate(r.Instructions[0].Text)); !strings.Contains(out, "Bake it.") {
			t.Errorf("%q rendered as %q", text, out)
		}
	}
}

func TestAnnotatesOverlappingIngredients(t *testing.T) {
	ing := func(quantity, unit, name string) models.Ingredient {
		return models.Ingredient{Quantity: quantity, Unit: unit, Name: name}
	}
	butters := []models.Ingredient{ing("2", "tbsp", "butter"), ing("1", "cup", "unsalted butter")}
	cases := []struct {
		text        string
		ingredients []models.Ingredient
		want        string
	}{
		{"Melt unsalted butter, then add butter.", butters, "Melt @unsalted butter{1%cup}, then add @butter{2%tbsp}."},
		{"Melt unsalted butter.", butters, "Melt @unsalted butter{1%cup}."},
		{"Add butter to buttery dough.", butters, "Add @butter{2%tbsp} to buttery dough."},
		{"Stir in cinnamon.", []models.Ingredient{ing("1", "tsp", "ground cinnamon")}, "Stir in @ground cinnamon{1%tsp}."},
		{"Add \xff\xfe oil.", []models.Ingredient{ing("1", "tbsp", "oil")}, "Add \uFFFD @oil{1%tbsp}."},
		{"İİİ add un.", []models.Ingredient{ing("1", "cup", "un")}, "İİİ add @un{1%cup}."},
	}
	for _, c := range cases {
		r := &models.Recipe{Ingredients: c.ingredients, Instructions: []models.Instruction{{Text: c.text}}}
		if got, _ := NewIndex(r).annotate(c.text); got != c.want {
			t.Errorf("annotate(%q)\n  got  %q\n  want %q", c.text, got, c.want)
		}
	}
}

func TestRepeatedTimersAreAllClickable(t *testing.T) {
	out := RenderStepHTML(NewIndex(&models.Recipe{}).Annotate("Fry 5 minutes, flip, fry 5 minutes."))
	if n := strings.Count(out, `class="tmr"`); n != 2 {
		t.Errorf("%d timers in %s", n, out)
	}
}

func TestHugeRecipesSkipIngredientSearch(t *testing.T) {
	r := &models.Recipe{}
	for i := range 20000 {
		r.Ingredients = append(r.Ingredients, models.Ingredient{Name: fmt.Sprintf("w%d", i)})
		r.Instructions = append(r.Instructions, models.Instruction{Text: fmt.Sprintf("Mix w%d.", i)})
	}
	if got := NewIndex(r).Annotate("Mix w1."); got != "Mix w1." {
		t.Errorf("searched 20,000 ingredients in 20,000 steps: %q", got)
	}
}

func TestHighlightsLandOnTheRightWords(t *testing.T) {
	r := &models.Recipe{Ingredients: []models.Ingredient{{Quantity: "2", Unit: "tbsp", Name: "butter"}}}
	for text, want := range map[string]string{
		"Work buttery dough, then add butter.": `Work buttery dough, then add <span class="ing">2 tbsp butter</span>.`,
		"Add nut-butter.":                      `Add nut-<span class="ing">2 tbsp butter</span>.`,
		"Bake 10-15 minutes, rest 5 minutes, then 5 minutes.": `Bake <span class="tmr" data-seconds="900">10-15 minutes</span>, ` +
			`rest <span class="tmr" data-seconds="300">5 minutes</span>, then <span class="tmr" data-seconds="300">5 minutes</span>.`,
	} {
		if got := RenderStepHTML(NewIndex(r).Annotate(text)); got != want {
			t.Errorf("%q\n  got  %s\n  want %s", text, got, want)
		}
	}
}

// "b@a" is an ingredient to the parser but never a whole word, so each one is a miss.
func TestStepsFullOfMissesGiveUp(t *testing.T) {
	const real = " Add @oil{1%tbsp}."
	if out := RenderStepHTML(strings.Repeat("b@a ", maxMisses-1) + real); !strings.Contains(out, "1 tbsp oil") {
		t.Errorf("gave up too early: %s", out)
	}
	if out := RenderStepHTML(strings.Repeat("b@a ", maxMisses) + real); strings.Contains(out, "1 tbsp oil") {
		t.Errorf("kept searching after %d misses", maxMisses)
	}
}

func TestSignsInTheTextSurvive(t *testing.T) {
	r := &models.Recipe{Ingredients: []models.Ingredient{
		{Quantity: "200", Unit: "g", Name: "flour"},
		{Quantity: "1", Name: "#10 can tomatoes"},
		{Quantity: "50%", Unit: "cup", Name: "cream {35%}"},
	}}
	for text, want := range map[string]string{
		"Add ~200 g flour.":            `Add ~200 g <span class="ing">200 g flour</span>.`,
		"Heat to ~180C, then rest.":    `Heat to ~180C, then rest.`,
		"Bake ~10 minutes.":            `Bake ~<span class="tmr" data-seconds="600">10 minutes</span>.`,
		"Use a #10 can.":               `Use a #10 can.`,
		"Open the #10 can tomatoes.":   `Open the <span class="ing">1 #10 can tomatoes</span>.`,
		"Pour in cream {35%}.":         `Pour in <span class="ing">50% cup cream {35%}</span>.`,
		"Tag me @bob or bob@x.com.":    `Tag me @bob or bob@x.com.`,
		"Mix [- slowly -] and {stir}.": `Mix [- slowly -] and {stir}.`,
	} {
		r.Instructions = []models.Instruction{{Text: text}}
		if got := RenderStepHTML(NewIndex(r).Annotate(text)); got != want {
			t.Errorf("page, %q\n  got  %s\n  want %s", text, got, want)
		}
		if strings.ContainsAny(Export(r)+string(HighlightExport(r)), signsHidden) {
			t.Errorf(".cook, %q leaked a stand-in character", text)
		}
	}

	r = &models.Recipe{Instructions: []models.Instruction{{Text: "Add ~200 g flour from a #10 can."}}}
	for view, out := range map[string]string{"file": Export(r), "view": string(HighlightExport(r))} {
		if !strings.Contains(out, "Add ~200 g flour from a #10 can.") {
			t.Errorf(".cook %s changed the text: %s", view, out)
		}
	}
	if got := RenderStepHTML(AnnotateTimersOnly("Cuire ~10 minutes à ~180C.", "fr")); got != `Cuire ~<span class="tmr" data-seconds="600">10 minutes</span> à ~180C.` {
		t.Errorf("french: %s", got)
	}
}
