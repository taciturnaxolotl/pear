package generic

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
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
	recipe, ok := Extract(parse(t, testHTML))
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
		{
			site:        "tip between steps",
			html:        `<h1>x</h1><div class="ingredients"><h4>Notes</h4><p>Weigh it.</p><h4>Dough</h4><ul><li>flour</li><li>egg</li></ul></div><div class="directions"><p>Mix.</p><h4>Tip</h4><p>Use cold water.</p><h4>Baking</h4><p>Bake.</p></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "headings wrapped in divs",
			html:        `<h1>x</h1><div><h2>Ingredients</h2></div><ul><li>flour</li><li>egg</li></ul><div><h2>Method</h2></div><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "method ranked below ingredients",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h3>Method</h3><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "method inside a sibling div",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><div><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "comments and footer after the method",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol><section><h2>Comments</h2><p>Great, Bob!</p></section><footer><p>© Bob</p></footer>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "prose section before the recipe card",
			html:        `<h1>x</h1><h2>Ingredients</h2><p>Good flour matters.</p><h2>Why</h2><p>Because.</p><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "subheadings inside a section",
			html:        `<h1>x</h1><h2>Ingredients</h2><h3>Dough</h3><ul><li>flour</li></ul><h3>Wash</h3><ul><li>egg</li></ul><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "class for ingredients, heading for method",
			html:        `<h1>x</h1><div class="ingredients"><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul></div><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "definition list with details",
			html:        `<h1>x</h1><dl class="ingredients"><dt>Flour</dt><dd>500 g</dd></dl><dl class="instructions"><dt>Step 1</dt><dd><p>Mix.</p></dd></dl>`,
			name:        "x",
			ingredients: []string{"Flour 500 g"},
			steps:       []string{"Mix."},
		},
		{
			site:        "lines split by br",
			html:        `<h1>x</h1><div class="ingredients"><p>flour<br>egg</p></div><div class="directions"><ol><li><p>Mix.</p></li><li><b>Bake</b><br>until done.</li></ol></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake until done."},
		},
		{
			site:        "h1 names the blog",
			html:        `<meta property="og:title" content="Pancakes"><h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "Pancakes",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "grimgrains.com: metadata names the whole site",
			html:        `<meta property="og:title" content="Grimgrains"><meta property="og:url" content="http://grimgrains.com/"><h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "two recipes on one page",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><p>Mix.</p><p>Bake.</p><h2>Ingredients</h2><ul><li>apple</li><li>pear</li></ul><h2>Method</h2><ol><li>Stew.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "method split by its own subheadings",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><h3>Preparation</h3><p>Mix.</p><h3>Cooking</h3><p>Bake.</p>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "steps heading under a method list",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li>Mix.</li></ol><h3>Steps</h3><ol><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "preparation note inside the ingredients",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h3>Preparation</h3><p>Sift.</p><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "classes on the details of a definition list",
			html:        `<h1>x</h1><dl><dt>Ingredients</dt><dd class="ingredients"><ul><li>flour</li><li>egg</li></ul></dd><dt>Method</dt><dd class="directions"><ol><li>Mix.</li><li>Bake.</li></ol></dd></dl>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "details with no term",
			html:        `<h1>x</h1><dl class="ingredients"><dd><p>flour</p></dd><dd><p>egg</p></dd></dl><footer class="directions"><ol><li>Mix.</li><li>Bake.</li></ol></footer>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "notes ranked above the method",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li><li>egg</li></ul></div><div class="directions"><h2>Notes</h2><p>Hi.</p><h3>Method</h3><ol><li>Mix.</li><li>Bake.</li></ol></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "notes with no heading after them",
			html:        `<h1>x</h1><div class="ingredients"><h4>Notes</h4><p>Weigh it.</p><ul><li>flour</li><li>egg</li></ul></div><div class="directions"><ol><li>Mix.</li><li>Bake.</li></ol></div>`,
			name:        "x",
			ingredients: []string{"Weigh it.", "flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "sections inside list items",
			html:        `<h1>x</h1><ul><li><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul></li><li><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol></li></ul>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "numbered lines split by br",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><p>1. Mix.<br><br>2. Bake.</p>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "comments that look like tags",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><!--h2--><li>flour</li><!--dt--><li>egg<!--br--></li></ul><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "class for ingredients, bare method heading",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li><li>egg</li></ul></div><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "step titles inside items",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li><li>egg</li></ul></div><div class="directions"><ol><li><h3>Step 1</h3><p>Mix.</p></li></ol></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Step 1 Mix."},
		},
		{
			site:        "post url with a query",
			html:        `<meta property="og:title" content="Pancakes"><meta property="og:url" content="https://b.com/?p=12"><h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "Pancakes",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "bonappetit.com: several headed steps in one list item",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Preparation</h2><ol><li><h3>Crust</h3><h4>Step 1</h4><p>Mix.</p><h4>Step 2</h4><p>Bake.</p></li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "heading beside loose text in a list item",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li><h4>Mix</h4>Combine all.</li><li><h4>Bake</h4><span>Until done.</span></li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix Combine all.", "Bake Until done."},
		},
		{
			site:        "jamieoliver.com: unheaded links after the method",
			html:        `<h1>x</h1><div><div><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul></div><div><h2>Method</h2><div><ol><li>Mix.</li><li>Bake.</li></ol></div></div></div><div><p>Recipes you may like</p><ul><li>Stew</li></ul></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "method continued under a subheading elsewhere",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><div><h2>Method</h2><ol><li>Mix.</li></ol></div><div><h3>Topping</h3><ol><li>Bake.</li></ol></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "intro beside the heading, list outside it",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><div><h2>Method</h2><p>Mix.</p></div><ol><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "title with a site suffix",
			html:        `<meta property="og:title" content="Coq au vin | Some Site"><h1>Coq au vin</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "Coq au vin",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "items that are only headings",
			html:        `<h1>x</h1><div class="ingredients"><ul><li><h4>flour</h4><p>500 g</p></li><li><h4>egg</h4><p>2</p></li></ul></div><div class="directions"><ol><li><h4>Mix.</h4></li><li><h4>Bake.</h4></li></ol></div>`,
			name:        "x",
			ingredients: []string{"flour 500 g", "egg 2"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "items headed as high as their section",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li><h2>Dough</h2><p>Mix.</p></li><li><h2>Oven</h2><p>Bake.</p></li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Dough Mix.", "Oven Bake."},
		},
		{
			site:        "step titled like a section",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li><h4>Preparation</h4>Mix.</li><li><h4>Baking</h4>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Preparation Mix.", "Baking Bake."},
		},
		{
			site:        "boxed tip between steps",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li></ul><div><h4>Note</h4><p>Weigh it.</p></div><ul><li>egg</li></ul></div><div class="directions"><p>Mix.</p><div><h4>Tip</h4><p>Cold.</p></div><p>Bake.</p></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "list after a prose method",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><p>Mix.</p><p>Bake.</p><h2>Steps</h2><ul><li>photo</li></ul>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "preparation list above a prose method",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h3>Preparation</h3><ul><li>Sift.</li></ul><h2>Method</h2><p>Mix.</p><p>Bake.</p>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "numbered br lines with an intro",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><p>Easy!<br>1.Mix.<br>2.Bake.</p>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Easy!", "Mix.", "Bake."},
		},
		{
			site:        "title that only starts like the h1",
			html:        `<meta property="og:title" content="Pancakes with Lemon"><h1>Pancakes</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "Pancakes with Lemon",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "boxed tip with loose text",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li><li>egg</li></ul></div><div class="directions"><ol><li>Mix.</li></ol><div><h4>Tip</h4>Cold.</div><ol><li>Bake.</li></ol></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "boxed tip with a wrapped heading",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li><li>egg</li></ul></div><div class="directions"><p>Mix.</p><div><div><h4>Tip</h4></div><p>Cold.</p></div><p>Bake.</p></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "preparation step with a nested list",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li><li>egg</li></ul></div><ol class="directions"><li><h4>Preparation</h4>Mix.<ul><li>gently</li></ul></li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Preparation Mix.", "gently", "Bake."},
		},
		{
			site:        "higher preparation heading after the recipe",
			html:        `<h1>x</h1><h3>Ingredients</h3><ul><li>flour</li><li>egg</li></ul><h3>Method</h3><p>Mix.</p><p>Bake.</p><h2>Preparation</h2><p>Chill ahead.</p>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "layout list with labels and styles",
			html:        `<h1>x</h1><ul><li><div>Serves 4</div><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul></li><li><style>p{}</style><span>20 min</span><h2>Method</h2><ol><li>Mix.</li><li>Bake.</li></ol></li></ul>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "layout list with loose steps",
			html:        `<h1>x</h1><ul><li><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul></li><li><h2>Method</h2>Mix <b>well</b>.<div>Bake.</div></li></ul>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix well.", "Bake."},
		},
		{
			site:        "preparation section after a lower method",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h3>Method</h3><ol><li>Mix.</li><li>Bake.</li></ol><h2>Preparation</h2><p>Chill.</p>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "boxed tip with only a picture",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li><li>egg</li></ul></div><div class="directions"><p>Mix.</p><div><h4>Tip</h4><img src="a.jpg"></div><p>Bake.</p></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "method subheading inside preparation",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Preparation</h2><p>Mix.</p><h3>Method</h3><ol><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "label beside a wrapped heading",
			html:        `<h1>x</h1><ul><li><div><h2>Ingredients</h2><span>Serves 4</span></div><ul><li>flour</li><li>egg</li></ul></li><li><div><h2>Method</h2><span>20</span> <b>min</b></div><ol><li>Mix.</li><li>Bake.</li></ol></li></ul>`,
			name:        "x",
			ingredients: []string{"Serves 4", "flour", "egg"},
			steps:       []string{"20 min", "Mix.", "Bake."},
		},
		{
			site:        "layout list inside a layout list",
			html:        `<h1>x</h1><ul><li><ul><li><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul></li><li><h2>Method</h2><span>Mix</span> <b>well.</b><ol><li>Bake.</li></ol></li></ul></li></ul>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix well.", "Bake."},
		},
		{
			site:        "en.wikibooks.org: procedure heading with an edit link",
			html:        `<h1>x</h1><div><h2>Ingredients</h2><span>[<a>edit</a>]</span></div><ul><li>flour</li><li>egg</li></ul><div><h2>Procedure</h2><span>[<a>edit</a>]</span></div><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "raspo18.neocities.org: paragraphs as headings",
			html:        `<h1>x</h1><p>Ingredients</p><h5>Main</h5><ul><li>flour</li></ul><h5>Sauce</h5><ul><li>egg</li></ul><p>Directions:</p><ol><li>Mix.</li><li>Bake.</li></ol><h4>Source: Bob</h4><p>Hi.</p>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "paragraph headings inside classes",
			html:        `<h1>x</h1><div class="ingredients"><p>Ingredients</p><ul><li>flour</li><li>egg</li></ul></div><div class="directions"><p>Method:</p><ol><li>Mix.</li><li>Bake.</li></ol></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "raspo18.neocities.org: name only in the title tag",
			html:        `<title>Stir Fry</title><h2>Stir Fry</h2><p>Ingredients</p><ul><li>flour</li><li>egg</li></ul><p>Directions:</p><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "Stir Fry",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "bamamillennial.neocities.org: unclosed item before a subheading",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><h3>Broth</h3><li>flour<h3>Soup</h3><li>egg<p><h3>Top</h3></p></ul><h2>Procedure</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "valdyas.org: process heading",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li><li>egg</li></ul></div><p>Use a large bowl.</p><div><h3>process</h3><h4>Stage 1</h4><p>Mix.</p><h4>Stage 2</h4><p>Bake.</p></div>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "closed items that end in a heading",
			html:        `<h1>x</h1><div class="ingredients"><ul><li><span>2 cups</span> <h4>flour</h4></li></ul></div><div class="directions"><ol><li><p>Step 1</p><h4>Mix.</h4></li></ol></div>`,
			name:        "x",
			ingredients: []string{"2 cups flour"},
			steps:       []string{"Step 1 Mix."},
		},
		{
			site:        "prose process section before the method",
			html:        `<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Process</h2><p>I tested ten.</p><h2>Instructions</h2><ol><li>Mix.</li><li>Bake.</li></ol>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "typed title under a low heading",
			html:        `<h1>x</h1><h4>Ingredients</h4><ul><li>flour</li><li>egg</li></ul><h4>Method</h4><p>Mix.</p><p>Preparation</p><p>Bake.</p>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "typed method title under a low preparation heading",
			html:        `<h1>x</h1><h4>Ingredients</h4><ul><li>flour</li><li>egg</li></ul><h4>Preparation</h4><p>Mix.</p><p>Method</p><p>Bake.</p>`,
			name:        "x",
			ingredients: []string{"flour", "egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "items ending in a heading below a subheading",
			html:        `<h1>x</h1><ul class="ingredients"><h3>Dough</h3><li><span>2 cups</span> <h4>flour</h4></li><li><span>1</span> <h4>egg</h4></li></ul><div class="directions"><ol><li>Mix.</li><li>Bake.</li></ol></div>`,
			name:        "x",
			ingredients: []string{"2 cups flour", "1 egg"},
			steps:       []string{"Mix.", "Bake."},
		},
		{
			site:        "item directly inside an item",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li></ul></div><div class="directions"><li>Mix.<blockquote><li>Bake.</li></blockquote>Rest.</li></div>`,
			name:        "x",
			ingredients: []string{"flour"},
			steps:       []string{"Mix. Rest.", "Bake."},
		},
		{
			site:        "item inside a definition term",
			html:        `<h1>x</h1><div class="ingredients"><ul><li>flour</li></ul></div><div class="directions"><dl><dt><li>Mix.</li></dt></dl></div>`,
			name:        "x",
			ingredients: []string{"flour"},
			steps:       []string{"Mix."},
		},
	}
	for _, c := range cases {
		r, ok := Extract(parse(t, c.html))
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
		`<h1>Shampoo</h1><h2>Directions</h2><p>Lather, rinse, repeat.</p><h2>Ingredients</h2><p>Water, sodium laureth sulfate.</p>`,
		`<title>Tax form</title><div class="instructions"><p>Fill it in.</p></div>`,
		`<h1>About salt</h1><h2>Ingredients</h2><ul><li>Salt</li></ul>`,
	} {
		if r, ok := Extract(parse(t, page)); ok {
			t.Errorf("found recipe %q in %s", r.Name, page)
		}
	}
}

// Reading each level twice would double the work per level and never finish here.
func TestDeeplyNestedLists(t *testing.T) {
	const depth = 100
	page := `<h1>x</h1><div class="ingredients">` + strings.Repeat("<ul><li>flour", depth) + `</div>`
	r, ok := Extract(parse(t, page))
	if !ok || len(r.Ingredients) != depth {
		t.Fatalf("ok=%v, want %d ingredients", ok, depth)
	}
}

func parse(t *testing.T, page string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}
