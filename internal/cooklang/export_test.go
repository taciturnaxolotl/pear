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
