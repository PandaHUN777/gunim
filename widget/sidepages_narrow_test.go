package widget

import (
	"testing"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/input"
)

// stageSideAt is stageSide in a frame w wide, which the test may change.
func stageSideAt(t *testing.T, w float32) (*SidePages, *frame, *gunim.Window, *gunim.UI, func(int)) {
	t.Helper()
	s := NewSidePages(newSpot(100, 30))
	s.SetItems(sideItems(), nil)
	s.SetSelected("head", nil)
	s.Show(newSpot(400, 300), "head", nil)
	fr := &frame{child: s, size: geom.Sz(w, 600)}
	win, run := stage(t, fr)
	return s, fr, win, stageUI(t, win, run), run
}

// sideBoxes are where the list and the page stand, in the side pages,
// which stand at the window's corner. The half slid out of sight is laid
// out but not drawn, so a drawn box would leave it out.
func sideBoxes(t *testing.T, s *SidePages, _ *gunim.UI) (list, page geom.Rect) {
	t.Helper()
	if !s.laid {
		t.Fatal("the side pages not laid out")
	}
	return s.listBox, s.pageBox
}

// watchSlide runs frames and checks, on every one, that the page and the
// list move only toward where they go, never jumping, the list never
// over the page, and returns where they rest.
func watchSlide(t *testing.T, s *SidePages, u *gunim.UI, run func(int), what string, frames int) (list, page geom.Rect) {
	t.Helper()
	list, page = sideBoxes(t, s, u)
	lastPage := page.Min.X
	dir := float32(0)
	for i := range frames {
		run(1)
		l, p := sideBoxes(t, s, u)
		if l.Max.X > p.Min.X+0.01 && l.Min.X < p.Min.X-0.01 && s.narrow.Value() > 0.999 {
			t.Fatalf("%s, frame %d: the list %v runs under the page at %v", what, i, l, p.Min.X)
		}
		step := p.Min.X - lastPage
		if abs32(step) > 140 {
			t.Fatalf("%s, frame %d: the page jumped %v, to %v", what, i, step, p.Min.X)
		}
		if dir == 0 && abs32(step) > 0.5 {
			dir = step
		}
		// A spring may pass its mark a little as it settles, never far.
		if dir*step < 0 && abs32(step) > 3 {
			t.Fatalf("%s, frame %d: the page turned back by %v", what, i, step)
		}
		lastPage = p.Min.X
		list, page = l, p
	}
	return list, page
}

// At 480 wide the list takes the whole width and the page waits out of
// sight; picking a row slides its page in over the list, under a bar
// with a back button, and Escape slides it off again, on every frame.
func TestSidePagesNarrowAt480(t *testing.T) {
	s, _, w, u, run := stageSideAt(t, 480)
	if !s.Narrow() {
		t.Fatal("not narrow at 480")
	}
	list, page := sideBoxes(t, s, u)
	if list.Min.X != 0 || list.Size().W != 480 || page.Min.X < 480 {
		t.Fatalf("at first, the list %v and the page %v, want the list the whole width and the page out of sight", list, page)
	}
	if s.PageOpen() {
		t.Fatal("open at first")
	}
	var picked Key
	s.OnSelect = func(k Key, u *gunim.UI) gunim.Intent {
		picked = k
		s.Show(newSpot(400, 300), k, u)
		return nil
	}
	c := rowBox(t, s, u, "c")
	click(w, c.Center().X, c.Center().Y)
	list, page = watchSlide(t, s, u, run, "opening", 60)
	if picked != "c" || !s.PageOpen() {
		t.Fatalf("picked %q, open %v", picked, s.PageOpen())
	}
	if abs32(page.Min.X) > 0.01 || page.Size().W != 480 || list.Max.X > 0.01 {
		t.Fatalf("open, the list %v and the page %v, want the page the whole width over it", list, page)
	}
	top, _ := u.Bounds(s.top)
	if page.Min.Y < top.Max.Y-0.01 || top.Min.Y < -0.01 || s.heading.Text != "Logs" {
		t.Fatalf("the bar %v over the page at %v says %q, want it over the page saying Logs", top, page.Min.Y, s.heading.Text)
	}
	if !s.TakesBack() || u.Focused() != s.back {
		t.Fatalf("open, takes Back %v, the keyboard on %T", s.TakesBack(), u.Focused())
	}
	w.Input(input.KeyPress{Key: input.KeyEscape})
	list, page = watchSlide(t, s, u, run, "closing", 60)
	if s.PageOpen() || list.Min.X != 0 || page.Min.X < 480-0.01 {
		t.Fatalf("closed, the list %v and the page %v, want the list back", list, page)
	}
	if u.Focused() != s.list {
		t.Fatalf("closed, the keyboard on %T, want the list", u.Focused())
	}
	run(30)
	if !w.Still() {
		t.Fatal("still asking for frames at rest")
	}
}

// Going from wide to narrow glides the list off and the page shown over
// it, its bar coming in, on every frame; going wide again glides both
// back beside each other.
func TestSidePagesGoNarrowAndBack(t *testing.T) {
	s, fr, w, u, run := stageSideAt(t, 800)
	list, page := sideBoxes(t, s, u)
	if s.Narrow() || list.Size().W != 280 || page.Min.X < 280 {
		t.Fatalf("at 800, narrow %v, the list %v, the page %v", s.Narrow(), list, page)
	}
	wide := page.Min.X
	fr.size = geom.Sz(480, 600)
	u.Invalidate()
	list, page = watchSlide(t, s, u, run, "going narrow", 60)
	if !s.Narrow() || abs32(page.Min.X) > 0.01 || page.Size().W != 480 || list.Max.X > 0.01 {
		t.Fatalf("narrow, the list %v and the page %v, want the page shown kept in sight over it", list, page)
	}
	fr.size = geom.Sz(800, 600)
	u.Invalidate()
	list, page = watchSlide(t, s, u, run, "going wide", 60)
	if s.Narrow() || list.Min.X != 0 || list.Size().W != 280 || abs32(page.Min.X-wide) > 0.01 {
		t.Fatalf("wide again, the list %v and the page %v", list, page)
	}
	run(30)
	if !w.Still() {
		t.Fatal("still asking for frames at rest")
	}
}
