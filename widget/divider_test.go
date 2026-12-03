package widget

import (
	"image/color"
	"math"
	"testing"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/theme"
)

// A divider runs the length it is given, as thick as its token, and
// paints one line in its colour that fills its box.
func TestADividerIsALineAsThickAsItsToken(t *testing.T) {
	ink := color.NRGBA{R: 1, G: 2, B: 3, A: 0xff}
	th := theme.NewLive(theme.Make("test", theme.Set(DividerInk, ink), theme.Set(DividerWidth, 2)))
	f := gunim.Frame{Scale: 1, Theme: th}
	inf := float32(math.Inf(1))
	for _, tc := range []struct {
		axis Axis
		c    gunim.Constraints
		want geom.Size
	}{
		{Horizontal, gunim.Constraints{Min: geom.Sz(300, 0), Max: geom.Sz(300, 100)}, geom.Sz(300, 2)},
		{Vertical, gunim.Constraints{Min: geom.Sz(0, 80), Max: geom.Sz(100, 80)}, geom.Sz(2, 80)},
		// Given no length, it takes none rather than all there is.
		{Horizontal, gunim.Loose(geom.Sz(inf, inf)), geom.Sz(0, 2)},
	} {
		d := NewDivider()
		d.Axis = tc.axis
		got := d.Layout(tc.c, f, gunim.Children{})
		if got != tc.want {
			t.Errorf("a divider %v under %+v lays out %v; want %v", tc.axis, tc.c, got, tc.want)
		}
		ops := paintedIn(d, got, th)
		rs := rrects(ops)
		if len(ops) != 1 || len(rs) != 1 || rs[0].Rect != (geom.Rect{Max: got.Point()}) || rs[0].Fill.Solid != ink {
			t.Errorf("a divider %v paints %+v", tc.axis, ops)
		}
		if s := spills(ops, got, 0); len(s) > 0 {
			t.Errorf("a divider %v paints outside its box: %v", tc.axis, s)
		}
	}
}

// A divider in a fold opens and shuts with it, on every frame no
// thicker than its token and never past the fold's box.
func TestADividerFoldsInAndOut(t *testing.T) {
	d := NewDivider()
	f := NewFold(d, false)
	w, run := stage(t, &frame{child: Column(f, &recorder{}), size: geom.Sz(300, 300)})
	var thick float32
	do(t, w, func(u *gunim.UI) { thick = DividerWidth.Get(u.Theme()) })
	for _, open := range []bool{true, false} {
		do(t, w, func(u *gunim.UI) { f.SetOpen(open, u) })
		last := f.box.H
		for i := range 60 {
			run(1)
			h := f.box.H
			if h < 0 || h > thick || open && h < last || !open && h > last {
				t.Fatalf("frame %d of opening %v: the fold is %v tall after %v", i, open, h, last)
			}
			if d.box.W != 300 || d.box.H != thick {
				t.Fatalf("frame %d of opening %v: the divider is %v", i, open, d.box)
			}
			last = h
		}
		if want := map[bool]float32{true: thick, false: 0}[open]; last != want {
			t.Fatalf("opening %v ends %v tall; want %v", open, last, want)
		}
	}
}
