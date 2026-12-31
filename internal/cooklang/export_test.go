package cooklang

import (
	"strings"
	"testing"

	"tangled.org/dunkirk.sh/pear/internal/models"
)

func TestExportFormatsTimes(t *testing.T) {
	out := Export(&models.Recipe{PrepTime: "P0Y0M0DT1H15M0.000S", CookTime: "PT0S"})
	if !strings.Contains(out, "prepTime: 1h 15m\n") {
		t.Errorf("prep time not readable:\n%s", out)
	}
	if strings.Contains(out, "cookTime") {
		t.Errorf("zero cook time should be left out:\n%s", out)
	}
}

func TestTypedDashesDoNotHideText(t *testing.T) {
	for _, text := range []string{"Mix the dough.\n-- see notes\nBake it.", "Mix -- gently -- then Bake it."} {
		r := &models.Recipe{Instructions: []models.Instruction{{Text: text}}}
		r.Normalize()
		if out := RenderStepHTML(AnnotateStepForDisplay(r.Instructions[0].Text, nil)); !strings.Contains(out, "Bake it.") {
			t.Errorf("%q rendered as %q", text, out)
		}
	}
}
