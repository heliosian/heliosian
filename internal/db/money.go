package db

import (
	"fmt"
	"strconv"
	"strings"
)

func centsOf(cell string) int {
	f, err := strconv.ParseFloat(strings.TrimSpace(cell), 64)
	if err != nil {
		return 0
	}
	return int(f*100 + 0.5)
}

func amountCents(text string) (int, bool) {
	clean := strings.NewReplacer("$", "", ",", "", " ", "").Replace(strings.TrimSpace(text))
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil || !(f >= 0 && f <= 1e6) {
		return 0, false
	}
	return int(f*100 + 0.5), true
}

func amountCell(cents int) string {
	return strconv.FormatFloat(float64(cents)/100, 'f', -1, 64)
}

func dollars(cents int) string {
	if cents%100 == 0 {
		return fmt.Sprintf("$%d", cents/100)
	}
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}
