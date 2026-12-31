package generic

import (
	"regexp"
	"strings"

	"tangled.org/dunkirk.sh/pear/internal/extract/dom"
	"tangled.org/dunkirk.sh/pear/internal/extract/schema"
	"tangled.org/dunkirk.sh/pear/internal/models"

	"golang.org/x/net/html"
)

func Extract(body string) (*models.Recipe, bool) {
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return nil, false
	}

	recipe := &models.Recipe{}
	recipe.ExtractionMethod = "generic"

	found := false

	if name := findTextByClass(doc, "recipe-title", "recipe-name"); name != "" {
		recipe.Name = name
		found = true
	}
	if desc := dom.Meta(doc, "description"); desc != "" {
		// Static site generators put the start of the whole page in here.
		recipe.Description, _, _ = strings.Cut(desc, "\nIngredients")
	}
	if img := findByItempropImage(doc); img != "" {
		recipe.ImageURL = img
	} else if img := dom.Meta(doc, "og:image"); img != "" {
		recipe.ImageURL = img
	}
	if yield := findTextByClass(doc, "serves"); yield != "" {
		recipe.Yield = strings.TrimPrefix(yield, "Serves ")
	}

	ingredients := collectItems(dom.FindByClass(doc, "ingredients", "recipe-ingredients"))
	instructions := collectItems(dom.FindByClass(doc, "directions", "instructions", "recipe-instructions", "recipe-directions"))
	if len(ingredients) == 0 && len(instructions) == 0 {
		ingredients, instructions = collectByHeadings(doc)
	}

	if len(ingredients) > 0 {
		found = true
		for _, ing := range ingredients {
			recipe.Ingredients = append(recipe.Ingredients, schema.ParseIngredient(ing))
		}
	}

	if len(instructions) > 0 {
		found = true
		for _, instr := range instructions {
			recipe.Instructions = append(recipe.Instructions, models.Instruction{Text: instr})
		}
	}

	if !found {
		return nil, false
	}

	if recipe.Name == "" {
		recipe.Name = onlyH1(doc)
	}
	if recipe.Name == "" {
		if title := dom.Meta(doc, "og:title"); title != "" {
			recipe.Name = title
		}
	}

	if recipe.Name == "" {
		return nil, false
	}

	return recipe, true
}

func findTextByClass(n *html.Node, classes ...string) string {
	var result string
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.ElementNode {
			for _, class := range classes {
				if dom.HasClass(n, class) {
					result = dom.Text(n)
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
			if result != "" {
				return
			}
		}
	}
	f(n)
	return result
}

func findByItempropImage(n *html.Node) string {
	var f func(*html.Node) string
	f = func(n *html.Node) string {
		if n.Type == html.ElementNode {
			hasImageProp := false
			for _, attr := range n.Attr {
				if attr.Key == "itemprop" && attr.Val == "image" {
					hasImageProp = true
					break
				}
			}
			if hasImageProp && n.Data == "img" {
				for _, attr := range n.Attr {
					if attr.Key == "src" {
						return attr.Val
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if v := f(c); v != "" {
				return v
			}
		}
		return ""
	}
	return f(n)
}

func onlyH1(doc *html.Node) string {
	var titles []string
	for n := range doc.Descendants() {
		if n.Type == html.ElementNode && n.Data == "h1" {
			titles = append(titles, dom.Text(n))
		}
	}
	if len(titles) != 1 {
		return ""
	}
	return titles[0]
}

var (
	headingTag          = regexp.MustCompile(`^h[1-6]$`)
	ingredientsHeading  = regexp.MustCompile(`(?i)^ingredients\s*:?$`)
	instructionsHeading = regexp.MustCompile(`(?i)^(?:directions|instructions|method|preparation|steps)\s*:?$`)
	notesHeading        = regexp.MustCompile(`(?i)^(?:recipe )?(?:notes?|tips?)\s*:?$`)
)

func isHeading(n *html.Node) bool {
	return n.Type == html.ElementNode && headingTag.MatchString(n.Data)
}

// collectByHeadings reads pages with no recipe markup, only headed lists. It needs
// both headings, since plenty of pages that aren't recipes have "Instructions".
func collectByHeadings(doc *html.Node) (ingredients, instructions []string) {
	for n := range doc.Descendants() {
		if !isHeading(n) {
			continue
		}
		title := dom.Text(n)
		if len(ingredients) == 0 && ingredientsHeading.MatchString(title) {
			ingredients = collectSection(n)
		} else if len(instructions) == 0 && instructionsHeading.MatchString(title) {
			instructions = collectSection(n)
		}
	}
	if len(ingredients) == 0 || len(instructions) == 0 {
		return nil, nil
	}
	return ingredients, instructions
}

// collectSection gathers items up to the next heading of the same or higher rank.
func collectSection(heading *html.Node) []string {
	var items []string
	for n := heading.NextSibling; n != nil; n = n.NextSibling {
		if isHeading(n) && n.Data <= heading.Data || !appendItems(n, &items) {
			break
		}
	}
	return items
}

func collectItems(container *html.Node) []string {
	var items []string
	if container != nil {
		appendItems(container, &items)
	}
	return items
}

// appendItems reports false once it reaches the author's notes.
func appendItems(n *html.Node, items *[]string) bool {
	if isHeading(n) && notesHeading.MatchString(dom.Text(n)) {
		return false
	}
	isItem := n.Type == html.ElementNode && (n.Data == "p" || n.Data == "li" || n.Data == "dt")
	if isItem {
		if text := itemText(n); text != "" {
			*items = append(*items, text)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if isItem && !isList(c) {
			continue
		}
		if !appendItems(c, items) {
			return false
		}
	}
	return true
}

func isList(n *html.Node) bool {
	return n.Type == html.ElementNode && (n.Data == "ul" || n.Data == "ol")
}

// itemText leaves out nested lists, whose entries are items of their own.
func itemText(n *html.Node) string {
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if isList(c) {
			continue
		}
		sb.WriteString(dom.Text(c))
		if n.Data == "dt" {
			sb.WriteString(" ")
		}
	}
	return strings.TrimSpace(sb.String())
}
