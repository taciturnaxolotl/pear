package models

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

const durationNumber = `(\d{1,6}(?:\.\d+)?)`

var isoDuration = regexp.MustCompile(`^P(?:0+Y)?(?:0+M)?(?:` + durationNumber + `D)?(?:T(?:` +
	durationNumber + `H)?(?:` + durationNumber + `M)?(?:` + durationNumber + `S)?)?$`)

// FormatDuration turns "PT1H15M" into "1h 15m" and returns anything else unchanged.
// Zero becomes "", since sites use it to mean "not given".
func FormatDuration(iso string) string {
	m := isoDuration.FindStringSubmatch(strings.ReplaceAll(iso, " ", ""))
	if m == nil {
		return iso
	}
	units := []struct {
		secs int
		name string
	}{{86400, "d"}, {3600, "h"}, {60, "m"}, {1, "s"}}

	total := 0.0
	for i, u := range units {
		n, _ := strconv.ParseFloat(m[i+1], 64)
		total += n * float64(u.secs)
	}
	secs := int(math.Round(total))

	var parts []string
	for _, u := range units {
		if n := secs / u.secs; n > 0 {
			parts = append(parts, strconv.Itoa(n)+u.name)
		}
		secs %= u.secs
	}
	return strings.Join(parts, " ")
}
