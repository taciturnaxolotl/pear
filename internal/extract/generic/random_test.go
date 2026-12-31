package generic

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// cardBuilder writes random recipe markup, remembering each word a cook needs.
type cardBuilder struct {
	rng  *rand.Rand
	html strings.Builder
	want []string
	n    int
}

func (c *cardBuilder) word() string {
	c.n++
	return fmt.Sprintf("w%dx", c.n)
}

func (c *cardBuilder) keep() string {
	w := c.word()
	c.want = append(c.want, w)
	return w
}

func (c *cardBuilder) items(depth int) {
	for range 1 + c.rng.IntN(3) {
		switch c.rng.IntN(8) {
		case 0:
			fmt.Fprintf(&c.html, "<p>%s <b>%s</b></p>", c.keep(), c.keep())
		case 1:
			fmt.Fprintf(&c.html, "<p>%s<br>%s</p>", c.keep(), c.keep())
		case 2:
			fmt.Fprintf(&c.html, "<h4>%s</h4><p>%s</p>", c.word(), c.keep())
		case 3:
			tips := []string{
				"<div><h4>Tip</h4><p>%s</p></div>",
				"<div><h4>Tip</h4>%s</div>",
				"<div><h4>Tip</h4><div>%s</div></div>",
				"<div><div><h4>Tip</h4></div><p>%s</p></div>",
			}
			fmt.Fprintf(&c.html, tips[c.rng.IntN(len(tips))], c.word())
		case 4:
			fmt.Fprintf(&c.html, "<dl><dt>%s</dt><dd>%s</dd></dl>", c.keep(), c.keep())
		default:
			if depth == 0 {
				fmt.Fprintf(&c.html, "<p>%s</p>", c.keep())
				continue
			}
			c.list(depth)
		}
	}
}

func (c *cardBuilder) list(depth int) {
	c.html.WriteString("<ul>")
	if c.rng.IntN(4) == 0 {
		fmt.Fprintf(&c.html, "<h3>%s</h3>", c.word())
	}
	for range 1 + c.rng.IntN(3) {
		c.html.WriteString("<li>")
		switch c.rng.IntN(7) {
		case 0:
			fmt.Fprintf(&c.html, "<p>%s</p>", c.keep())
		case 1:
			fmt.Fprintf(&c.html, "<h4>%s</h4>%s", c.keep(), c.keep())
		case 2:
			fmt.Fprintf(&c.html, "<span>%s</span> %s", c.keep(), c.keep())
		case 4:
			fmt.Fprintf(&c.html, "<span>%s</span> <h4>%s</h4>", c.keep(), c.keep())
		case 3:
			c.want = append(c.want, "Preparation")
			fmt.Fprintf(&c.html, "<h4>Preparation</h4>%s", c.keep())
		default:
			c.html.WriteString(c.keep())
		}
		if depth > 1 && c.rng.IntN(3) == 0 {
			c.list(depth - 1)
		}
		c.html.WriteString("</li>")
	}
	c.html.WriteString("</ul>")
}

func TestKeepsEveryItemInOrder(t *testing.T) {
	for seed := range uint64(3000) {
		c := &cardBuilder{rng: rand.New(rand.NewPCG(seed, 0))}
		c.items(3)
		c.html.WriteString("<p>" + c.keep() + "</p>")
		card := c.html.String()

		for _, page := range []string{
			`<h1>x</h1><div class="ingredients"><p>flour</p></div><div class="directions">` + card + `</div>`,
			`<h1>x</h1><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul><h2>Method</h2><div>` + card + `</div><h2>Preparation</h2><p>Chill</p><h2>Comments</h2><p>Nice</p>`,
			`<h1>x</h1><ul><li><div>Serves 4</div><h2>Ingredients</h2><ul><li>flour</li><li>egg</li></ul></li><li><span>20 min</span><h2>Method</h2><div>` + card + `</div></li></ul>`,
		} {
			r, ok := Extract(parse(t, page))
			if !ok {
				t.Fatalf("seed %d: no recipe in %s", seed, page)
			}
			var got []string
			for _, step := range r.Instructions {
				got = append(got, strings.Fields(step.Text)...)
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("seed %d\n  got  %v\n  want %v\n  page %s", seed, got, c.want, page)
			}
		}
	}
}
