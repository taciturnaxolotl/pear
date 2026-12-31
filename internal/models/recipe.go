package models

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Recipe struct {
	Name         string
	Description  string
	ImageURL     string
	SourceURL    string
	SourceDomain string
	PrepTime     string
	CookTime     string
	TotalTime    string
	Yield        string
	Servings     int
	Ingredients  []Ingredient
	Instructions []Instruction
	Language         string
	ExtractionMethod string
}

type Ingredient struct {
	RawText string
	Quantity string
	Unit     string
	Name     string
	Group    string
}

type Instruction struct {
	Text string
}

type CachedRecipe struct {
	URL        string
	Recipe     []byte
	ExtractionMethod string
	FetchedAt  time.Time
}

// doubledParens matches a parenthesised note wrapped in a second, redundant
// pair, like "((or lemon juice))". Recipe plugins produce these when an author
// already bracketed a note and the plugin adds its own brackets while building
// the machine-readable copy of the recipe; the page itself renders the note
// correctly, so only the data we consume is affected. The note may hold
// one bracket of its own; real nesting such as "(2 cups (packed))" is left alone.
var doubledParens = regexp.MustCompile(`\(\(((?:[^()]|\([^()]*\))*)\)\)`)

// A typed "--" starts a comment in Cooklang, which would swallow the rest of a step.
var (
	dashRange = regexp.MustCompile(`(\d)-{2,}(\d)`)
	dashRun   = regexp.MustCompile(`-{2,}`)
)

func tidyText(s string) string {
	s = dashRange.ReplaceAllString(html.UnescapeString(s), "$1-$2")
	s = dashRun.ReplaceAllString(s, "—")
	return doubledParens.ReplaceAllString(s, "($1)")
}

// The space before a number is optional: lost line breaks leave "paper.3. In a bowl".
var stepMarker = regexp.MustCompile(`[\n.!?:;)\]"”]\s*((\d{1,2})[.)])(?:\s|\p{L})`)

// splitNumberedSteps splits text that opens with "1." wherever the count continues.
func splitNumberedSteps(s string) []string {
	whole := strings.TrimSpace(strings.ReplaceAll(s, "\u00a0", " "))
	rest := "\n" + whole
	var steps []string
	var style byte // "1." or "1)", so a list inside a step isn't counted
	for from := 0; ; {
		m := stepMarker.FindStringSubmatchIndex(rest[from:])
		if m == nil {
			break
		}
		number, _ := strconv.Atoi(rest[from+m[4] : from+m[5]])
		want := len(steps) + 1
		mark := rest[from+m[3]-1]
		if want > 1 && mark != style {
			from += m[5]
			continue
		}
		if number == want+1 {
			return []string{whole} // the count skipped a step, so don't trust it
		}
		if number != want {
			from += m[5] // its full stop may be what comes before the real marker
			continue
		}
		before := strings.TrimSpace(rest[:from+m[2]])
		if want == 1 && before != "" {
			return []string{whole}
		}
		style = mark
		if want > 1 {
			steps[want-2] = before
		}
		rest, from = rest[from+m[3]:], 0
		steps = append(steps, strings.TrimSpace(rest))
	}
	if len(steps) < 2 {
		return []string{whole}
	}
	return steps
}

var typedNumber = regexp.MustCompile(`^(\d{1,2})[.)]\s*(\D.*)$`)

// dropTypedNumbers removes "1.", "2." and so on from steps that are numbered by hand,
// since the page numbers them again.
func dropTypedNumbers(steps []Instruction) []Instruction {
	var texts []string
	for i, step := range steps {
		m := typedNumber.FindStringSubmatch(step.Text)
		if m == nil || m[1] != strconv.Itoa(i+1) {
			break
		}
		texts = append(texts, strings.TrimSpace(m[2]))
	}
	if len(texts) < 2 {
		return steps
	}
	for i, text := range texts {
		steps[i].Text = text
	}
	return steps
}

func squashSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var yieldPrefix = regexp.MustCompile(`(?i)^(?:serves|servings?|yields?|makes)\s*:\s*`)

var bareCount = regexp.MustCompile(`(?i)^(?:[\d\s+–-]|to|or|about|à|bis)+$`)

// IsBareCount reports whether a yield is only a number or range, with no unit.
func IsBareCount(yield string) bool {
	return bareCount.MatchString(yield)
}

// YieldLabel says "Serves" only for a bare count; "1 loaf" already names its unit.
func (r *Recipe) YieldLabel() string {
	if IsBareCount(r.Yield) {
		return "Serves " + r.Yield
	}
	return r.Yield
}

func (r *Recipe) Normalize() {
	r.Name = squashSpace(tidyText(r.Name))
	r.Description = squashSpace(tidyText(r.Description))
	r.Yield = yieldPrefix.ReplaceAllString(squashSpace(tidyText(r.Yield)), "")
	for i := range r.Ingredients {
		r.Ingredients[i].RawText = squashSpace(tidyText(r.Ingredients[i].RawText))
		r.Ingredients[i].Name = squashSpace(tidyText(r.Ingredients[i].Name))
		r.Ingredients[i].Group = squashSpace(tidyText(r.Ingredients[i].Group))
	}
	var steps []Instruction
	for _, step := range r.Instructions {
		for _, text := range splitNumberedSteps(tidyText(step.Text)) {
			steps = append(steps, Instruction{Text: squashSpace(text)})
		}
	}
	r.Instructions = dropTypedNumbers(steps)
	r.Ingredients = slices.DeleteFunc(r.Ingredients, func(ing Ingredient) bool { return ing.RawText == "" })
}
