package widget

import (
	"image/color"
	"math"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/theme"
)

var (
	// DividerInk is a divider's colour.
	DividerInk = theme.Color("divider.ink", color.NRGBA{R: 0x3a, G: 0x40, B: 0x50, A: 0xff})
	// DividerWidth is how thick a divider is.
	DividerWidth = theme.Length("divider.width", 1)
)

// Divider is a thin line between parts of a card, a list or a page.
// It runs across the room it is given, or down it with Axis set to
// Vertical, as long as that room and [DividerWidth] thick.
//
// It has no motion of its own: put it in a [Fold] to have it open and
// shut, and the theme's switch glides its colour. It takes no keys, no
// pointer and no part for a screen reader.
type Divider struct {
	// Axis is which way the line runs: Horizontal, across, or Vertical,
	// down.
	Axis Axis

	box geom.Size
}

// NewDivider returns a line across.
func NewDivider() *Divider { return &Divider{} }

// Layout implements [gunim.Node]: the length the room gives along its
// axis, at least the least it must take, and its token thick across.
// Given room without end, it takes the least.
func (d *Divider) Layout(c gunim.Constraints, f gunim.Frame, _ gunim.Children) geom.Size {
	thick := DividerWidth.Get(f.Theme)
	length := func(lo, hi float32) float32 {
		if math.IsInf(float64(hi), 1) {
			return lo
		}
		return hi
	}
	s := geom.Sz(length(c.Min.W, c.Max.W), thick)
	if d.Axis == Vertical {
		s = geom.Sz(thick, length(c.Min.H, c.Max.H))
	}
	d.box = c.Constrain(s)
	return d.box
}

// Paint implements [gunim.Node]: one line filling its box.
func (d *Divider) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, _ gunim.Children) {
	p.RRect(geom.Rect{Max: box.Point()}, 0, paint.Solid(DividerInk.Get(f.Theme)))
}
