package widget

import (
	"testing"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
)

func TestAFoldGlidesShutAndOpenAndTakesNoPointerShut(t *testing.T) {
	f := NewFold(NewButton("Inside"), true)
	w, run := stage(t, &frame{child: Column(f, &recorder{}), size: geom.Sz(300, 300)})
	run(1)
	open := f.box.H
	if open <= 0 {
		t.Fatalf("an open fold is %v tall", open)
	}
	do(t, w, func(u *gunim.UI) { f.SetOpen(false, u) })
	run(3)
	if h := f.box.H; h <= 0 || h >= open {
		t.Fatalf("three frames into shutting, the fold is %v tall; want on its way from %v", h, open)
	}
	run(60)
	if f.box.H != 0 || f.Open() {
		t.Fatalf("a shut fold is %v tall", f.box.H)
	}
	if f.Covers(geom.Pt(5, 5)) {
		t.Fatal("a shut fold takes the pointer")
	}
	do(t, w, func(u *gunim.UI) { f.SetOpen(true, u) })
	run(60)
	if f.box.H != open || !f.Covers(geom.Pt(5, 5)) {
		t.Fatalf("opened again, the fold is %v tall; want %v", f.box.H, open)
	}
}

func TestAFoldMadeShutTakesNoRoom(t *testing.T) {
	f := NewFold(NewButton("Inside"), false)
	_, run := stage(t, &frame{child: Column(f), size: geom.Sz(300, 300)})
	run(2)
	if f.box.H != 0 {
		t.Fatalf("a fold made shut is %v tall", f.box.H)
	}
}

// A fold that Comes stands still while what holds it leaves: as a fold
// round its row shuts, on every frame, the inner fold keeps its width
// and the outer one gets shorter, until both have gone.
func TestAFoldThatComesStandsAsItsHolderLeaves(t *testing.T) {
	inner := NewFold(newSpot(100, 20), true)
	inner.Axis, inner.Comes = Horizontal, true
	outer := NewFold(Row(inner, newSpot(20, 20)), true)
	outer.Comes = true
	w, run := stage(t, &frame{child: Column(outer), size: geom.Sz(400, 100)})
	run(2)
	do(t, w, func(u *gunim.UI) { u.Remove(outer) })
	tall, frames := outer.box.H, 0
	for i := range 120 {
		run(1)
		gone := false
		do(t, w, func(u *gunim.UI) { gone = !u.Holds(outer) })
		if gone {
			break
		}
		frames++
		if inner.box.W != 100 || inner.Shown() != 1 {
			t.Fatalf("frame %d: the inner fold %v wide, shown %v, as its holder leaves", i, inner.box.W, inner.Shown())
		}
		if outer.box.H > tall {
			t.Fatalf("frame %d: the outer fold grew to %v from %v", i, outer.box.H, tall)
		}
		tall = outer.box.H
	}
	if frames < 3 {
		t.Fatalf("the outer fold left in %d frames", frames)
	}
	do(t, w, func(u *gunim.UI) {
		if u.Holds(inner) {
			t.Fatal("the inner fold stayed after its holder left")
		}
	})
}
