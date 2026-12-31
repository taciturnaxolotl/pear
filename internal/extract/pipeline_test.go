package extract

import (
	"net/http"
	"strings"
	"testing"

	"tangled.org/dunkirk.sh/pear/internal/extract/generic"
	"tangled.org/dunkirk.sh/pear/internal/extract/schema"

	"golang.org/x/net/html"
)

func TestPipelineNutritionStripped(t *testing.T) {
	const page = `<!DOCTYPE html>
<html><head>
<script type="application/ld+json">
{"@context":"https://schema.org","@graph":[{"@type":"Article","headline":"Test"},{"@type":"WebPage","name":"Test"}]}
</script>
<script type="application/ld+json">
{
  "@context": "http://schema.org",
  "@type": "Recipe",
  "name": "Creamy Ginger Green Smoothie",
  "description": "A creamy smoothie",
  "recipeIngredient": ["2 handfuls organic spinach","1 cup filtered water"],
  "recipeInstructions": []
}
</script>
</head><body>
<h1 class="recipe-title">Creamy Ginger Green Smoothie</h1>
<div class="ingredients">
<p>2 handfuls organic spinach</p>
<p>1 cup filtered water</p>
</div>
<div class="directions">
<div class="instructions">
<p>Add all ingredients to a blender and blend until creamy.</p>
<p>Enjoy!</p>
</div>
</div>
</body></html>`

	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}

	recipe, ok := schema.Extract(doc)
	if !ok {
		t.Fatal("JSON-LD extractor should have found the recipe")
	}
	if len(recipe.Instructions) != 0 {
		t.Errorf("expected no instructions from JSON-LD, got %d", len(recipe.Instructions))
	}
	t.Logf("JSON-LD: Name=%q Instructions=%d Ingredients=%d", recipe.Name, len(recipe.Instructions), len(recipe.Ingredients))

	recipe2, ok2 := generic.Extract(doc)
	if !ok2 {
		t.Fatal("generic extractor should have found the recipe")
	}
	if len(recipe2.Instructions) == 0 {
		t.Error("generic extractor should have found instructions")
	}
	if len(recipe2.Ingredients) == 0 {
		t.Error("generic extractor should have found ingredients")
	}
	t.Logf("Generic: Name=%q Instructions=%d Ingredients=%d", recipe2.Name, len(recipe2.Instructions), len(recipe2.Ingredients))
}

// Each page holds the same recipe in several formats, named after the format.
func TestExtractorOrderAndFallback(t *testing.T) {
	const (
		jsonld      = `<script type="application/ld+json">{"@type":"Recipe","name":"jsonld","recipeIngredient":["egg"],"recipeInstructions":["Mix."]}</script>`
		jsonldBare  = `<script type="application/ld+json">{"@type":"Recipe","name":"jsonld","recipeIngredient":["egg"]}</script>`
		hrecipe     = `<div class="h-recipe"><p class="p-name">hrecipe</p><p class="p-ingredient">egg</p><div class="e-instructions"><p>Mix.</p></div></div>`
		microdata   = `<div itemscope itemtype="https://schema.org/Recipe"><p itemprop="name">microdata</p><p itemprop="recipeIngredient">egg</p><p itemprop="recipeInstructions">Mix.</p></div>`
		hrecipeBare = `<div class="h-recipe"><p class="p-name">hrecipe</p><p class="p-ingredient">egg</p></div>`
		plain       = `<p class="recipe-name">generic</p><div class="ingredients"><p>egg</p></div><div class="directions"><p>Mix.</p></div>`
	)
	for page, want := range map[string]string{
		plain + hrecipe + jsonld:     "jsonld",
		plain + microdata + jsonld:   "jsonld",
		plain + hrecipe + microdata:  "microdata",
		plain + hrecipe:              "hrecipe",
		plain + jsonldBare:           "generic", // has the steps
		hrecipeBare + jsonldBare:     "jsonld",  // no steps anywhere, so the first wins
		plain + hrecipe + jsonldBare: "hrecipe",
	} {
		url := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(page)) })
		res := (&Pipeline{client: http.DefaultClient}).Extract(t.Context(), url)
		if res.Error != nil || res.Recipe.Name != want {
			t.Errorf("got %+v, want %q from %s", res, want, page)
		}
	}

	tooDeep := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("<div>", 1000)))
	})
	if res := (&Pipeline{client: http.DefaultClient}).Extract(t.Context(), tooDeep); res.Error == nil || !strings.Contains(res.Error.Error(), "reading page") {
		t.Errorf("unreadable page: got %+v", res)
	}
}
