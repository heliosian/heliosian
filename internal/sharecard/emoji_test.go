package sharecard

import "testing"

func TestRunsFindsEmoji(t *testing.T) {
	for text, want := range map[string]int{
		"❄️ Halcon ❄️": 2, "Friends! ☃️": 1, "⛄": 1, "👨‍👩‍👧 👍🏽 🇺🇸 1️⃣": 4, "Acme© 2027™ #1": 0,
	} {
		got := 0
		for _, r := range runs(text) {
			if r.emoji != nil {
				got++
			}
		}
		if got != want {
			t.Errorf("%q: %d emoji, want %d", text, got, want)
		}
	}
}
