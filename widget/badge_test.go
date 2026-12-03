package widget

import (
	"testing"

	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/paint"
)

// A badge's new words fade in as the old fade out, its width glides from
// the old words' to the new, its colour fades, and what stands after it
// in a row keeps beside it: on every frame, from a change made in the
// middle of another.
func TestBadgeTextFades(t *testing.T) {
	b := NewBadge("Off")
	b.Ink = SideFaint
	after := newSpot(20, 10)
	w, run := stage(t, &frame{child: Row(newSpot(40, 10), b, after), size: geom.Sz(400, 100)})
	u := stageUI(t, w, run)
	th := u.Theme()
	box := func() geom.Rect { r, _ := u.Bounds(b); return r }
	texts := func() (alphas []float32) {
		for _, op := range paintedIn(b, box().Size(), th) {
			if tx, ok := op.(*paint.TextOp); ok {
				alphas = append(alphas, float32(tx.Color.A)/255)
			}
		}
		return alphas
	}
	keepsBeside := func(i int) {
		t.Helper()
		if d := after.at.X - (box().Max.X + Gap.Get(th)); abs32(d) > 0.01 {
			t.Fatalf("frame %d: what stands after the badge is %v from its end, want beside it", i, d)
		}
	}
	off := box().Size().W
	if a := texts(); len(a) != 1 {
		t.Fatalf("at rest the badge paints %d texts, want 1", len(a))
	}
	// A change on its way, half done, before the change watched.
	b.Text = "Wait"
	u.Invalidate()
	run(3)
	b.Text, b.Ink = "On · 2 in", Accent
	u.Invalidate()
	from := box().Size().W
	wasW, two := from, false
	for i := range 90 {
		run(1)
		keepsBeside(i)
		w := box().Size().W
		// A spring may pass its mark a little as it settles, never far.
		if w < wasW-0.5 || w-wasW > 0.3*(70-off) {
			t.Fatalf("frame %d: the badge %v wide, from %v", i, w, wasW)
		}
		wasW = w
		a := texts()
		if c := b.swap.drawn; i == 2 && (c == Accent.Get(th) || c == SideFaint.Get(th)) {
			t.Fatalf("frame 2: the badge drawn in %v, want on its way between the two colours", c)
		}
		if len(a) == 2 {
			two = true
		} else if len(a) > 2 {
			t.Fatalf("frame %d: %d texts drawn, want two at most", i, len(a))
		}
	}
	if !two {
		t.Fatal("the old words never faded out under the new")
	}
	b2 := NewBadge("On · 2 in")
	b2.Ink = Accent
	stage(t, &frame{child: b2, size: geom.Sz(400, 100)})
	if want := b2.swap.size.Value().W; abs32(wasW-want) > 0.01 || wasW <= from {
		t.Fatalf("the badge rests %v wide, want %v as the new words, wider than %v", wasW, want, from)
	}
	if got, want := b.swap.drawn, Accent.Get(th); got != want {
		t.Fatalf("the badge rests in %v, want %v", got, want)
	}
	if a := texts(); len(a) != 1 || a[0] < 0.99 {
		t.Fatalf("at rest the badge paints %v, want the new words whole", a)
	}
	run(30)
	if !w.Still() {
		t.Fatal("still asking for frames at rest")
	}

	// Changed on every frame, as a count, it always shows its newest
	// words, over one other text at most, and rests on the last.
	for i := range 60 {
		b.Text = string(rune('a'+i%26)) + " jobs"
		u.Invalidate()
		run(1)
		if b.swap.now != b.Text {
			t.Fatalf("frame %d: fading in %q, want the newest words %q", i, b.swap.now, b.Text)
		}
		if a := texts(); len(a) > 2 {
			t.Fatalf("frame %d: %d texts drawn, want two at most", i, len(a))
		}
	}
	run(60)
	if a := texts(); len(a) != 1 || a[0] < 0.99 {
		t.Fatalf("at rest after a count the badge paints %v, want its last words whole", a)
	}
}
