package generic

import (
	"slices"
	"testing"
)

const testHTML = `
<html><body>
<img itemprop="image" src="https://example.com/photo.jpg" alt="Smoothie"/>
<main class="recipe-content">
<h1 class="recipe-title">Creamy Ginger Green Smoothie</h1>
<h4 class="serves">Serves 1</h4>
<div class="ingredients">
<h3>Ingredients:</h3>
<p>2 handfuls organic <a href="/spinach/">spinach</a></p>
<p>1 cup filtered water</p>
<p>1/2 avocado</p>
<p>1 medium banana</p>
</div>
<div class="directions">
<h3>Directions:</h3>
<div class="instructions">
<p>Simply add all ingredients in a high-speed blender and blend until thick and creamy.</p>
<p>You may add ice if you'd like to chill further.</p>
<p>Enjoy!</p>
</div>
</div>
</main>
</body></html>
`

func TestNutritionStripped(t *testing.T) {
	recipe, ok := Extract(testHTML)
	if !ok {
		t.Fatal("Extract returned false")
	}
	t.Logf("Name: %q", recipe.Name)
	t.Logf("Yield: %q", recipe.Yield)
	t.Logf("ImageURL: %q", recipe.ImageURL)
	t.Logf("Ingredients (%d):", len(recipe.Ingredients))
	for i, ing := range recipe.Ingredients {
		t.Logf("  [%d] RawText=%q Name=%q", i, ing.RawText, ing.Name)
	}
	t.Logf("Instructions (%d):", len(recipe.Instructions))
	for i, instr := range recipe.Instructions {
		t.Logf("  [%d] Text=%q", i, instr.Text)
	}

	if len(recipe.Ingredients) == 0 {
		t.Error("expected ingredients, got none")
	}
	if len(recipe.Instructions) == 0 {
		t.Error("expected instructions, got none")
	}
	if recipe.Name != "Creamy Ginger Green Smoothie" {
		t.Errorf("unexpected name: %q", recipe.Name)
	}
}

func TestExtractPageShapes(t *testing.T) {
	cases := []struct {
		site, html         string
		name               string
		ingredients, steps []string
	}{
		{
			site: "based.cooking: headed lists, no recipe markup",
			html: `<h1>Bread</h1><p>Intro.</p><h2>Ingredients</h2>
				<ul><li>2 cups flour</li><li>Spices:<ul><li>1 tsp cinnamon</li></ul></li></ul>
				<h2>Directions</h2><ol><li>Mix.</li><li>Bake.</li></ol>
				<h2>Contributors</h2><ul><li>Someone</li></ul>`,
			name:        "Bread",
			ingredients: []string{"2 cups flour", "Spices:", "1 tsp cinnamon"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site: "grimgrains.com: ingredients in a definition list",
			html: `<h1>okonomiyaki</h1><dl class="ingredients"><dt><a><b>cabbage</b></a><u>500 g</u></dt></dl>
				<ul class="instructions"><li>Mince.</li></ul>`,
			name:        "okonomiyaki",
			ingredients: []string{"cabbage 500 g"},
			steps:       []string{"Mince."},
		},
		{
			site: "nutritionstripped.com: notes inside the instructions",
			html: `<h1>Smoothie</h1><div class="ingredients"><p>1 banana</p></div>
				<div class="directions"><div><p>Blend.</p><h3>Notes:</h3><p>Add protein.</p></div><p>Pin this.</p></div>`,
			name:        "Smoothie",
			ingredients: []string{"1 banana"},
			steps:       []string{"Blend."},
		},
	}
	for _, c := range cases {
		r, ok := Extract(c.html)
		if !ok {
			t.Errorf("%s: no recipe", c.site)
			continue
		}
		var ingredients, steps []string
		for _, ing := range r.Ingredients {
			ingredients = append(ingredients, ing.RawText)
		}
		for _, step := range r.Instructions {
			steps = append(steps, step.Text)
		}
		if r.Name != c.name || !slices.Equal(ingredients, c.ingredients) || !slices.Equal(steps, c.steps) {
			t.Errorf("%s:\n  got  %q %q %q\n  want %q %q %q", c.site, r.Name, ingredients, steps, c.name, c.ingredients, c.steps)
		}
	}
}

func TestIgnoresPagesThatAreNotRecipes(t *testing.T) {
	for _, page := range []string{
		`<h1>Install Go</h1><h2>Instructions</h2><ol><li>Download it.</li></ol>`,
		`<h1>About salt</h1><h2>Ingredients</h2><ul><li>Salt</li></ul>`,
	} {
		if r, ok := Extract(page); ok {
			t.Errorf("found recipe %q in %s", r.Name, page)
		}
	}
}
