//go:build windows && cgo

package local

// OutputFormat returns the format the current engine's output runs at.
func (c *crossfader) OutputFormat() (bits, rate int) {
	if f, ok := c.current().(interface{ OutputFormat() (bits, rate int) }); ok {
		return f.OutputFormat()
	}
	return 0, 0
}
