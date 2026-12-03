package widget

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/paint"
)

// rowTipShown reports whether the tooltip of a row's words is open.
func rowTipShown(r *sideRow) bool { return r.words.tip.tip.popup != nil }

// A cut title's tooltip goes as the pointer moves off the words onto
// one of the row's buttons, so only the button's tooltip shows.
func TestSidePagesTitleTipGoesOnAButton(t *testing.T) {
	s, w, u, run := stageSide(t)
	items := sideItems()
	items[3].Title = strings.Repeat("a very long profile name ", 6)
	s.SetItems(items, u)
	run(30)
	r := rowOfSide(t, s, "a")
	words, _ := u.Bounds(r.words)
	w.Input(input.PointerMove{Pos: words.Center(), Time: time.Now()})
	run(90)
	if !rowTipShown(r) {
		t.Fatal("no tooltip for the cut title as the pointer rests on it")
	}
	eye, _ := u.Bounds(r.buttons[1])
	w.Input(input.PointerMove{Pos: eye.Center(), Time: time.Now()})
	run(1)
	if rowTipShown(r) {
		t.Fatal("the title's tooltip stays as the pointer moves onto a button")
	}
	run(90)
	if rowTipShown(r) || r.buttons[1].tip.popup == nil {
		t.Fatalf("over the button: title tip %v, button tip %v; want the button's alone",
			rowTipShown(r), r.buttons[1].tip.popup != nil)
	}
}

// wordsEdges are where the words of the row with key k start and end.
func wordsEdges(t *testing.T, s *SidePages, u *gunim.UI, k Key) (start, end float32) {
	t.Helper()
	b, ok := u.Bounds(rowOfSide(t, s, k).words)
	if !ok {
		t.Fatalf("the words of %q not laid out", k)
	}
	return b.Min.X, b.Max.X
}

// slidesTo checks, on every frame, that v moves only one way, from was
// toward to, by no more than step a frame, and that it ends at to.
func slidesTo(t *testing.T, run func(int), what string, was, to float32, v func() float32) {
	t.Helper()
	const step = 6
	up := to > was
	for i := range 90 {
		run(1)
		now := v()
		if (up && now < was-0.01) || (!up && now > was+0.01) || abs32(now-was) > step {
			t.Fatalf("frame %d: %s at %v from %v, on the way to %v", i, what, now, was, to)
		}
		was = now
	}
	if abs32(was-to) > 0.5 {
		t.Fatalf("%s rests at %v, want %v", what, was, to)
	}
}

// A button added to a row grows in, and one taken away shrinks out: the
// words make room for it and take it back on every frame. An icon taken
// away shrinks out, the words gliding into its place, and comes back
// the same way.
func TestSidePagesPartsGrowInAndShrinkOut(t *testing.T) {
	s, _, u, run := stageSide(t)
	items := sideItems()
	star, _ := u.Bounds(rowOfSide(t, s, "a").buttons[0])
	gap, size := float32(8), star.Size().W
	_, end := wordsEdges(t, s, u, "b")
	b := rowOfSide(t, s, "b")
	if len(b.buttons) != 0 {
		t.Fatal("row b has buttons to start with")
	}
	items[4].Buttons = []SideButton{{Icon: icon.Trash, Tooltip: "Remove it"}}
	s.SetItems(items, u)
	slidesTo(t, run, "the words' end as a button comes", end, end-gap-size, func() float32 { _, e := wordsEdges(t, s, u, "b"); return e })

	items[4].Buttons = nil
	s.SetItems(items, u)
	_, now := wordsEdges(t, s, u, "b")
	slidesTo(t, run, "the words' end as the button goes", now, end, func() float32 { _, e := wordsEdges(t, s, u, "b"); return e })

	start, _ := wordsEdges(t, s, u, "b")
	inset := rowBox(t, s, u, "b").Min.X + 10
	items[4].Icon = nil
	s.SetItems(items, u)
	slidesTo(t, run, "the words' start as the icon goes", start, inset, func() float32 { st, _ := wordsEdges(t, s, u, "b"); return st })
	if _, ok := u.Bounds(b.icon); ok {
		t.Fatal("the icon taken away is still in the row")
	}
	items[4].Icon = icon.SquareTerminal
	s.SetItems(items, u)
	slidesTo(t, run, "the words' start as the icon comes back", inset, start, func() float32 { st, _ := wordsEdges(t, s, u, "b"); return st })
}

// A row with no badge has one gap between its words and its buttons, and
// a badge arriving widens it as it grows.
func TestSidePagesNoBadgeNoGap(t *testing.T) {
	s, _, u, run := stageSide(t)
	a := rowOfSide(t, s, "a")
	_, end := wordsEdges(t, s, u, "a")
	star, _ := u.Bounds(a.buttons[0])
	if got := star.Min.X - end; abs32(got-8) > 0.5 {
		t.Fatalf("%v between the words and the first button with no badge, want 8", got)
	}
	items := sideItems()
	items[3].Badge = "default"
	s.SetItems(items, u)
	// On every frame the words only ever give up room, a little on the
	// first and never more than a quarter of the whole in one, and the
	// star, right of the badge, never moves.
	ends := make([]float32, 1, 121)
	ends[0] = end
	for i := range 120 {
		run(1)
		_, now := wordsEdges(t, s, u, "a")
		if was := ends[len(ends)-1]; now > was+0.01 || (i == 0 && was-now > 6) {
			t.Fatalf("frame %d: the words end at %v, from %v", i, now, was)
		}
		if b, _ := u.Bounds(a.buttons[0]); abs32(b.Min.X-star.Min.X) > 0.01 {
			t.Fatalf("frame %d: the star moved to %v from %v", i, b.Min.X, star.Min.X)
		}
		ends = append(ends, now)
	}
	rest := ends[len(ends)-1]
	for i := 1; i < len(ends); i++ {
		if step := ends[i-1] - ends[i]; step > (end-rest)/4 {
			t.Fatalf("frame %d: the words lost %v of %v in one frame", i-1, step, end-rest)
		}
	}
	bdg, _ := u.Bounds(a.badge)
	if got := bdg.Min.X - rest; abs32(got-8) > 0.5 {
		t.Fatalf("%v between the words and the badge, want 8", got)
	}
}

// iconInk is the colour of the first icon painted in the row with key k.
func iconInk(t *testing.T, w *gunim.Window, s *SidePages, u *gunim.UI, k Key) color.NRGBA {
	t.Helper()
	box := rowBox(t, s, u, k)
	for _, op := range w.Offscreen().Ops() {
		if op, ok := op.(*paint.MaskOp); ok && box.Contains(op.Transform.Apply(op.Rect.Center())) {
			return op.Color
		}
	}
	t.Fatalf("no icon painted in row %q", k)
	return color.NRGBA{}
}

// An icon's ink changed fades from the old colour to the new on every
// frame.
func TestSidePagesInkFades(t *testing.T) {
	s, w, u, run := stageSide(t)
	th := u.Theme()
	items := sideItems()
	items[5].Ink = ToastSuccessInk
	s.SetItems(items, u)
	run(120)
	from, to := ToastSuccessInk.Get(th), ToastErrorInk.Get(th)
	if got := iconInk(t, w, s, u, "c"); got != from {
		t.Fatalf("the icon is %v, want %v", got, from)
	}
	far := func(c color.NRGBA) float32 {
		d := func(a, b uint8) float32 { return float32(max(a, b) - min(a, b)) }
		return (d(c.R, to.R) + d(c.G, to.G) + d(c.B, to.B)) / (d(from.R, to.R) + d(from.G, to.G) + d(from.B, to.B))
	}
	items[5].Ink = ToastErrorInk
	s.SetItems(items, u)
	was := float32(1)
	for i := range 60 {
		run(1)
		v := far(iconInk(t, w, s, u, "c"))
		if v > was+0.01 || (i == 0 && v < 0.5) {
			t.Fatalf("frame %d: the icon %v of the way from red, was %v", i, v, was)
		}
		was = v
	}
	if was > 0.01 {
		t.Fatalf("the icon rests %v of the way from red", was)
	}
}

// A whole row taken away squashes and fades with its parts standing
// still: on every frame its icon, words and buttons keep the x in the
// row and the width they had, as the list slides the row out whole.
func TestSidePagesRowLeavesWithPartsStill(t *testing.T) {
	s, _, u, run := stageSide(t)
	a := rowOfSide(t, s, "a")
	parts := []gunim.Node{a.icon, a.words, a.buttons[0], a.buttons[1]}
	names := []string{"icon", "words", "star", "eye"}
	// x is where p starts in the row, and the row's own box.
	x := func(p gunim.Node) (geom.Rect, bool) {
		b, ok := u.Bounds(p)
		in, _ := u.Bounds(a)
		return b.Add(geom.Pt(-in.Min.X, 0)), ok
	}
	rest := make([]geom.Rect, len(parts))
	for i, p := range parts {
		rest[i], _ = x(p)
	}
	items := sideItems()
	s.SetItems(slices.Delete(slices.Clone(items), 3, 4), u)
	frames := 0
	for i := range 90 {
		run(1)
		if !u.Holds(a) {
			break
		}
		frames++
		for j, p := range parts {
			b, ok := x(p)
			if !ok {
				continue
			}
			if abs32(b.Min.X-rest[j].Min.X) > 0.01 || abs32(b.Size().W-rest[j].Size().W) > 0.01 {
				t.Fatalf("frame %d: the %s at x %v, %v wide; it stood at x %v, %v wide",
					i, names[j], b.Min.X, b.Size().W, rest[j].Min.X, rest[j].Size().W)
			}
		}
	}
	if frames < 3 {
		t.Fatalf("the row left in %d frames, want it to squash out", frames)
	}
	if u.Holds(a) {
		t.Fatal("the row taken away never left")
	}
}

// A focused button taken from a row hands the focus to the row's
// nearest button left, and with none left, to the list.
func TestSidePagesFocusStaysAsAButtonGoes(t *testing.T) {
	s, _, u, run := stageSide(t)
	a := rowOfSide(t, s, "a")
	star, eye := a.buttons[0], a.buttons[1]
	u.Focus(eye)
	items := sideItems()
	items[3].Buttons = items[3].Buttons[:1]
	s.SetItems(items, u)
	if got := u.Focused(); got != star {
		t.Fatalf("focus on %T once the eye is taken away, want the star", got)
	}
	run(60)
	if got := u.Focused(); got != star {
		t.Fatalf("focus on %T once the eye is gone, want the star", got)
	}
	items[3].Buttons = nil
	s.SetItems(items, u)
	run(60)
	if got := u.Focused(); got != s.list {
		t.Fatalf("focus on %T once the row has no button, want the list", got)
	}
}
