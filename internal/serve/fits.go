package serve

import "heliosian/internal/access"

const mostValues = 50_000

// Fits refuses JSON of too many values before anything is made of it: an empty object takes two bytes to send and
// hundreds to hold.
func Fits(raw []byte) error {
	n, quoted := 0, false
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case !quoted && (c == ',' || c == '[' || c == '{'):
			if n++; n > mostValues {
				return access.Invalid("that holds more than %d values, too many to read at once", mostValues)
			}
		}
	}
	return nil
}
