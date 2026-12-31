package cooklang

import (
	"bytes"
	"cmp"
	"fmt"
	"html/template"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"tangled.org/dunkirk.sh/pear/internal/models"
)

// Signs that mean something in Cooklang are swapped for private-use characters while a
// site's own text goes through it, or "~200 g" would be read as a timer.
const (
	signs       = "@#~{}%["
	signsHidden = "\uE000\uE001\uE002\uE003\uE004\uE005\uE006"
)

var hideSigns, showSigns = signReplacers()

func signReplacers() (hide, show *strings.Replacer) {
	var hiding, showing []string
	hidden := []rune(signsHidden)
	for i, sign := range []rune(signs) {
		hiding = append(hiding, string(sign), string(hidden[i]))
		showing = append(showing, string(hidden[i]), string(sign))
	}
	return strings.NewReplacer(hiding...), strings.NewReplacer(showing...)
}

func hideIngredient(ing models.Ingredient) models.Ingredient {
	ing.RawText = hideSigns.Replace(ing.RawText)
	ing.Quantity = hideSigns.Replace(ing.Quantity)
	ing.Unit = hideSigns.Replace(ing.Unit)
	ing.Name = hideSigns.Replace(ing.Name)
	return ing
}

// Export returns the recipe as a Cooklang file.
func Export(recipe *models.Recipe) string {
	return showSigns.Replace(export(recipe))
}

// HighlightExport returns the same file as HTML with its syntax highlighted.
func HighlightExport(recipe *models.Recipe) template.HTML {
	return template.HTML(showSigns.Replace(string(Highlight(export(recipe)))))
}

func export(recipe *models.Recipe) string {
	var sb strings.Builder

	sb.WriteString("---\n")
	sb.WriteString(fmt.Sprintf("source: %s\n", recipe.SourceURL))
	if recipe.Yield != "" {
		sb.WriteString(fmt.Sprintf("servings: %s\n", recipe.Yield))
	}
	if d := models.FormatDuration(recipe.PrepTime); d != "" {
		sb.WriteString(fmt.Sprintf("prepTime: %s\n", d))
	}
	if d := models.FormatDuration(recipe.CookTime); d != "" {
		sb.WriteString(fmt.Sprintf("cookTime: %s\n", d))
	}
	sb.WriteString("---\n\n")

	ingredientIndex := NewIndex(recipe)
	matched := make(map[string]bool)

	if len(recipe.Instructions) > 0 {
		for i, step := range recipe.Instructions {
			annotated, stepMatched := ingredientIndex.annotate(step.Text)
			for k := range stepMatched {
				matched[k] = true
			}
			sb.WriteString(annotated)
			if i < len(recipe.Instructions)-1 {
				sb.WriteString("\n\n")
			}
		}
	}

	var unmatched []models.Ingredient
	for _, ing := range recipe.Ingredients {
		ing = hideIngredient(ing)
		key := ingredientKey(ing)
		if !matched[key] {
			unmatched = append(unmatched, ing)
		}
	}

	if len(unmatched) > 0 {
		groups := groupIngredients(unmatched)
		for _, g := range groups {
			sb.WriteString("\n\n== ")
			if g.Name != "" {
				sb.WriteString(g.Name + " ")
			}
			sb.WriteString("Ingredients ==\n")
			for _, ing := range g.Items {
				ref := ingredientCookRef(ing)
				sb.WriteString(fmt.Sprintf("- %s\n", ref))
			}
		}
	}

	return sb.String()
}

type ingredientGroup struct {
	Name  string
	Items []models.Ingredient
}

func groupIngredients(ings []models.Ingredient) []ingredientGroup {
	var groups []ingredientGroup
	var current *ingredientGroup
	for _, ing := range ings {
		if current == nil || ing.Group != current.Name {
			groups = append(groups, ingredientGroup{Name: ing.Group})
			current = &groups[len(groups)-1]
		}
		current.Items = append(current.Items, ing)
	}
	return groups
}

var timeRangeExportRe = regexp.MustCompile(`(?i)\b(\d+-\d+)\s*(seconds?|minutes?|mins?|hours?|hrs?|h)\b`)
var timeRe = regexp.MustCompile(`(?i)(^|[^0-9-])(\d+)\s*(seconds?|minutes?|mins?|hours?|hrs?|h)\b`)

var frTimeRangeExportRe = regexp.MustCompile(`(?i)\b(\d+-\d+)\s*(secondes?|minutes?|mins?|heures?|h)\b`)
var frTimeRe = regexp.MustCompile(`(?i)(^|[^0-9-])(\d+)\s*(secondes?|minutes?|mins?|heures?|h)\b`)

func AnnotateTimersOnly(text string, lang string) string {
	text = hideSigns.Replace(text)
	rangeRe, timeReLang := timeRangeExportRe, timeRe
	if strings.HasPrefix(lang, "fr") {
		rangeRe, timeReLang = frTimeRangeExportRe, frTimeRe
	}

	annotated := rangeRe.ReplaceAllStringFunc(text, func(matchStr string) string {
		parts := rangeRe.FindStringSubmatch(matchStr)
		if len(parts) >= 3 {
			qty := parts[1]
			unit := parts[2]
			unit = normalizeTimeUnit(unit)
			return fmt.Sprintf("~{%s%%%s}", qty, unit)
		}
		return matchStr
	})

	annotated = timeReLang.ReplaceAllStringFunc(annotated, func(matchStr string) string {
		parts := timeReLang.FindStringSubmatch(matchStr)
		if len(parts) >= 4 {
			leading := parts[1]
			qty := parts[2]
			unit := parts[3]
			unit = normalizeTimeUnit(unit)
			return leading + fmt.Sprintf("~{%s%%%s}", qty, unit)
		}
		return matchStr
	})

	return annotated
}

// maxSearch bounds the work of finding every ingredient in every step, in bytes looked
// at. Real recipes stay far below it, so only absurdly long ones lose their highlights.
const maxSearch = 20_000_000

// Index finds a recipe's ingredients in the text of its steps.
type Index struct {
	names []indexedName
}

type indexedName struct {
	key    string
	search []string // lowercase, most specific first
	ref    string
}

func NewIndex(recipe *models.Recipe) *Index {
	size := 0
	for _, step := range recipe.Instructions {
		size += len(step.Text) + 1
	}
	if size*len(recipe.Ingredients) > maxSearch {
		return &Index{}
	}

	byKey := make(map[string]models.Ingredient)
	for _, ing := range recipe.Ingredients {
		ing = hideIngredient(ing)
		if key := ingredientKey(ing); key != "" {
			byKey[key] = ing
		}
	}
	x := &Index{}
	for key, ing := range byKey {
		name := indexedName{key: key, ref: ingredientCookRefInStep(ing, key)}
		for _, search := range searchNamesFor(key) {
			name.search = append(name.search, lowerInPlace(search))
		}
		x.names = append(x.names, name)
	}
	// Longest first, so "unsalted butter" is claimed before "butter" looks for a place.
	slices.SortFunc(x.names, func(a, b indexedName) int {
		return cmp.Or(len(b.key)-len(a.key), strings.Compare(a.key, b.key))
	})
	return x
}

// lowerInPlace keeps every byte offset, unlike strings.ToLower, which can change the
// length of letters like "İ".
func lowerInPlace(s string) string {
	return strings.Map(func(r rune) rune {
		if lower := unicode.ToLower(r); utf8.RuneLen(lower) == utf8.RuneLen(r) {
			return lower
		}
		return r
	}, s)
}

// Annotate marks ingredients and times in a step with Cooklang syntax.
func (x *Index) Annotate(text string) string {
	annotated, _ := x.annotate(text)
	return annotated
}

type match struct {
	start, end int
	ref        string
}

func (x *Index) annotate(text string) (string, map[string]bool) {
	text = hideSigns.Replace(strings.ToValidUTF8(text, "\uFFFD"))
	free := []byte(lowerInPlace(text))
	matched := make(map[string]bool)
	var matches []match
	for _, name := range x.names {
		for _, search := range name.search {
			if start := findFree(text, free, search); start >= 0 {
				end := start + len(search)
				matches = append(matches, match{start, end, name.ref})
				for i := start; i < end; i++ {
					free[i] = 0xFF // never part of valid text
				}
				matched[name.key] = true
				break
			}
		}
	}
	slices.SortFunc(matches, func(a, b match) int { return a.start - b.start })

	var sb strings.Builder
	end := 0
	for _, m := range matches {
		sb.WriteString(text[end:m.start])
		sb.WriteString(m.ref)
		end = m.end
	}
	sb.WriteString(text[end:])
	annotated := sb.String()

	annotated = timeRangeExportRe.ReplaceAllStringFunc(annotated, func(matchStr string) string {
		parts := timeRangeExportRe.FindStringSubmatch(matchStr)
		if len(parts) >= 3 {
			qty := parts[1]
			unit := parts[2]
			unit = normalizeTimeUnit(unit)
			return fmt.Sprintf("~{%s%%%s}", qty, unit)
		}
		return matchStr
	})

	annotated = timeRe.ReplaceAllStringFunc(annotated, func(matchStr string) string {
		parts := timeRe.FindStringSubmatch(matchStr)
		if len(parts) >= 4 {
			leading := parts[1]
			qty := parts[2]
			unit := parts[3]
			unit = normalizeTimeUnit(unit)
			return leading + fmt.Sprintf("~{%s%%%s}", qty, unit)
		}
		return matchStr
	})

	return annotated, matched
}

func normalizeTimeUnit(unit string) string {
	unit = strings.ToLower(unit)
	switch unit {
	case "sec", "secs":
		return "second"
	case "min", "mins":
		return "minute"
	case "hr", "hrs", "h":
		return "hour"
	case "seconde", "secondes":
		return "second"
	case "heure", "heures":
		return "hour"
	default:
		return unit
	}
}

// findFree returns where name first appears as a whole word of text, or -1. free is text
// with the places already taken blanked out.
func findFree(text string, free []byte, name string) int {
	for from := 0; ; {
		at := bytes.Index(free[from:], []byte(name))
		if at < 0 {
			return -1
		}
		start := from + at
		if isWordBoundary(text, start, start+len(name)) {
			return start
		}
		from = start + 1
	}
}

func isWordBoundary(s string, start, end int) bool {
	if start > 0 {
		c := s[start-1]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return false
		}
	}
	if end < len(s) {
		c := s[end]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

func searchNamesFor(key string) []string {
	names := []string{key}

	stripPrefixes := []string{"ground ", "dried ", "fresh ", "frozen ", "canned ", "cooked ", "raw ", "minced ", "chopped ", "crushed ", "grated ", "sliced ", "diced ", "powdered ", "granulated "}
	lower := strings.ToLower(key)
	for _, prefix := range stripPrefixes {
		if strings.HasPrefix(lower, prefix) {
			short := key[len(prefix):]
			names = append(names, short)
		}
	}

	return names
}

func ingredientKey(ing models.Ingredient) string {
	if ing.Name != "" {
		return ing.Name
	}
	return extractIngredientName(ing.RawText)
}

func ingredientCookRef(ing models.Ingredient) string {
	name := ingredientKey(ing)
	needsBraces := strings.Contains(name, " ")

	if ing.Quantity != "" && ing.Unit != "" {
		if needsBraces {
			return fmt.Sprintf("@%s{%s%%%s}", name, ing.Quantity, ing.Unit)
		}
		return fmt.Sprintf("@%s{%s%%%s}", name, ing.Quantity, ing.Unit)
	}
	if ing.Quantity != "" {
		if needsBraces {
			return fmt.Sprintf("@%s{%s}", name, ing.Quantity)
		}
		return fmt.Sprintf("@%s{%s}", name, ing.Quantity)
	}
	if needsBraces {
		return fmt.Sprintf("@%s{}", name)
	}
	return fmt.Sprintf("@%s", name)
}

func ingredientCookRefInStep(ing models.Ingredient, key string) string {
	needsBraces := strings.Contains(key, " ")

	if ing.Quantity != "" && ing.Unit != "" {
		if needsBraces {
			return fmt.Sprintf("@%s{%s%%%s}", key, ing.Quantity, ing.Unit)
		}
		return fmt.Sprintf("@%s{%s%%%s}", key, ing.Quantity, ing.Unit)
	}
	if ing.Quantity != "" {
		if needsBraces {
			return fmt.Sprintf("@%s{%s}", key, ing.Quantity)
		}
		return fmt.Sprintf("@%s{%s}", key, ing.Quantity)
	}
	if needsBraces {
		return fmt.Sprintf("@%s{}", key)
	}
	return fmt.Sprintf("@%s", key)
}

var ingredientPrefixRe = regexp.MustCompile(`^(?i)(\d+\s*\d*/?\d*\s+)?(?:of\s+)?(.+)$`)

func extractIngredientName(raw string) string {
	raw = strings.TrimSpace(raw)
	m := ingredientPrefixRe.FindStringSubmatch(raw)
	if len(m) >= 3 && m[2] != "" {
		name := m[2]
		name = strings.TrimPrefix(name, "of ")
		name = strings.TrimSpace(name)
		name = strings.TrimSuffix(name, ",")
		name = strings.TrimSpace(name)
		return name
	}
	return raw
}
