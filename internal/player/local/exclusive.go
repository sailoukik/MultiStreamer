//go:build linux || (windows && cgo)

package local

import (
	"errors"
	"fmt"
)

// outputEngine is implemented by engines that can play to a sound card
// directly. An empty device selects the normal output.
type outputEngine interface {
	SetOutput(device string) error
}

// ExclusiveCard implements player.ExclusiveOutput.
func (p *Player) ExclusiveCard(name string) (card string, ownVolume bool, err error) {
	var c soundCard
	if name == "" {
		p.mu.RLock()
		c = p.exclusive // the sound server no longer lists a card in direct use
		p.mu.RUnlock()
		if c.id == "" {
			c, err = defaultCard()
		}
	} else {
		c, err = parseCard(name)
	}
	if err == nil {
		_, err = c.number()
	}
	if err != nil {
		return "", false, err
	}
	return c.String(), c.hasVolume(), nil
}

// SetExclusive implements player.ExclusiveOutput.
func (p *Player) SetExclusive(card string) (err error) {
	e, ok := p.gst.(outputEngine)
	if !ok {
		return errors.New("exclusive output is not available")
	}
	p.outMu.Lock()
	defer p.outMu.Unlock()

	var c soundCard
	if card != "" {
		if c, err = parseCard(card); err != nil {
			return err
		}
	}
	p.mu.RLock()
	same := c == p.exclusive
	p.mu.RUnlock()
	if same {
		return nil
	}
	number := 0
	if c.id != "" { // check before interrupting the music
		if number, err = c.number(); err != nil {
			return err
		}
	}

	resume := p.suspend()
	defer resume()
	err = e.SetOutput("") // closes the old card, if any
	if p.releaseCard != nil {
		p.releaseCard()
		p.releaseCard = nil
	}
	p.setExclusive(soundCard{})
	if c.id == "" || err != nil {
		return err
	}
	release, err := p.reserve(number)
	if err != nil {
		return err
	}
	if err := e.SetOutput(c.pcm()); err != nil {
		_ = e.SetOutput("")
		release()
		return fmt.Errorf("opening %s: %w", c.id, err)
	}
	p.releaseCard = release
	p.setExclusive(c)
	return nil
}

func (p *Player) setExclusive(c soundCard) {
	p.mu.Lock()
	p.exclusive = c
	p.state.Output = ""
	fades := p.crossfade > 0 && c.id == ""
	p.mu.Unlock()
	// One card cannot play two tracks at once, so crossfade rests meanwhile.
	if f, ok := p.gst.(fadeStager); ok {
		f.EnableFades(fades)
	}
}

// suspend returns a function that continues the current track where it was,
// after the output has been replaced.
func (p *Player) suspend() (resume func()) {
	pos := p.gst.Position()
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.state.Track == nil || p.ended || p.stopped {
		return func() {}
	}
	t, playing := *p.state.Track, p.state.Playing
	return func() {
		p.playTrack(t)
		if !playing {
			_ = p.Pause()
		}
		if pos > 0 {
			_ = p.Seek(pos)
		}
	}
}
