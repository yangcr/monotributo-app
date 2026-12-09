package app

import (
	"testing"
	"time"

	"monotributo/internal/arca"
	"monotributo/internal/monotributo"
)

func TestValidCUIT(t *testing.T) {
	for cuit, want := range map[int64]bool{20111111112: true, 27301234568: true, 27301234567: false, 123: false} {
		if got := ValidCUIT(cuit); got != want {
			t.Errorf("%d: got %v", cuit, got)
		}
	}
}

func TestDueDateMovesWeekend(t *testing.T) {
	// 20/12/2026 is a Sunday: due on Monday 21.
	if d := monotributo.DueDate(2026, time.December, arca.ArgentinaTZ); d.Day() != 21 {
		t.Fatalf("got %v", d)
	}
	if d := monotributo.DueDate(2026, time.November, arca.ArgentinaTZ); d.Day() != 20 {
		t.Fatalf("got %v", d)
	}
}

func TestForIncome(t *testing.T) {
	if c, _ := monotributo.ForIncome(30_000_000); c.Letra != "D" {
		t.Fatalf("got %s", c.Letra)
	}
	if _, ok := monotributo.ForIncome(200_000_000); ok {
		t.Fatal("sobre K debe excluir")
	}
}
