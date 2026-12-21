package document

import (
	"slices"
	"testing"
)

func TestPositionBetween(t *testing.T) {
	ps := []string{"000001", "000002", "000010", "000011"}
	for _, c := range []struct{ a, b string }{
		{"", ""}, {"", "000001"}, {"000001", "000002"}, {"000002", "000010"}, {"000011", ""}, {"000001", "000010"},
	} {
		got := PositionBetween(c.a, c.b)
		if got == "" || (c.a != "" && got <= c.a) || (c.b != "" && got >= c.b) {
			t.Errorf("PositionBetween(%q, %q) = %q, not between them", c.a, c.b, got)
		}
		if got[len(got)-1] == '0' {
			t.Errorf("PositionBetween(%q, %q) = %q ends in the lowest digit", c.a, c.b, got)
		}
	}
	// Inserting again and again at one place keeps the order.
	order := slices.Clone(ps)
	for range 200 {
		next := PositionBetween(order[0], order[1])
		order = slices.Insert(order, 1, next)
	}
	if !slices.IsSorted(order) {
		t.Fatalf("positions inserted at one place lost their order: %v", order[:5])
	}
	// And at the front and the back.
	front, back := order[0], order[len(order)-1]
	for range 50 {
		front = PositionBetween("", front)
		back = PositionBetween(back, "")
	}
	if front >= order[0] || back <= order[len(order)-1] {
		t.Fatalf("front %q back %q", front, back)
	}
}
