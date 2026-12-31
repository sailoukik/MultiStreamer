//go:build !linux && !darwin

package tui

// cellAspect returns the conventional cell height/width ratio on platforms
// without a TIOCGWINSZ query. See the unix build for details.
func cellAspect() float64 { return 2.0 }

// cellSize reports the size of a character cell in pixels as unknown.
func cellSize() (w, h float64) { return 0, 0 }
