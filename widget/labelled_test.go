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

// With Whole set, a lead stands above its control as soon as it would
// not fit beside it on one line, whatever Room says, gliding there on
// every frame, and is never set narrower than its own width.
func TestLabelledWholeStacksBeforeTheLeadWraps(t *testing.T) {
	name := NewLabel("Made when remote access is turned on")
	buttons := newSpot(240, 28)
	l := NewLabelled(name, buttons)
	l.Whole = true
	fr := &frame{child: l, size: geom.Sz(900, 300)}
	w, run := stage(t, fr)
	u := stageUI(t, w, run)
	th := u.Theme()
	// The lead's own width, as a row sets it.
	alone := NewLabel(name.Text)
	w2, run2 := stage(t, &frame{child: Row(alone), size: geom.Sz(900, 300)})
	box, _ := stageUI(t, w2, run2).Bounds(alone)
	own := box.Size().W
	if l.Stacked() {
		t.Fatal("stacked at 900")
	}
	gap := LabelledGap.Get(th)
	run(30)
	lead, _ := u.Bounds(name)
	if lead.Size().W < own {
		t.Fatalf("at 900 the lead is %v wide, narrower than its own %v", lead.Size().W, own)
	}
	// Just too narrow for the lead whole, though far wider than Room.
	tight := own + gap + 240 - 20
	if tight-gap-240 < LabelledRoom.Get(th) {
		t.Fatalf("the lead %v is too short for this test", own)
	}
	fr.size = geom.Sz(tight, 300)
	u.Invalidate()
	for i := range 60 {
		run(1)
		lead, _ = u.Bounds(name)
		if l.Stacked() && lead.Size().W < own-0.01 {
			t.Fatalf("frame %d: the lead set %v wide, narrower than its own %v", i, lead.Size().W, own)
		}
	}
	if !l.Stacked() {
		t.Fatalf("at %v, the lead %v wide beside a 240 control is not stacked", tight, own)
	}
	ctl, _ := u.Bounds(buttons)
	if ctl.Min.X != 0 || ctl.Min.Y < lead.Max.Y {
		t.Fatalf("stacked, the lead %v and the control %v, want the control under it", lead, ctl)
	}
	fr.size = geom.Sz(own+gap+240+20, 300)
	u.Invalidate()
	run(60)
	if l.Stacked() {
		t.Fatal("room enough again, and still stacked")
	}
}
