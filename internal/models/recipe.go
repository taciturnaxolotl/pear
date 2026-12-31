package models

import (
	"html"
	"regexp"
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

func tidyText(s string) string {
	s = html.UnescapeString(s)
	return doubledParens.ReplaceAllString(s, "($1)")
}

// The space before a number is optional: lost line breaks leave "paper.3. In a bowl".
var stepMarker = regexp.MustCompile(`(?:^|\n|[.!?:;)\]"”])\s*(\d{1,2})[.)]\s*(\p{L})`)

// splitNumberedSteps splits text that opens with "1." wherever the count continues.
func splitNumberedSteps(s string) []string {
	s = strings.TrimSpace(s)
	var steps []string
	body := 0
	for _, m := range stepMarker.FindAllStringSubmatchIndex(s, -1) {
		number, opensText := s[m[2]:m[3]], m[2] == 0
		if number != strconv.Itoa(len(steps)+1) || opensText != (len(steps) == 0) {
			continue
		}
		if len(steps) > 0 {
			steps[len(steps)-1] = strings.TrimSpace(s[body:m[2]])
		}
		body = m[4]
		steps = append(steps, s[body:])
	}
	if len(steps) < 2 {
		return []string{s}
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
	r.Instructions = steps
}
