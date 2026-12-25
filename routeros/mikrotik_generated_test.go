package routeros

import "testing"

func TestGeneratedTables(t *testing.T) {
	for _, path := range inBothTables {
		t.Errorf("%s: by hand and generated: take the entry by hand away", path)
	}
}
