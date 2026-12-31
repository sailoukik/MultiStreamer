package views

import (
	"testing"

	"charm.land/lipgloss/v2"
)

func TestGuitarExpr_FixedWidth(t *testing.T) {
	for step := range 60 {
		for _, playing := range []bool{true, false} {
			if w := lipgloss.Width(GuitarExpr(step, playing)); w != 5 {
				t.Fatalf("step=%d playing=%v width = %d, want 5", step, playing, w)
			}
		}
	}
}

func TestGuitarExpr_MovesOnlyWhilePlaying(t *testing.T) {
	if GuitarExpr(0, true) == GuitarExpr(6, true) {
		t.Error("strings do not move while playing")
	}
	for step := range 60 {
		if GuitarExpr(step, false) != GuitarExpr(0, false) {
			t.Fatalf("guitar moved at step %d while paused", step)
		}
	}
}
