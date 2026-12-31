package views

import "github.com/sailoukik/MultiStreamer/internal/tui/styles"

// The mascot is a small electric guitar: body, pickup, neck and headstock.
// Every frame is 5 single-width columns, so animating it never moves the text beside it.
const guitarIdle = "◖●══╡"

// The strings ring along the neck while music plays.
var guitarFrames = [4]string{"◖●≈═╡", "◖●═≈╡", "◖●≈≈╡", "◖●══╡"}

// GuitarExpr returns the styled guitar for the current animation step.
// Its strings move only while music plays.
func GuitarExpr(step int, playing bool) string {
	if !playing {
		return styles.GuitarStyle.Render(guitarIdle)
	}
	return styles.GuitarStyle.Render(guitarFrames[(step/6)%len(guitarFrames)])
}
