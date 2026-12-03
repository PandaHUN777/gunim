package widget

import (
	"image/color"
	"time"

	"github.com/marrasen/gunim/anim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/theme"
)

// textSwap fades a widget's words from one text to the next. As the text
// changes, the text before fades out as the new one fades in, the size
// glides from the one to the other, and a new ink fades in from the
// colour drawn before, all on [Quick]. A [Badge] holds one, and a
// [Label] with Fades set.
//
// It holds two texts at most. A text that comes while a fade is on its
// way takes the place of the one fading in, at its strength, so the
// newest always leads: a text changed many times a second shows its
// newest words, never more than one other under them, and that one
// only for the first fade.
type textSwap struct {
	anim.Group
	// was is the text fading out, and now the text fading in, or shown.
	was, now string
	// out is how strong was is drawn, and in how strong now is, each
	// from 0 to 1.
	out, in *anim.Float
	// size is the size shown, gliding to the new text's while a fade
	// runs, and there at once otherwise.
	size *anim.Size
	// inked is how far the ink has faded from inkFrom to the ink asked
	// for, from 0 to 1; inkKey is the key of the token asked for, and
	// drawn the colour last drawn.
	inked          *anim.Float
	inkKey         string
	inkFrom, drawn color.NRGBA
	laid           bool
	// grew is how far the last step took the size.
	grew geom.Size
}

func newTextSwap() *textSwap {
	s := &textSwap{out: anim.NewFloat(0), in: anim.NewFloat(1), inked: anim.NewFloat(1),
		size: anim.NewSize(geom.Size{})}
	s.Add(s.out, s.in, s.inked, s.size)
	return s
}

// Step implements [anim.Stepper], and keeps how far the size moved.
func (s *textSwap) Step(dt time.Duration) bool {
	was := s.size.Value()
	moving := s.Group.Step(dt)
	now := s.size.Value()
	s.grew = geom.Sz(now.W-was.W, now.H-was.H)
	return moving
}

// set takes the text to show, the key of its ink's token and the size it
// takes, at a layout, and returns the size to lay it out at. The first
// time, or with jump set, they are there at once.
func (s *textSwap) set(text, inkKey string, size geom.Size, th *theme.Live, jump bool) geom.Size {
	if !s.laid || jump {
		s.laid = true
		s.was, s.now, s.inkKey = "", text, inkKey
		s.in.Jump(1)
		s.out.Jump(0)
		s.inked.Jump(1)
		s.size.Jump(size)
		return size
	}
	quick := Quick.Get(th)
	if text != s.now {
		switch {
		case text == s.was && s.wasShown() > 0:
			// Back to the text fading out: it fades in again from where
			// it is, and the other goes the way it came.
			in, out := clamp01(s.in.Value()), clamp01(s.out.Value())
			s.was, s.now = s.now, text
			s.out.Jump(in)
			s.in.Jump(out)
		case s.fading():
			// The newest takes the place of the text fading in, at its
			// strength, and the text before goes on fading out.
			s.now = text
		default:
			s.was, s.now = s.now, text
			s.out.Jump(1)
			s.in.Jump(0)
		}
	}
	s.in.Animate(1, quick)
	s.out.Animate(0, quick)
	if inkKey != s.inkKey {
		s.inkFrom, s.inkKey = s.drawn, inkKey
		s.inked.Jump(0)
	}
	s.inked.Animate(1, quick)
	if s.fading() || s.size.Active() {
		s.size.Animate(size, quick)
	} else {
		s.size.Jump(size)
	}
	return s.size.Value()
}

// fading reports whether a fade from one text to the next is on its way.
func (s *textSwap) fading() bool { return s.wasShown() > 0 || s.in.Value() < 0.999 }

// wasShown is how strong the text before is drawn, from 0 to 1, and 0
// once it is all but gone.
func (s *textSwap) wasShown() float32 {
	if s.was == "" {
		return 0
	}
	if t := clamp01(s.out.Value()); t > 0.002 {
		return t
	}
	return 0
}

// nowShown is how strong the text now is drawn, from 0 to 1.
func (s *textSwap) nowShown() float32 { return clamp01(s.in.Value()) }

// ink is c, faded in from the colour drawn before while the ink changes.
func (s *textSwap) ink(c color.NRGBA) color.NRGBA {
	if t := clamp01(s.inked.Value()); t < 1 {
		c = anim.MixColor(s.inkFrom, c, t)
	}
	s.drawn = c
	return c
}
