package gunim

import (
	"testing"

	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/paint"
)

// reachStage mounts two apartRows, each with a steadyLeaf in it, and lets the window settle with nothing moving.
func reachStage(t *testing.T) (w *Window, a, b apartRow, leafA *steadyLeaf) {
	t.Helper()
	w = newTestWindow()
	a, b = apartRow{&steadyRow{key: 1, ok: true, colour: rowBlue}}, apartRow{&steadyRow{key: 1, ok: true, colour: rowBlue}}
	leafA = &steadyLeaf{}
	w.ui.Insert(w.ui.Root(), a)
	w.ui.Insert(w.ui.Root(), b)
	w.ui.Insert(a, leafA)
	w.ui.Insert(b, &steadyLeaf{})
	run(w, 5)
	return w, a, b, leafA
}

// drawnIn runs do and one frame, and reports which rows that frame painted.
func drawnIn(w *Window, a, b apartRow, do func()) (aDrawn, bDrawn bool) {
	run(w, 3)
	pa, pb := a.painted, b.painted
	do()
	run(w, 1)
	return a.painted != pa, b.painted != pb
}

func TestMountingMovingAndRemovingANodeCarriesTheRowsElsewhere(t *testing.T) {
	w, a, b, leafA := reachStage(t)
	u := w.ui
	extra := &steadyLeaf{}
	if aDrawn, bDrawn := drawnIn(w, a, b, func() { u.Insert(a, extra) }); !aDrawn || bDrawn {
		t.Errorf("a node mounted in one row: that row drawn %v, the other %v; want true, false", aDrawn, bDrawn)
	}
	if extra.painted == 0 {
		t.Error("the node mounted was not painted")
	}
	if aDrawn, bDrawn := drawnIn(w, a, b, func() { u.Insert(u.Root(), extra) }); !aDrawn || bDrawn {
		t.Errorf("a node moved out of one row: that row drawn %v, the other %v; want true, false", aDrawn, bDrawn)
	}
	if aDrawn, bDrawn := drawnIn(w, a, b, func() { u.Insert(b, extra) }); aDrawn || !bDrawn {
		t.Errorf("a node moved into the other row: the first row drawn %v, the other %v; want false, true", aDrawn, bDrawn)
	}
	if aDrawn, bDrawn := drawnIn(w, a, b, func() { u.Remove(extra) }); aDrawn || !bDrawn {
		t.Errorf("a node removed from the other row: the first row drawn %v, the other %v; want false, true", aDrawn, bDrawn)
	}

	// The removed node's pixels are drawn over, and it is painted no more.
	at, ok := u.Bounds(leafA)
	if !ok {
		t.Fatal("setup: the leaf was not drawn")
	}
	painted := leafA.painted
	if aDrawn, bDrawn := drawnIn(w, a, b, func() { u.Remove(leafA) }); !aDrawn || bDrawn {
		t.Errorf("a node removed from one row: that row drawn %v, the other %v; want true, false", aDrawn, bDrawn)
	}
	if d := w.Offscreen().Damage(); !covers(d, at) {
		t.Errorf("the frame redrew %v, which leaves the removed node at %v on screen", d, at)
	}
	run(w, 3)
	if leafA.painted != painted {
		t.Error("the removed node was painted again")
	}
}

func TestOpeningAndClosingAPopupCarriesTheRowsElsewhere(t *testing.T) {
	w, a, b, leafA := reachStage(t)
	u := w.ui
	var pop *Popup
	open := func() { pop = u.OpenPopup(leafA, newMenu(), PopupOptions{Anchor: geom.Rect{Max: geom.Pt(20, 20)}}) }
	if aDrawn, bDrawn := drawnIn(w, a, b, open); !aDrawn || bDrawn {
		t.Errorf("a popup opened from one row: that row drawn %v, the other %v; want true, false", aDrawn, bDrawn)
	}
	if len(u.popups) != 1 || u.popups[0].dw == nil {
		t.Fatal("the popup's window did not open")
	}
	if aDrawn, bDrawn := drawnIn(w, a, b, func() { pop.Close() }); !aDrawn || bDrawn {
		t.Errorf("a popup closed: its opener's row drawn %v, the other %v; want true, false", aDrawn, bDrawn)
	}
	// The window under the popup drew the same, so it redraws nothing.
	if d := w.Offscreen().Damage(); !d.Empty() {
		t.Errorf("closing the popup redrew %v of the window, want nothing", d)
	}
	// The content still fades out in its own window, and the row elsewhere stays carried.
	if len(u.popups) != 1 {
		t.Fatal("the popup closed with no exit")
	}
	pb := b.painted
	run(w, 120)
	if len(u.popups) != 0 {
		t.Error("the popup's window stayed open after its content left")
	}
	if b.painted != pb {
		t.Errorf("the row elsewhere was painted %d times as the popup left, want none", b.painted-pb)
	}
}

// covers reports whether outer holds all of inner.
func covers(outer, inner geom.Rect) bool {
	return outer.Min.X <= inner.Min.X && outer.Min.Y <= inner.Min.Y && outer.Max.X >= inner.Max.X && outer.Max.Y >= inner.Max.Y
}

// countBar is a title bar that counts its paints.
type countBar struct {
	title   string
	painted int
}

func (b *countBar) SetTitle(title string) { b.title = title }
func (b *countBar) Layout(c Constraints, _ Frame, _ Children) geom.Size {
	return geom.Sz(c.Max.W, 30)
}
func (b *countBar) Paint(*paint.Painter, Frame, geom.Size, Children) { b.painted++ }

func TestANewTitleDrawsTheTitleBarAndCarriesTheRows(t *testing.T) {
	w := newTestWindow()
	u := w.ui
	bar := &countBar{}
	u.giveTitleBar(bar)
	a, b := apartRow{&steadyRow{key: 1, ok: true, colour: rowBlue}}, apartRow{&steadyRow{key: 1, ok: true, colour: rowBlue}}
	u.Insert(u.Root(), a)
	u.Insert(u.Root(), b)
	run(w, 5)
	painted := bar.painted
	if aDrawn, bDrawn := drawnIn(w, a, b, func() { u.SetTitle("Song •") }); aDrawn || bDrawn {
		t.Errorf("a new title drew the rows: %v and %v, want both carried", aDrawn, bDrawn)
	}
	if bar.title != "Song •" || bar.painted == painted {
		t.Errorf("the title bar holds %q and was painted %d times since, want the new title painted", bar.title, bar.painted-painted)
	}
}
