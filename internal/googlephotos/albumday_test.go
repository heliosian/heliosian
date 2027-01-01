package googlephotos

import (
	"testing"
	"time"
)

func TestDayInATitle(t *testing.T) {
	today := time.Date(2026, time.March, 9, 0, 0, 0, 0, time.UTC)
	for title, want := range map[string]string{
		"Fair · Friday, Mar 6 📸":                                  "2026-03-06",
		"Fair · Friday, Jun 5 📸":                                  "2025-06-05",
		"Fair · Feb 16\u2009–\u200917 📸":                          "2026-02-17",
		"Fair · Jan 12\u2009–\u2009Mar 4 📸":                       "2026-03-04",
		"Fair · Oct 16\u2009–\u200917, 2025 📸":                    "2025-10-17",
		"Fair · Thursday, Sep 18, 2025 📸":                         "2025-09-18",
		"Fair 2025-2026 · Sep 8, 2025\u2009–\u2009May 11, 2026 📸": "2026-05-11",
		"Fair · Sep 10\u2009–\u2009Dec 12, 2025 📸":                "2025-12-12",
		"Shared album 📸":                                          "",
		"Fair · Room 12":                                          "",
		"Fair · Feb 31, 2025 📸":                                   "",
	} {
		if got := dayIn(title, today); got != want {
			t.Errorf("%q is %q, want %q", title, got, want)
		}
	}
}
