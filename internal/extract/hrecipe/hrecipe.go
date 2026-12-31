package hrecipe

import (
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

	recipeNode := dom.FindByClass(doc, "h-recipe")
	if recipeNode == nil {
		return nil, false
	}

	recipe := &models.Recipe{}
	recipe.ExtractionMethod = "h-recipe"

	if name := findTextByClass(recipeNode, "p-name"); name != "" {
		recipe.Name = name
	}
	if summary := findTextByClass(recipeNode, "p-summary"); summary != "" {
		recipe.Description = summary
	} else if desc := findDescriptionFallback(recipeNode); desc != "" {
		recipe.Description = desc
	} else {
		recipe.Description = dom.Meta(doc, "description", "og:description")
	}
	if yield := findTextByClass(recipeNode, "p-yield"); yield != "" {
		recipe.Yield = yield
	}
	if duration := findTextByClass(recipeNode, "dt-duration"); duration != "" {
		recipe.TotalTime = duration
	}
	if photo := findAttrByClass(recipeNode, "u-photo", "src"); photo != "" {
		recipe.ImageURL = photo
	} else {
		recipe.ImageURL = dom.Meta(doc, "og:image")
	}

	ingredients := findAllTextByClass(recipeNode, "p-ingredient")
	for _, ing := range ingredients {
		recipe.Ingredients = append(recipe.Ingredients, schema.ParseIngredient(ing))
	}

	instructions := findInnerHTMLByClass(recipeNode, "e-instructions")
	if instructions != "" {
		for _, line := range strings.Split(instructions, "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				recipe.Instructions = append(recipe.Instructions, models.Instruction{Text: line})
			}
		}
	}

	if recipe.Name == "" {
		return nil, false
	}

	return recipe, true
}

func findDescriptionFallback(n *html.Node) string {
	var f func(*html.Node) string
	f = func(n *html.Node) string {
		if dom.HasClass(n, "e-instructions") {
			return ""
		}
		if n.Type == html.ElementNode {
			if n.Data == "aside" || n.Data == "p" {
				if !dom.HasClass(n, "p-ingredient") && !dom.HasClass(n, "p-name") && !dom.HasClass(n, "p-yield") && !dom.HasClass(n, "dt-duration") {
					text := dom.Text(n)
					if len(text) > 20 {
						return text
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if result := f(c); result != "" {
				return result
			}
		}
		return ""
	}
	return f(n)
}

func findTextByClass(n *html.Node, class string) string {
	found := dom.FindByClass(n, class)
	if found == nil {
		return ""
	}
	return dom.Text(found)
}

func findAllTextByClass(n *html.Node, class string) []string {
	var results []string
	var f func(*html.Node)
	f = func(n *html.Node) {
		if dom.HasClass(n, class) {
			results = append(results, dom.Text(n))
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return results
}

func findAttrByClass(n *html.Node, class, attr string) string {
	found := dom.FindByClass(n, class)
	if found == nil {
		return ""
	}
	return dom.Attr(found, attr)
}

func findInnerHTMLByClass(n *html.Node, class string) string {
	found := dom.FindByClass(n, class)
	if found == nil {
		return ""
	}
	return innerText(found)
}

func innerText(n *html.Node) string {
	var sb strings.Builder
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
		} else if n.Type == html.ElementNode && n.Data == "br" {
			sb.WriteString("\n")
		} else if n.Type == html.ElementNode && (n.Data == "li" || n.Data == "p") {
			sb.WriteString("\n")
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				f(c)
			}
		} else {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				f(c)
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		f(c)
	}
	return strings.TrimSpace(sb.String())
}
