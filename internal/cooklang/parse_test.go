package cooklang

import (
	"strings"
	"testing"
)

// Steps come from other people's pages, so anything the parser rejects must still be
// escaped, and nothing in them may crash the page.
func TestMalformedStepsAreSafe(t *testing.T) {
	const attack = "<img src=x onerror=alert(1)>"
	for _, step := range []string{
		"Mix [- " + attack,
		"Mix [- @a" + attack + "{1%cup}",
		"Mix [- ~{5%minutes} 2-3 minutes " + attack,
		"Mix @{ " + attack,
		"Mix @a{ " + attack,
		"Mix #{ " + attack,
		"Mix ~{ " + attack,
		"Mix @ " + attack,
		"Mix @",
		"Mix @{",
		"Mix #",
		"Mix ~",
	} {
		for view, out := range map[string]string{"page": RenderStepHTML(step), ".cook": string(Highlight(step))} {
			if strings.Contains(out, "<img") {
				t.Errorf("%s: %q left markup live: %s", view, step, out)
			}
			if !strings.Contains(out, "Mix") {
				t.Errorf("%s: %q lost its text: %q", view, step, out)
			}
		}
	}
}
