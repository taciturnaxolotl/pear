package generic

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"tangled.org/dunkirk.sh/pear/internal/extract/dom"

	"golang.org/x/net/html"
)

var (
	ingredientsHeading  = regexp.MustCompile(`(?i)^ingredients\s*:?$`)
	instructionsHeading = regexp.MustCompile(`(?i)^(?:directions|instructions|method|preparation|procedure|process|steps)\s*:?$`)
	preparationHeading  = regexp.MustCompile(`(?i)^(?:preparation|process)\s*:?$`)
	notesHeading        = regexp.MustCompile(`(?i)^(?:recipe )?(?:notes?|tips?)\s*:?$`)
)

// block is one heading or item of a page, flattened into reading order.
type block struct {
	rank   int // 1 to 6 for h1 to h6, 0 for an item
	text   string
	inList bool
	nested bool // inside a list, seen from an enclosing item
	loose  bool // text outside any item, or a "\n" between two runs of it
	node   *html.Node
}

func (b block) isHeading(title *regexp.Regexp) bool {
	return b.rank > 0 && title.MatchString(b.text)
}

// closes reports whether b ends the section under heading. A typed title has no real
// rank, so it can't end one under a real heading.
func (b block) closes(heading block) bool {
	return b.rank > 0 && b.rank <= heading.rank && (headingRank(b.node) > 0 || headingRank(heading.node) == 0)
}

func itemsByClass(doc *html.Node, classes ...string) []string {
	container := dom.FindByClass(doc, classes...)
	if container == nil {
		return nil
	}
	items := dropNotes(dropLoose(blocksIn(container)))
	if len(items) == 0 {
		items = dropNotes(dropLoose(blocksInChildren(container)))
	}
	return texts(items)
}

// itemsByHeading reads the sections of a page with no recipe markup.
func itemsByHeading(doc *html.Node) (ingredients, instructions []string) {
	blocks := dropLoose(blocksIn(doc))
	at, ing := findIngredients(blocks)

	// A page can hold several recipes, so look for the method that goes with these.
	recipe := blocks[at+1:]
	if next := slices.IndexFunc(recipe, func(b block) bool { return b.isHeading(ingredientsHeading) }); next >= 0 {
		recipe = recipe[:next]
	}
	steps := findMethod(recipe)
	if len(steps) == 0 {
		steps = findMethod(blocks)
	}
	return texts(ing), texts(steps)
}

// findIngredients prefers a section with a real list, since posts often discuss their
// ingredients in prose first. The index is -1 when nothing matches.
func findIngredients(blocks []block) (int, []block) {
	at, found := -1, []block(nil)
	for i, b := range blocks {
		if !b.isHeading(ingredientsHeading) {
			continue
		}
		items := dropNotes(section(b, blocks[i+1:], instructionsHeading))
		if hasList(items) {
			return i, items
		}
		if len(found) == 0 && len(items) > 0 {
			at, found = i, items
		}
	}
	return at, found
}

// findMethod returns the first method. "Preparation" and "Process" are the last resort,
// since they can also mean chopping vegetables or how the recipe was developed.
func findMethod(blocks []block) []block {
	var preparation []block
	var inside *block // the "Preparation" being read
	for i, b := range blocks {
		if inside != nil && b.closes(*inside) {
			inside = nil
		}
		if !b.isHeading(instructionsHeading) {
			continue
		}
		items := dropNotes(section(b, blocks[i+1:], ingredientsHeading))
		if len(items) == 0 {
			continue
		}
		if !b.isHeading(preparationHeading) {
			if inside != nil {
				return preparation // which already holds this subsection
			}
			return items
		}
		if len(preparation) == 0 {
			preparation, inside = items, &blocks[i]
		}
	}
	return preparation
}

// section returns the blocks before the next heading that ranks at least as high, or
// that matches other.
func section(heading block, blocks []block, other *regexp.Regexp) []block {
	end := slices.IndexFunc(blocks, func(b block) bool {
		return b.closes(heading) || b.isHeading(other)
	})
	if end >= 0 {
		blocks = blocks[:end]
	}

	// Without a heading to end it, a section would run on into "You may also like".
	// So once outside the element that holds its list, only a subheading extends it.
	scope := commonAncestor(heading.node, firstItem(blocks).node)
	for i, b := range blocks {
		if scope == nil || contains(scope, b.node) {
			continue
		}
		if b.rank == 0 {
			return blocks[:i]
		}
		break
	}
	return blocks
}

// firstItem returns the first list item, or the first item if there is no list.
func firstItem(blocks []block) block {
	var first block
	for _, b := range blocks {
		if b.inList {
			return b
		}
		if b.rank == 0 && first.node == nil {
			first = b
		}
	}
	return first
}

func contains(ancestor, n *html.Node) bool {
	for ; n != nil; n = n.Parent {
		if n == ancestor {
			return true
		}
	}
	return false
}

func commonAncestor(a, b *html.Node) *html.Node {
	for ; a != nil; a = a.Parent {
		if contains(a, b) {
			return a
		}
	}
	return nil
}

// dropNotes returns the items without the author's notes, unless they are all there is.
func dropNotes(blocks []block) []block {
	var all, items []block
	notes := 0
	var box *html.Node // the element that holds only the notes, if there is one
	for i, b := range blocks {
		if box != nil && !contains(box, b.node) {
			notes, box = 0, nil
		}
		if b.rank == 0 {
			all = append(all, b)
			if notes == 0 {
				items = append(items, b)
			}
			continue
		}
		if b.rank <= notes || b.isHeading(ingredientsHeading) || b.isHeading(instructionsHeading) {
			notes, box = 0, nil
		}
		if notes == 0 && b.isHeading(notesHeading) {
			notes = b.rank
			title := b.node
			for title.Parent.Parent != nil && !hasContentBeside(title) {
				title = title.Parent // a wrapper around only the heading
			}
			if i == 0 || !contains(title.Parent, blocks[i-1].node) {
				box = title.Parent
			}
		}
	}
	if len(items) == 0 {
		return all
	}
	return items
}

func hasContentBeside(n *html.Node) bool {
	for c := n.PrevSibling; c != nil; c = c.PrevSibling {
		if hasContent(c) {
			return true
		}
	}
	for c := n.NextSibling; c != nil; c = c.NextSibling {
		if hasContent(c) {
			return true
		}
	}
	return false
}

func hasContent(n *html.Node) bool {
	if n.Type == html.TextNode {
		return strings.TrimSpace(n.Data) != ""
	}
	if isElement(n, "img", "picture", "video", "iframe") {
		return true
	}
	if isElement(n, "script", "style") {
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hasContent(c) {
			return true
		}
	}
	return false
}

func hasList(items []block) bool {
	return slices.ContainsFunc(items, func(b block) bool { return b.inList })
}

func texts(items []block) []string {
	var out []string
	for _, b := range items {
		out = append(out, b.text)
	}
	return out
}

func blocksIn(n *html.Node) []block {
	if n.Type == html.TextNode {
		return []block{{text: n.Data, loose: true, node: n}}
	}
	if n.Type != html.ElementNode {
		return blocksInChildren(n)
	}
	if rank := headingRank(n); rank > 0 {
		return []block{{rank: rank, text: dom.Text(n), node: n}}
	}
	switch n.Data {
	case "script", "style", "nav", "footer":
		return nil
	case "p":
		// Old pages type "Ingredients" as a paragraph, often above h5 subheadings.
		if title := dom.Text(n); ingredientsHeading.MatchString(title) || instructionsHeading.MatchString(title) {
			return []block{{rank: 4, text: title, node: n}}
		}
		return lines(n)
	case "ul", "ol":
		var blocks []block
		subheading := 0 // rank of the headings between the items
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			subheading = max(subheading, headingRank(c))
			if isElement(c, "li") {
				blocks = append(blocks, listItem(c, subheading)...)
			} else {
				blocks = append(blocks, blocksIn(c)...)
			}
		}
		for i := range blocks {
			blocks[i].nested = true
		}
		return blocks
	case "li":
		return listItem(n, 0)
	case "dt":
		return definition(n)
	case "br":
		return []block{{text: "\n", loose: true, node: n}}
	case "div":
		edge := block{text: "\n", loose: true, node: n}
		return append(append([]block{edge}, blocksInChildren(n)...), edge)
	}
	return blocksInChildren(n)
}

func blocksInChildren(n *html.Node) []block {
	var blocks []block
	defined := false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if defined && isElement(c, "dd") {
			continue // read along with its dt
		}
		defined = defined || isElement(c, "dt")
		blocks = append(blocks, blocksIn(c)...)
	}
	return blocks
}

var typedNumber = regexp.MustCompile(`^(\d{1,2})[.)]\s*(\D.*)$`)

// lines splits a paragraph at each <br>, dropping numbers typed to count the lines.
func lines(p *html.Node) []block {
	split := strings.Split(itemText(p), "\n")
	var blocks []block
	count := 1
	for _, line := range split {
		line = strings.TrimSpace(line)
		if m := typedNumber.FindStringSubmatch(line); len(split) > 1 && m != nil && m[1] == strconv.Itoa(count) {
			line = m[2]
			count++
		}
		blocks = appendItem(blocks, p, line, false)
	}
	return blocks
}

// listItem is normally one item, plus those of any list nested in it. Some sites put
// several headed steps, or whole sections, in one <li>, which are kept apart.
func listItem(li *html.Node, subheading int) []block {
	var items, nested []block
	headings, sections := 0, false
	parts := joinLoose(blocksInChildren(li))
	for i := range parts {
		b := &parts[i]
		if b.nested && !b.loose {
			nested = append(nested, *b)
		}
		if b.rank > 0 {
			headings++
			sections = sections || b.isHeading(ingredientsHeading) || b.isHeading(instructionsHeading) && !b.isHeading(preparationHeading)
			continue
		}
		b.inList = b.inList || !b.loose
		items = append(items, *b)
	}
	if sections {
		return keepLoose(parts)
	}
	if headings > 1 && len(items) > 0 && !slices.ContainsFunc(items, func(b block) bool { return b.loose }) {
		return items
	}
	text := strings.Join(strings.Fields(itemText(li)), " ")
	if last := len(parts) - 1; last > 0 && parts[0].rank == 0 && parts[last].rank > 0 && parts[last].rank == subheading {
		text = strings.TrimSuffix(text, parts[last].text) // an unclosed <li> before a subheading
	}
	return append(appendItem(nil, li, text, true), nested...)
}

// joinLoose merges each run of loose text into one block and removes the blank ones.
func joinLoose(blocks []block) []block {
	var out []block
	var run strings.Builder
	var start *html.Node
	flush := func() {
		if text := strings.Join(strings.Fields(run.String()), " "); text != "" {
			out = append(out, block{text: text, loose: true, node: start})
		}
		run.Reset()
		start = nil
	}
	for _, b := range blocks {
		if !b.loose || b.node.Type != html.TextNode {
			flush()
		}
		if !b.loose {
			out = append(out, b)
			continue
		}
		if start == nil && strings.TrimSpace(b.text) != "" {
			start = b.node
		}
		run.WriteString(b.text)
	}
	flush()
	return out
}

// keepLoose turns joined loose text into ordinary items.
func keepLoose(blocks []block) []block {
	for i := range blocks {
		blocks[i].loose = false
	}
	return blocks
}

func dropLoose(blocks []block) []block {
	return slices.DeleteFunc(blocks, func(b block) bool { return b.loose })
}

// definition joins a term to its details, unless the details hold items of their own.
func definition(dt *html.Node) []block {
	text := itemText(dt)
	var nested []block
	for n := dt.NextSibling; n != nil && !isElement(n, "dt"); n = n.NextSibling {
		if isElement(n, "dd") {
			nested = append(nested, dropLoose(blocksInChildren(n))...)
			text += " " + itemText(n)
		}
	}
	if len(nested) > 0 {
		return nested
	}
	return appendItem(nil, dt, text, true)
}

func appendItem(blocks []block, n *html.Node, text string, inList bool) []block {
	if text = strings.Join(strings.Fields(text), " "); text == "" {
		return blocks
	}
	return append(blocks, block{text: text, inList: inList, node: n})
}

func isElement(n *html.Node, tags ...string) bool {
	return n.Type == html.ElementNode && slices.Contains(tags, n.Data)
}

func isList(n *html.Node) bool {
	return isElement(n, "ul", "ol")
}

// headingRank is 1 to 6 for h1 to h6, and 0 for anything else.
func headingRank(n *html.Node) int {
	if n.Type != html.ElementNode {
		return 0
	}
	return slices.Index([]string{"h1", "h2", "h3", "h4", "h5", "h6"}, n.Data) + 1
}

// itemText marks each <br> with a newline and leaves out nested lists, whose entries
// are items of their own.
func itemText(n *html.Node) string {
	if n.Type == html.TextNode {
		return strings.ReplaceAll(n.Data, "\n", " ")
	}
	if isElement(n, "br") {
		return "\n"
	}
	var sb strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if isList(c) {
			continue
		}
		sb.WriteString(itemText(c))
		if isElement(n, "dt") || isElement(c, "p", "div") || headingRank(c) > 0 {
			sb.WriteString(" ")
		}
	}
	return sb.String()
}
