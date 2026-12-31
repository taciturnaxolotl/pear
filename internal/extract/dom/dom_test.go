package dom

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestFindByClass(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(
		`<div class="steps-old">no</div><p class="big steps" id="a"> Mix <b>well</b> </p><p class="method" id="b">Bake</p>`))
	if err != nil {
		t.Fatal(err)
	}

	n := FindByClass(doc, "method", "steps")
	if n == nil {
		t.Fatal("no node found")
	}
	if got := Attr(n, "id"); got != "a" {
		t.Errorf("found id %q, want the first match in document order", got)
	}
	if got := Text(n); got != "Mix well" {
		t.Errorf("Text = %q, want %q", got, "Mix well")
	}
	if n := FindByClass(doc, "step"); n != nil {
		t.Errorf("partial class name matched %q", Attr(n, "class"))
	}
}
