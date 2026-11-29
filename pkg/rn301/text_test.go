package rn301

import "testing"

func TestRepairText(t *testing.T) {
	for in, want := range map[string]string{
		"PÃ¤ev":           "Päev",
		"Rock &amp; Roll": "Rock & Roll",
		"Plain":           "Plain",
		"Päev":            "Päev",
		"":                "",
		"Ã©tÃ© &amp; co":  "été & co",
	} {
		if got := repairText(in); got != want {
			t.Errorf("repairText(%q) = %q, want %q", in, got, want)
		}
	}
}
