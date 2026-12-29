package portion

import "testing"

func TestANameWithMoreWordsRefinesTheSameFood(t *testing.T) {
	for _, c := range []struct {
		name, known string
		want        bool
	}{
		{"капучино без сахара", "капучино", true},
		{"котлета куриная с яйцом", "куриная котлета", true},
		{"чай с лимоном", "капучино", false},
		{"котлета", "котлета с макаронами", false},
	} {
		if got := Refines(c.name, c.known); got != c.want {
			t.Errorf("Refines(%q, %q) = %v", c.name, c.known, got)
		}
	}
}
