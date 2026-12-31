package hrecipe

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// smittenkitchen.com keeps its photo and description outside the recipe card.
func TestFallsBackToPageMetadata(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<head><meta property="og:image" content="bread.jpg">
		<meta property="og:description" content="The last banana bread you need."></head>
		<div class="h-recipe"><h3 class="p-name">Banana Bread</h3>
		<div class="e-instructions"><p>Melt butter in a large bowl and whisk.</p></div></div>`))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := Extract(doc)
	if !ok {
		t.Fatal("no recipe")
	}
	if r.ImageURL != "bread.jpg" {
		t.Errorf("image = %q", r.ImageURL)
	}
	if r.Description != "The last banana bread you need." {
		t.Errorf("description = %q", r.Description)
	}
}
