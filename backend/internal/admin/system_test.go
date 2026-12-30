package admin

import "testing"

func TestSortStrings(t *testing.T) {
	in := []string{"2026-12-30", "2026-12-28", "2026-12-29"}
	sortStrings(in)
	if in[0] != "2026-12-28" || in[1] != "2026-12-29" || in[2] != "2026-12-30" {
		t.Fatalf("unexpected sort order: %v", in)
	}
}
