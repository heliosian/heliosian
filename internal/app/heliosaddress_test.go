package app

import (
	"os"
	"strings"
	"testing"
)

func TestEventAddressHintsAreHelios(t *testing.T) {
	shared, err := os.ReadFile("../../web/common/heliosaddress.js")
	if err != nil || !strings.Contains(string(shared), "597 Central Ave") || !strings.Contains(string(shared), "Sunnyvale, CA 94086") {
		t.Fatalf("shared helios address missing or wrong: %v", err)
	}
	for _, path := range []string{"../../web/gather/editor.js", "../../web/celebrate/edit.js"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		if !strings.Contains(src, "/heliosaddress.js") || !strings.Contains(src, "heliosPlace") {
			t.Errorf("%s does not use the shared helios address", path)
		}
		for _, old := range []string{"El Camino Real", "Alder Court", "Palo Alto Elks Lodge", "Parks' House"} {
			if strings.Contains(src, old) {
				t.Errorf("%s still hints %q", path, old)
			}
		}
	}
}
