package widget

import (
	"testing"

	"github.com/marrasen/gunim/geom"
)

// A lead with its control beside it stands above the control once the
// row is too narrow for it, gliding there and back on every frame, the
// lead never set narrower than its room, and what is under it moving
// with it.
func TestLabelledStacksWhenNarrow(t *testing.T) {
	name := NewLabel("Name of the share")
	field := newSpot(260, 28)
	l := NewLabelled(name, field)
	under := newSpot(50, 10)
	col := Column(l, under)
	col.Cross = CrossStretch
	fr := &frame{child: col, size: geom.Sz(600, 300)}
	w, run := stage(t, fr)
	u := stageUI(t, w, run)
	th := u.Theme()
	box := func() (lead, ctl geom.Rect) {
		a, _ := u.Bounds(name)
		b, _ := u.Bounds(field)
		return a, b
	}
	lead, ctl := box()
	if l.Stacked() || ctl.Min.X != 600-260 || lead.Size().W != 600-260-LabelledGap.Get(th) {
		t.Fatalf("at 600, stacked %v, the lead %v, the control %v", l.Stacked(), lead, ctl)
	}
	// The frame the width changes, the row takes it at once, as a window
	// resized does; from there the parts glide.
	watch := func(what string, toX float32) {
		t.Helper()
		run(1)
		lead, ctl = box()
		was := ctl.Min.X
		far := abs32(toX - was)
		for i := range 60 {
			run(1)
			lead, ctl = box()
			if lead.Size().W < LabelledRoom.Get(th) {
				t.Fatalf("%s, frame %d: the lead set %v wide, narrower than its room", what, i, lead.Size().W)
			}
			if abs32(ctl.Min.X-was) > 0.25*far {
				t.Fatalf("%s, frame %d: the control jumped from %v to %v", what, i, was, ctl.Min.X)
			}
			lb, _ := u.Bounds(l)
			if abs32(under.at.Y-(lb.Max.Y+Gap.Get(th))) > 0.01 {
				t.Fatalf("%s, frame %d: what is under starts at %v, %v from the end %v", what, i, under.at.Y, Gap.Get(th), lb.Max.Y)
			}
			was = ctl.Min.X
		}
	}
	fr.size = geom.Sz(300, 300)
	u.Invalidate()
	watch("stacking", 0)
	if !l.Stacked() || ctl.Min.X != 0 || ctl.Min.Y < lead.Max.Y {
		t.Fatalf("at 300, stacked %v, the lead %v, the control %v, want the control under the lead", l.Stacked(), lead, ctl)
	}
	fr.size = geom.Sz(600, 300)
	u.Invalidate()
	watch("going beside", 600-260)
	if l.Stacked() || ctl.Min.X != 600-260 {
		t.Fatalf("at 600 again, stacked %v, the control %v", l.Stacked(), ctl)
	}
	run(30)
	if !w.Still() {
		t.Fatal("still asking for frames at rest")
	}
}
