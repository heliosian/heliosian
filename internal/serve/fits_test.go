package serve

import (
	"strings"
	"testing"
)

func TestFitsCountsValuesNotText(t *testing.T) {
	for name, c := range map[string]struct {
		raw  string
		fits bool
	}{
		"ordinary":          {`{"a":[1,"b",{"c":null}]}`, true},
		"the most":          {"[" + strings.Repeat("0,", mostValues-1) + "0]", true},
		"one more":          {"[" + strings.Repeat("0,", mostValues) + "0]", false},
		"empty objects":     {"[" + strings.Repeat("{},", mostValues) + "{}]", false},
		"nested":            {strings.Repeat("[", mostValues+1), false},
		"commas in text":    {`["` + strings.Repeat(",{[", mostValues) + `"]`, true},
		"an escaped quote":  {`["\"` + strings.Repeat(",", mostValues+1) + `"]`, true},
		"after a backslash": {`["\\"` + strings.Repeat(",0", mostValues) + `]`, false},
	} {
		if err := Fits([]byte(c.raw)); (err == nil) != c.fits {
			t.Errorf("%s: %v", name, err)
		}
	}
}
