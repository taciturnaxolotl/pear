package extract

import (
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

var liveSites = []string{
	"https://www.halfbakedharvest.com/apple-butter-muffin-bread/",
	"https://www.marmiton.org/recettes/recette_gratin-dauphinois-recette-originale_22307.aspx",
	"https://nutritionstripped.com/creamy-ginger-green-smoothie/",
	"https://www.allrecipes.com/recipe/23787/awesome-carrot-muffins/",
	"https://www.seriouseats.com/strawberry-buckle-recipe",
	"https://www.bbcgoodfood.com/recipes/chicken-chorizo-jambalaya",
	"https://www.bonappetit.com/recipe/whole-lemon-bars",
	"https://www.epicurious.com/recipes/food/views/ba-syn-hot-pot-for-one",
	"https://www.foodnetwork.com/recipes/baked-chicken-dinner-recipe-2009459",
	"https://www.simplyrecipes.com/easy-chicken-and-dumplings-recipe-8779796",
	"https://www.kingarthurbaking.com/recipes/pumpkin-milk-bread-recipe",
	"https://www.tasteofhome.com/recipes/chicken-potpie-pastina/",
	"https://www.delish.com/cooking/recipe-ideas/a46330/skillet-sicilian-chicken-recipe/",
	"https://www.food.com/recipe/petes-scratch-pancakes-5170",
	"https://www.thekitchn.com/lasagna-recipe-simple-22956038",
	"https://food52.com/recipes/17877-david-lebovitz-s-chocolate-sorbet",
	"https://www.jamieoliver.com/recipes/chicken/coq-au-vin/",
	"https://smittenkitchen.com/2020/03/ultimate-banana-bread/",
	"https://www.budgetbytes.com/sheet-pan-chicken-thighs/",
	"https://sallysbakingaddiction.com/chewy-fudgy-frosted-brownies/",
	"https://minimalistbaker.com/vegan-gluten-free-morning-glory-muffins/",
	"https://cookieandkate.com/best-lentil-soup-recipe/",
	"https://www.recipetineats.com/honey-garlic-chicken/",
	"https://pinchofyum.com/date-night-rigatoni",
	"https://www.loveandlemons.com/lemon-vinaigrette/",
	"https://thewoksoflife.com/mongolian-beef-recipe/",
	"https://www.justonecookbook.com/sukiyaki/",
	"https://www.gimmesomeoven.com/baked-chicken-breast/",
	"https://damndelicious.net/2020/01/25/homestyle-chicken-noodle-soup/",
	"https://www.skinnytaste.com/one-pot-chicken-tikka-and-rice/",
	"https://www.onceuponachef.com/recipes/beef-stew-with-carrots-potatoes.html",
	"https://www.davidlebovitz.com/chocolate-chocolate-chip-cookies-recipe/",
	"https://www.101cookbooks.com/black-bean-soup/",
	"https://www.chefkoch.de/rezepte/2204031353338061/Apfelkuchen-mit-Streuseln.html",
	"https://ricette.giallozafferano.it/Pasta-e-fagioli.html",
	"https://www.750g.com/gratin-dauphinois-r99820.htm",
	"https://www.cuisineaz.com/recettes/recette-toast-magret-canard-fume-115500.aspx",
	"https://recetasgratis.net/receta-de-galletas-de-mantequilla-caseras-31553.html",
	"https://www.leukerecepten.nl/recepten/perfecte-lasagne-bolognese/",
	"https://www.ica.se/recept/spaghetti-och-kottfarssas-712805/",
	"https://based.cooking/banana-bread/",
	"https://grimgrains.com/site/okonomiyaki.html",
	"https://publicdomainrecipes.com/lasagna/",
	"https://en.wikibooks.org/wiki/Cookbook:Pad_Thai",
	"https://raspo18.neocities.org/chicken/ChickenSatayStirFry.html",
	"https://bamamillennial.neocities.org/blackbeanpotatosoup.html",
	"https://whybirds-recipes.neocities.org/spag_bol.html",
	"https://ee0r.com/macecake.html",
	"https://www.saveur.com/article/recipes/pho-bac/",
	"https://ohsheglows.com/butternut-squash-mac-n-cheeze-two-ways/",
	"https://www.theguardian.com/food/2026/dec/28/chocolate-ice-box-tiramisu-cake-helen-goh-recipe",
	"https://teleculinaria.pt/receitas/bacalhau-de-natal-2/",
	"https://www.koket.se/oxfile-med-ugnsrostad-potatis-och-bearnaisesas",
	"https://delishkitchen.tv/recipes/197487948235538790",
	"https://www.10000recipe.com/recipe/6873683",
}

var leftoverHTML = regexp.MustCompile(`</?[a-zA-Z][^>]*>|&(?:[a-z]+|#\d+);`)

// TestLiveSites is opt-in: PEAR_LIVE=1 go test ./internal/extract -run LiveSites -v
func TestLiveSites(t *testing.T) {
	if os.Getenv("PEAR_LIVE") == "" {
		t.Skip("set PEAR_LIVE=1 to fetch real recipe sites")
	}
	var fetched atomic.Int32
	t.Cleanup(func() {
		if fetched.Load() == 0 {
			t.Error("every site was blocked or unreachable, so nothing was checked")
		}
	})
	p := NewPipeline()
	for _, url := range liveSites {
		t.Run(domainOf(url), func(t *testing.T) {
			t.Parallel()
			res := p.Extract(t.Context(), url)
			if res.Error != nil {
				if strings.HasPrefix(res.Error.Error(), "fetching page") {
					t.Skip(res.Error)
				}
				t.Fatal(res.Error)
			}
			fetched.Add(1)
			r := res.Recipe
			t.Logf("%q: %d ingredients, %d steps, %q", r.Name, len(r.Ingredients), len(r.Instructions), r.YieldLabel())
			if len(r.Ingredients) == 0 || len(r.Instructions) == 0 {
				t.Errorf("%d ingredients, %d steps", len(r.Ingredients), len(r.Instructions))
			}
			for _, ing := range r.Ingredients {
				if leftoverHTML.MatchString(ing.RawText) {
					t.Errorf("html in ingredient %q", ing.RawText)
				}
			}
			for _, step := range r.Instructions {
				if leftoverHTML.MatchString(step.Text) {
					t.Errorf("html in step %q", step.Text)
				}
			}
		})
	}
}
