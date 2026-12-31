package generic

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"tangled.org/dunkirk.sh/pear/internal/extract/dom"

	"golang.org/x/net/html"
)

// title is what a heading introduces. The values are bits, so a set can be asked for.
type title uint8

const (
	ingredients title = 1 << iota
	method
	preparation // could be a method, or just chopping the vegetables
	notes

	anyMethod = method | preparation
)

var titles = []struct {
	title   title
	pattern *regexp.Regexp
}{
	{ingredients, regexp.MustCompile(`(?i)^ingredients\s*:?$`)},
	{method, regexp.MustCompile(`(?i)^(?:directions|instructions|method|procedure|steps)\s*:?$`)},
	{preparation, regexp.MustCompile(`(?i)^(?:preparation|process)\s*:?$`)},
	{notes, regexp.MustCompile(`(?i)^(?:recipe )?(?:notes?|tips?)\s*:?$`)},
}

func titleOf(text string) title {
	for _, t := range titles {
		if t.pattern.MatchString(text) {
			return t.title
		}
	}
	return 0
}

// block is one heading or item of a page, flattened into reading order.
type block struct {
	text   string
	node   *html.Node
	rank   int // 1 to 6 for h1 to h6, 0 for an item
	title  title
	inList bool
	nested bool // inside a list, seen from an enclosing item
	loose  bool // text outside any item, or a "\n" between two runs of it
}

func (b block) is(t title) bool {
	return b.title&t != 0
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
	items := dropNotes(dropLoose(appendBlocks(nil, container)))
	if len(items) == 0 {
		items = dropNotes(dropLoose(appendChildren(nil, container)))
	}
	return texts(items)
}

// itemsByHeading reads the ingredients and method of a page with no recipe markup.
func itemsByHeading(doc *html.Node) ([]string, []string) {
	blocks := dropLoose(appendBlocks(nil, doc))
	at, ing := findIngredients(blocks)

	// A page can hold several recipes, so look for the method that goes with these.
	recipe := blocks[at+1:]
	if next := slices.IndexFunc(recipe, func(b block) bool { return b.is(ingredients) }); next >= 0 {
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
		if !b.is(ingredients) {
			continue
		}
		items := dropNotes(section(b, blocks[i+1:], anyMethod))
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
	var fallback []block
	var inside *block // the "Preparation" being read
	for i, b := range blocks {
		if inside != nil && b.closes(*inside) {
			inside = nil
		}
		if !b.is(anyMethod) {
			continue
		}
		items := dropNotes(section(b, blocks[i+1:], ingredients))
		if len(items) == 0 {
			continue
		}
		if !b.is(preparation) {
			if inside != nil {
				return fallback // which already holds this subsection
			}
			return items
		}
		if len(fallback) == 0 {
			fallback, inside = items, &blocks[i]
		}
	}
	return fallback
}

// section returns the blocks before the next heading that ranks at least as high, or
// that matches other.
func section(heading block, blocks []block, other title) []block {
	end := slices.IndexFunc(blocks, func(b block) bool {
		return b.closes(heading) || b.is(other)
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
	under := 0         // rank of the notes heading being skipped
	var box *html.Node // the element that holds only the notes, if there is one
	for i, b := range blocks {
		if box != nil && !contains(box, b.node) {
			under, box = 0, nil
		}
		if b.rank == 0 {
			all = append(all, b)
			if under == 0 {
				items = append(items, b)
			}
			continue
		}
		if b.rank <= under || b.is(ingredients|anyMethod) {
			under, box = 0, nil
		}
		if under == 0 && b.is(notes) {
			under = b.rank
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

// appendBlocks adds what n holds to blocks. One slice is shared by the whole walk, since
// copying results up from every level is slow on deeply nested pages.
func appendBlocks(blocks []block, n *html.Node) []block {
	if n.Type == html.TextNode {
		return append(blocks, block{text: n.Data, loose: true, node: n})
	}
	if n.Type != html.ElementNode {
		return appendChildren(blocks, n)
	}
	if rank := headingRank(n); rank > 0 {
		text := dom.Text(n)
		return append(blocks, block{rank: rank, title: titleOf(text), text: text, node: n})
	}
	switch n.Data {
	case "script", "style", "nav", "footer":
		return blocks
	case "p":
		// Old pages type "Ingredients" as a paragraph, often above h5 subheadings.
		text := dom.Text(n)
		if t := titleOf(text); t&(ingredients|anyMethod) != 0 {
			return append(blocks, block{rank: 4, title: t, text: text, node: n})
		}
		return appendLines(blocks, n)
	case "ul", "ol":
		start := len(blocks)
		subheading := 0 // rank of the headings between the items
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			subheading = max(subheading, headingRank(c))
			if isElement(c, "li") {
				blocks = appendListItem(blocks, c, subheading)
			} else {
				blocks = appendBlocks(blocks, c)
			}
		}
		markNested(blocks[start:])
		return blocks
	case "li":
		start := len(blocks)
		blocks = appendListItem(blocks, n, 0)
		markNested(blocks[start:])
		return blocks
	case "dt":
		return appendDefinition(blocks, n)
	case "br":
		return append(blocks, block{text: "\n", loose: true, node: n})
	case "div":
		edge := block{text: "\n", loose: true, node: n}
		return append(appendChildren(append(blocks, edge), n), edge)
	}
	return appendChildren(blocks, n)
}

func markNested(blocks []block) {
	for i := range blocks {
		blocks[i].nested = true
	}
}

func appendChildren(blocks []block, n *html.Node) []block {
	defined := false
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if defined && isElement(c, "dd") {
			continue // read along with its dt
		}
		defined = defined || isElement(c, "dt")
		blocks = appendBlocks(blocks, c)
	}
	return blocks
}

var typedNumber = regexp.MustCompile(`^(\d{1,2})[.)]\s*(\D.*)$`)

// appendLines splits a paragraph at each <br>, dropping numbers typed to count the lines.
func appendLines(blocks []block, p *html.Node) []block {
	split := strings.Split(itemText(p), "\n")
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

// appendListItem normally adds one item, plus those of any list nested in it. Some sites
// put several headed steps, or whole sections, in one <li>, which are kept apart.
func appendListItem(blocks []block, li *html.Node, subheading int) []block {
	start := len(blocks)
	blocks = append(blocks, block{}) // room for the item itself
	blocks = joinLoose(appendChildren(blocks, li), start+1)
	parts := blocks[start+1:]

	items, headings, loose, sections := 0, 0, false, false
	for i := range parts {
		b := &parts[i]
		if b.rank > 0 {
			headings++
			sections = sections || b.is(ingredients|method)
			continue
		}
		items++
		loose = loose || b.loose
		b.inList = b.inList || !b.loose
	}
	if sections {
		for i := range parts {
			parts[i].loose = false // ordinary items from here on
		}
		return slices.Delete(blocks, start, start+1)
	}
	if headings > 1 && items > 0 && !loose {
		parts = slices.DeleteFunc(parts, func(b block) bool { return b.rank > 0 })
		return slices.Delete(blocks[:start+1+len(parts)], start, start+1)
	}

	var sb strings.Builder
	writeItemText(&sb, li, true)
	text := squash(sb.String())
	if last := len(parts) - 1; last > 0 && parts[0].rank == 0 && parts[last].rank > 0 && parts[last].rank == subheading {
		text = squash(strings.TrimSuffix(text, parts[last].text)) // an unclosed <li> before a subheading
	}
	parts = slices.DeleteFunc(parts, func(b block) bool { return b.loose || !b.nested })
	blocks = blocks[:start+1+len(parts)]
	if text == "" {
		return slices.Delete(blocks, start, start+1)
	}
	blocks[start] = block{text: text, inList: true, node: li}
	return blocks
}

// joinLoose merges each run of loose text from start on into one block, in place, and
// removes the blank ones.
func joinLoose(blocks []block, start int) []block {
	out := start
	for i := start; i < len(blocks); {
		if !blocks[i].loose {
			if out != i {
				blocks[out] = blocks[i]
			}
			out++
			i++
			continue
		}
		var run strings.Builder
		var first *html.Node
		for ; i < len(blocks) && blocks[i].loose && blocks[i].node.Type == html.TextNode; i++ {
			if first == nil && strings.TrimSpace(blocks[i].text) != "" {
				first = blocks[i].node
			}
			run.WriteString(blocks[i].text)
		}
		if first != nil {
			blocks[out] = block{text: squash(run.String()), loose: true, node: first}
			out++
		}
		if i < len(blocks) && blocks[i].loose {
			i++ // a line break, which only ends the run
		}
	}
	return blocks[:out]
}

func squash(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func dropLoose(blocks []block) []block {
	return slices.DeleteFunc(blocks, func(b block) bool { return b.loose })
}

// appendDefinition joins a term to its details, unless they hold items of their own.
func appendDefinition(blocks []block, dt *html.Node) []block {
	start := len(blocks)
	var details []*html.Node
	for n := dt.NextSibling; n != nil && !isElement(n, "dt"); n = n.NextSibling {
		if isElement(n, "dd") {
			details = append(details, n)
			blocks = appendChildren(blocks, n)
		}
	}
	blocks = blocks[:start+len(dropLoose(blocks[start:]))]
	if len(blocks) > start {
		return blocks
	}
	var text strings.Builder
	writeItemText(&text, dt, false)
	for _, dd := range details {
		text.WriteString(" ")
		writeItemText(&text, dd, false)
	}
	return appendItem(blocks, dt, text.String(), true)
}

func appendItem(blocks []block, n *html.Node, text string, inList bool) []block {
	if text = squash(text); text == "" {
		return blocks
	}
	return append(blocks, block{text: text, inList: inList, node: n})
}

func isElement(n *html.Node, tags ...string) bool {
	return n.Type == html.ElementNode && slices.Contains(tags, n.Data)
}

// headingRank is 1 to 6 for h1 to h6, and 0 for anything else.
func headingRank(n *html.Node) int {
	if n.Type != html.ElementNode {
		return 0
	}
	return slices.Index([]string{"h1", "h2", "h3", "h4", "h5", "h6"}, n.Data) + 1
}

// itemText marks each <br> with a newline and leaves out nested lists, whose entries are
// items of their own.
func itemText(n *html.Node) string {
	var sb strings.Builder
	writeItemText(&sb, n, false)
	return sb.String()
}

// writeItemText also leaves out nested items if skipItems is set, until it reaches an
// element that is read whole, where nothing else would pick them up.
func writeItemText(sb *strings.Builder, n *html.Node, skipItems bool) {
	if n.Type == html.TextNode {
		sb.WriteString(strings.ReplaceAll(n.Data, "\n", " "))
		return
	}
	if isElement(n, "br") {
		sb.WriteString("\n")
		return
	}
	if isElement(n, "p", "dt", "nav", "footer") || headingRank(n) > 0 {
		skipItems = false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if isElement(c, "ul", "ol") {
			continue
		}
		if skipItems && isElement(c, "li") {
			sb.WriteString(" ")
			continue
		}
		writeItemText(sb, c, skipItems)
		if isElement(n, "dt") || isElement(c, "p", "div") || headingRank(c) > 0 {
			sb.WriteString(" ")
		}
	}
}
