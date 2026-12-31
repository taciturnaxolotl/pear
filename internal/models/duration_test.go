package models

import "testing"

func TestFormatDuration(t *testing.T) {
	for in, want := range map[string]string{
		"P0Y0M0DT1H15M0.000S": "1h 15m", // foodnetwork.com
		"PT1500S":             "25m",    // thekitchn.com
		"P0DT1H15M0S":         "1h 15m", // smittenkitchen.com
		"PT0S":                "",       // delish.com
		"PT0H45M":             "45m",    // leukerecepten.nl
		"PT210M":              "3h 30m", // onceuponachef.com
		"P1DT2H":              "1d 2h",
		"PT45S":               "45s",
		"PT1.5H":              "1h 30m",
		"PT90.5M":             "1h 30m 30s",
		"PT1H 30M":            "1h 30m",
		"P1W":                 "P1W",
		"PT9999999999M":       "PT9999999999M",
		"20 min":              "20 min",
		"":                    "",
	} {
		if got := FormatDuration(in); got != want {
			t.Errorf("FormatDuration(%q) = %q, want %q", in, got, want)
		}
	}
}
