package widget

import (
	"slices"
	"testing"

	"github.com/marrasen/gunim/access"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
)

// The selection's fill and the keyboard's mark stay on their row, on
// every frame, while a row above it grows in and then shrinks out.
func TestSidePagesFillAndMarkStayOnTheirRow(t *testing.T) {
	s, w, u, run := stageSide(t)
	s.SetSelected("c", u)
	u.Focus(s.list)
	run(2)
	key(w, run, input.KeyEnd, 0)
	if k, _ := s.list.Cursor(); k != "c" {
		t.Fatalf("cursor on %q, want c", k)
	}
	run(60)
	items := sideItems()
	more := slices.Insert(slices.Clone(items), 5,
		SideItem{Key: "new", Title: "Anna", Icon: icon.User, Indent: 1})
	check := func(what string) {
		t.Helper()
		for i := range 40 {
			run(1)
			y := s.list.rows["c"].y.Value()
			if d := s.list.sel.Value().Min.Y - y; abs32(d) > 0.5 {
				t.Fatalf("%s, frame %d: the fill is %v px off its row", what, i, d)
			}
			if d := s.list.mark.Value().Min.Y - y; abs32(d) > 0.5 {
				t.Fatalf("%s, frame %d: the mark is %v px off its row", what, i, d)
			}
		}
	}
	s.SetItems(more, u)
	check("a row growing in above")
	s.SetItems(items, u)
	check("a row shrinking out above")
}

// accessNamed gathers the nodes named name under n.
func accessNamed(n *access.Node, name string, out *[]*access.Node) {
	if n == nil {
		return
	}
	if n.Name == name {
		*out = append(*out, n)
	}
	for _, c := range n.Children {
		accessNamed(c, name, out)
	}
}

// accessOffscreen lists the nodes under n that stand wholly outside 0..w.
func accessOffscreen(n *access.Node, w float32, out *[]*access.Node) {
	if n == nil {
		return
	}
	if n.Bounds.Size().W > 0 && (n.Bounds.Max.X <= 0 || n.Bounds.Min.X >= w) {
		*out = append(*out, n)
	}
	for _, c := range n.Children {
		accessOffscreen(c, w, out)
	}
}

// Narrow at 480, with the list shown and with a page open, Tab and the
// screen reader reach only what is on the screen: the half slid off is
// left out of both.
func TestSidePagesNarrowReachesOnlyWhatShows(t *testing.T) {
	s, _, w, u, run := stageSideAt(t, 480)
	run(30)
	check := func(what string) {
		t.Helper()
		var off []*access.Node
		accessOffscreen(w.Access().Root, 480, &off)
		for _, n := range off {
			t.Errorf("%s: %q (%v) is in the screen reader's tree at %v, off the screen", what, n.Name, n.Role, n.Bounds)
		}
		for i := range 30 {
			key(w, run, input.KeyTab, 0)
			f := u.Focused()
			if b, ok := u.Bounds(f); ok && (b.Max.X <= 0 || b.Min.X >= 480) {
				t.Fatalf("%s: Tab %d put the keyboard on %T at %v, off the screen", what, i+1, f, b)
			}
		}
	}
	var backs []*access.Node
	accessNamed(w.Access().Root, "Back", &backs)
	if len(backs) > 0 {
		t.Errorf("list shown: Back is in the screen reader's tree at %v", backs[0].Bounds)
	}
	u.Focus(s.list)
	run(1)
	check("list shown")

	s.list.SetSelected("c", u)
	s.SetPageOpen(true, u)
	u.Focus(s.back)
	run(60)
	check("page open")
}

// Narrow, a page the app opens itself, as for a button on the list,
// takes the keyboard to Back, as a picked row's does, and going back
// puts the keyboard on the row whose page it was.
func TestSidePagesAnAppOpenedPageTakesTheKeyboard(t *testing.T) {
	s, _, w, u, run := stageSideAt(t, 480)
	u.Focus(s.list)
	run(30)
	s.SetSelected("b", u)
	s.Show(newSpot(400, 300), "b", u)
	s.SetPageOpen(true, u)
	run(60)
	if u.Focused() != s.back {
		t.Fatalf("opened by the app, the keyboard on %T, want Back", u.Focused())
	}
	w.Input(input.KeyPress{Key: input.KeyEscape})
	run(60)
	if u.Focused() != s.list {
		t.Fatalf("back, the keyboard on %T, want the list", u.Focused())
	}
	if k, _ := s.list.Cursor(); k != "b" {
		t.Fatalf("back, the list's cursor on %q, want the row whose page it was, b", k)
	}
}

// Narrow, a page the app opens while the keyboard is outside the side
// pages leaves the keyboard where it is.
func TestSidePagesAnAppOpenedPageLeavesOtherFocus(t *testing.T) {
	s := NewSidePages(nil)
	s.SetItems(sideItems(), nil)
	other := NewButton("Elsewhere")
	col := Column(s, other).Grow(s, 1)
	col.Cross = CrossStretch
	w, run := stage(t, &frame{child: col, size: geom.Sz(480, 600)})
	u := stageUI(t, w, run)
	u.Focus(other)
	run(30)
	s.SetSelected("b", u)
	s.SetPageOpen(true, u)
	run(60)
	if u.Focused() != other {
		t.Fatalf("the keyboard outside the side pages moved to %T", u.Focused())
	}
	s.SetPageOpen(false, u)
	run(60)
	if u.Focused() != other {
		t.Fatalf("closing, the keyboard outside the side pages moved to %T", u.Focused())
	}
}

// List.SetCursor puts the cursor on a row, and its mark, shown, glides
// there.
func TestListSetCursorGlides(t *testing.T) {
	s, w, u, run := stageSide(t)
	u.Focus(s.list)
	run(2)
	key(w, run, input.KeyHome, 0)
	run(30)
	from := s.list.mark.Value()
	s.list.SetCursor("c", u)
	if k, _ := s.list.Cursor(); k != "c" {
		t.Fatalf("cursor on %q, want c", k)
	}
	// The frame after lays the glide out, and the one after that moves.
	run(2)
	mid := s.list.mark.Value()
	if mid == from {
		t.Fatal("the mark did not move")
	}
	to := s.list.slots["c"]
	if abs32(mid.Min.Y-to[0]) < 0.5 {
		t.Fatal("the mark jumped to the row")
	}
	run(60)
	if got := s.list.mark.Value().Min.Y; abs32(got-to[0]) > 0.5 {
		t.Fatalf("the mark rests at %v, want %v", got, to[0])
	}
	s.list.SetCursor("nobody", u)
	if k, _ := s.list.Cursor(); k != "c" {
		t.Fatalf("a key not in the list moved the cursor to %q", k)
	}
}

// Narrow, a page put in place of the one holding the keyboard, as for a
// button on a page that opens another row's, takes the keyboard to Back
// rather than leave it on a button sliding away.
func TestSidePagesANewPageTakesTheKeyboardFromTheOld(t *testing.T) {
	s, _, _, u, run := stageSideAt(t, 480)
	run(10)
	open := NewButton("Open")
	s.SetSelected("b", u)
	s.Show(open, "b", u)
	s.SetPageOpen(true, u)
	run(60)
	u.Focus(open)
	run(2)
	s.SetSelected("c", u)
	s.Show(newSpot(400, 300), "c", u)
	run(60)
	if u.Focused() != s.back {
		t.Fatalf("the page holding the keyboard went, and the keyboard is on %T, want Back", u.Focused())
	}
}

// Going narrow with the keyboard on the list, the page shown slides over
// the list and the keyboard goes with it to Back; going wide again, Back
// hides and the keyboard comes back to the list, on the row whose page
// shows.
func TestSidePagesResizingKeepsTheKeyboardOnWhatShows(t *testing.T) {
	s, fr, _, u, run := stageSideAt(t, 800)
	s.SetSelected("b", u)
	s.Show(newSpot(400, 300), "b", u)
	u.Focus(s.list)
	run(30)
	fr.size = geom.Sz(480, 600)
	u.Invalidate()
	run(60)
	if u.Focused() != s.back {
		t.Fatalf("gone narrow, the keyboard on %T, want Back", u.Focused())
	}
	fr.size = geom.Sz(800, 600)
	u.Invalidate()
	run(60)
	if u.Focused() != s.list {
		t.Fatalf("gone wide, the keyboard on %T, want the list", u.Focused())
	}
	if k, _ := s.list.Cursor(); k != "b" {
		t.Fatalf("gone wide, the list's cursor on %q, want b", k)
	}
}
