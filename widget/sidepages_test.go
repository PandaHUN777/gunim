package widget

import (
	"image/color"
	"slices"
	"testing"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/access"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/paint"
)

// sideItems are a head, a group with a + and two rows that move, and a
// row with a badge and two buttons.
func sideItems() []SideItem {
	return []SideItem{
		{Key: "head", Title: "web", Sub: "deploy@web", Icon: icon.Server, Head: true},
		{Key: "log", Title: "Connection log", Icon: icon.ScrollText, Badge: "1 problem"},
		{Key: "g", Title: "Profiles", Heading: true, Plus: "Add a profile"},
		{Key: "a", Title: "Login Shell", Icon: icon.SquareTerminal, Group: "p",
			Buttons: []SideButton{{Icon: icon.Star, Tooltip: "Make it the default"}, {Icon: icon.Eye, Tooltip: "Hide it"}}},
		{Key: "b", Title: "htop", Icon: icon.SquareTerminal, Group: "p"},
		{Key: "c", Title: "Logs", Icon: icon.Folder},
	}
}

// stageSide mounts side pages, filled and with the head's page shown
// before they are mounted, in an 800×600 window, and returns the UI.
func stageSide(t *testing.T) (*SidePages, *gunim.Window, *gunim.UI, func(int)) {
	t.Helper()
	s := NewSidePages(newSpot(100, 30))
	s.SetItems(sideItems(), nil)
	s.SetSelected("head", nil)
	s.Show(newSpot(400, 300), "head", nil)
	w, run := stage(t, &frame{child: s, size: geom.Sz(800, 600)})
	return s, w, stageUI(t, w, run), run
}

// rowBox is where the row with key k is drawn in the window.
func rowBox(t *testing.T, s *SidePages, u *gunim.UI, k Key) geom.Rect {
	t.Helper()
	n, ok := s.list.Row(k)
	if !ok {
		t.Fatalf("no row %q", k)
	}
	box, ok := u.Bounds(n)
	if !ok {
		t.Fatalf("row %q not laid out", k)
	}
	return box
}

// Rows set before mounting are there on the first frame, the head's
// page with them, and the page sits right of the list and its line.
func TestSidePagesSetBeforeMountingShowAtOnce(t *testing.T) {
	s, _, u, _ := stageSide(t)
	if got := s.list.Keys(); !slices.Equal(got, []Key{"head", "log", "g", "a", "b", "c"}) {
		t.Fatalf("rows %q", got)
	}
	page := s.Page().(*spot)
	if x := float32(280 + 8 + 1 + 8 + 28); page.at.X < x-0.5 || page.at.X > x+0.5 || page.at.Y != 20 {
		t.Fatalf("page drawn at %v, want right of the list and its line, inside the page's room", page.at)
	}
	if s.list.sel.Value() != geom.Rc(0, 0, 280-16, 64) {
		t.Fatalf("selection %v, want on the head at once", s.list.sel.Value())
	}
	head, log := rowBox(t, s, u, "head"), rowBox(t, s, u, "log")
	if head.Size().H != 64 || log.Size().H != 32 {
		t.Fatalf("head %v tall, row %v, want 64 and 32", head.Size().H, log.Size().H)
	}
	if heading := rowBox(t, s, u, "g"); heading.Size().H != 32+12 {
		t.Fatalf("heading %v tall, want a row and the room above it", heading.Size().H)
	}
}

// Clicking a row further down picks it: the selection glides down,
// never back past its spring's small overshoot, and its page comes up from below as the one before fades
// where it stood. Clicking a row above brings its page from above.
func TestSidePagesPickSlidesThePageByRowOrder(t *testing.T) {
	s, w, u, run := stageSide(t)
	var picked []Key
	pages := map[Key]*spot{}
	s.OnSelect = func(k Key, u *gunim.UI) gunim.Intent {
		picked = append(picked, k)
		pages[k] = newSpot(400, 300)
		s.Show(pages[k], k, u)
		return nil
	}
	old := s.Page().(*spot)
	box := rowBox(t, s, u, "b")
	click(w, box.Center().X, box.Center().Y)
	run(1)
	if !slices.Equal(picked, []Key{"b"}) || s.Selected() != "b" {
		t.Fatalf("picked %q, selected %q", picked, s.Selected())
	}
	top := float32(-1)
	lastY := float32(1e9)
	for i := range 60 {
		run(1)
		sel := s.list.sel.Value()
		if sel.Min.Y < top-1 {
			t.Fatalf("frame %d: the selection went back up, to %v from %v", i, sel.Min.Y, top)
		}
		top = sel.Min.Y
		y := pages["b"].at.Y
		if y > lastY+0.01 {
			t.Fatalf("frame %d: the page coming moved down, to %v from %v", i, y, lastY)
		}
		if i == 0 && y <= 20 {
			t.Fatalf("frame 0: the page came in at %v, not from below", y)
		}
		lastY = y
		if old.at.Y != 20 && s.pages.gone != nil {
			t.Fatalf("frame %d: the page going moved to %v", i, old.at.Y)
		}
	}
	if b := rowBox(t, s, u, "b"); s.list.sel.Value().Min.Y != b.Min.Y-rowBox(t, s, u, "head").Min.Y || lastY != 20 {
		t.Fatalf("at rest the selection is at %v, the page at %v", s.list.sel.Value(), lastY)
	}

	box = rowBox(t, s, u, "log")
	click(w, box.Center().X, box.Center().Y)
	run(2)
	if y := pages["log"].at.Y; y >= 20 {
		t.Fatalf("a row above brought its page in at %v, not from above", y)
	}
}

// A page shown again for the row shown fades in where it stands.
func TestSidePagesAPageBuiltAgainFadesInPlace(t *testing.T) {
	s, _, u, run := stageSide(t)
	again := newSpot(400, 300)
	s.Show(again, "head", u)
	for i := range 30 {
		run(1)
		if again.at.Y != 20 {
			t.Fatalf("frame %d: the page built again drawn at %v, want where it stands", i, again.at)
		}
	}
}

// A heading cannot be picked; its + runs OnPlus with its key, and a
// row's button OnButton with its key and place.
func TestSidePagesHeadingsPlusAndButtons(t *testing.T) {
	s, w, u, run := stageSide(t)
	var said []string
	s.OnSelect = func(k Key, _ *gunim.UI) gunim.Intent { said = append(said, "select "+string(k)); return nil }
	s.OnPlus = func(k Key, _ *gunim.UI) gunim.Intent { said = append(said, "plus "+string(k)); return nil }
	s.OnButton = func(k Key, i int, _ *gunim.UI) gunim.Intent {
		said = append(said, "button "+string(k)+" "+string(rune('0'+i)))
		return nil
	}
	g := rowBox(t, s, u, "g")
	click(w, g.Min.X+20, g.Max.Y-16)
	run(2)
	r := rowOfSide(t, s, "g")
	pb, _ := u.Bounds(r.plus)
	click(w, pb.Center().X, pb.Center().Y)
	run(2)
	a := rowOfSide(t, s, "a")
	eye, _ := u.Bounds(a.buttons[1])
	click(w, eye.Center().X, eye.Center().Y)
	run(2)
	if want := []string{"plus g", "button a 1"}; !slices.Equal(said, want) {
		t.Fatalf("said %q, want %q", said, want)
	}
	if s.Selected() != "head" {
		t.Fatalf("selected %q after clicks on a heading and buttons", s.Selected())
	}
}

func rowOfSide(t *testing.T, s *SidePages, k Key) *sideRow {
	t.Helper()
	r, ok := RowOf[*sideRow](s.list, k)
	if !ok {
		t.Fatalf("no row %q", k)
	}
	return r
}

// A row added grows in, a row taken away shrinks out, and the rows
// under them glide, never jumping, on every frame.
func TestSidePagesRowsGrowInAndShrinkOut(t *testing.T) {
	s, _, u, run := stageSide(t)
	items := sideItems()
	more := slices.Insert(slices.Clone(items), 4, SideItem{Key: "new", Title: "fish", Group: "p"})
	s.SetItems(more, u)
	run(1)
	lastC := rowBox(t, s, u, "c").Min.Y
	grown := float32(0)
	for i := range 60 {
		run(1)
		h := rowBox(t, s, u, "new").Size().H
		c := rowBox(t, s, u, "c").Min.Y
		if h < grown-0.1 || c < lastC-0.1 || c-lastC > 12 {
			t.Fatalf("frame %d: the new row %v tall (was %v), the row under at %v (was %v)", i, h, grown, c, lastC)
		}
		grown, lastC = h, c
	}
	if grown != 32 {
		t.Fatalf("the new row grew to %v, want 32", grown)
	}
	s.SetItems(items, u)
	for i := range 90 {
		run(1)
		c := rowBox(t, s, u, "c").Min.Y
		if c > lastC+0.1 || lastC-c > 12 {
			t.Fatalf("frame %d: as a row went, the row under moved to %v from %v", i, c, lastC)
		}
		lastC = c
	}
	if _, ok := s.list.Row("new"); ok {
		t.Fatal("the row taken away is still in the list")
	}
}

// A badge taken away shrinks and fades out on every frame, and comes
// back the same way; the row's parts are not built again.
func TestSidePagesBadgesFade(t *testing.T) {
	s, _, u, run := stageSide(t)
	r := rowOfSide(t, s, "log")
	inner := r.inner
	items := sideItems()
	items[1].Badge = ""
	s.SetItems(items, u)
	was := r.badge.shown.Value()
	for i := range 60 {
		run(1)
		v := r.badge.shown.Value()
		if v > was+0.01 || (i == 0 && v < 0.5) {
			t.Fatalf("frame %d: the badge at %v from %v", i, v, was)
		}
		was = v
	}
	if was > 0.001 || r.inner != inner {
		t.Fatalf("the badge rests at %v; parts built again: %v", was, r.inner != inner)
	}
	items[1].Badge = "2 problems"
	s.SetItems(items, u)
	for i := range 60 {
		run(1)
		v := r.badge.shown.Value()
		if v < was-0.01 || (i == 0 && v > 0.5) {
			t.Fatalf("frame %d: the badge coming back at %v from %v", i, v, was)
		}
		was = v
	}
	if was < 0.99 || r.badge.Text != "2 problems" {
		t.Fatalf("the badge rests at %v saying %q", was, r.badge.Text)
	}
	// A row that never had a badge grows its first one in the same way.
	c := rowOfSide(t, s, "c")
	inner = c.inner
	items[5].Badge = "new"
	s.SetItems(items, u)
	was = c.badge.shown.Value()
	for i := range 60 {
		run(1)
		v := c.badge.shown.Value()
		if v < was-0.01 || (i == 0 && v > 0.5) {
			t.Fatalf("frame %d: the first badge at %v from %v", i, v, was)
		}
		was = v
	}
	if was < 0.99 || c.inner != inner {
		t.Fatalf("the first badge rests at %v; parts built again: %v", was, c.inner != inner)
	}
}

// The keyboard stays on a row's button as the row's parts change: a
// first badge, a node of the app's own and another button.
func TestSidePagesKeepFocusAsARowChanges(t *testing.T) {
	s, _, u, run := stageSide(t)
	a := rowOfSide(t, s, "a")
	star := a.buttons[0]
	u.Focus(star)
	run(1)
	items := sideItems()
	items[3].Badge = "default"
	items[3].Trail = newSpot(20, 10)
	items[3].Buttons = append(items[3].Buttons, SideButton{Icon: icon.Trash, Tooltip: "Remove it"})
	s.SetItems(items, u)
	run(30)
	if got := u.Focused(); got != star {
		t.Fatalf("the keyboard is on %T, want the star button still", got)
	}
	items[3].Trail = newSpot(30, 10)
	items[3].Buttons = items[3].Buttons[:1]
	s.SetItems(items, u)
	run(30)
	if got := u.Focused(); got != star {
		t.Fatalf("after a new trail and fewer buttons the keyboard is on %T, want the star button", got)
	}
}

// rowInk is the colour of the first words painted in the row with key k.
func rowInk(t *testing.T, w *gunim.Window, s *SidePages, u *gunim.UI, k Key) color.NRGBA {
	t.Helper()
	box := rowBox(t, s, u, k)
	for _, op := range w.Offscreen().Ops() {
		if op, ok := op.(*paint.TextOp); ok && box.Contains(op.Transform.Apply(geom.Point{})) {
			return op.Color
		}
	}
	t.Fatalf("no words painted in row %q", k)
	return color.NRGBA{}
}

// A row made faint fades to the faint colour on every frame, and back.
func TestSidePagesFaintFades(t *testing.T) {
	s, w, u, run := stageSide(t)
	th := u.Theme()
	ink, faint := Ink.Get(th), SideFaint.Get(th)
	far := func(c color.NRGBA) float32 {
		d := func(a, b uint8) float32 { return float32(max(a, b) - min(a, b)) }
		return (d(c.R, faint.R) + d(c.G, faint.G) + d(c.B, faint.B)) /
			(d(ink.R, faint.R) + d(ink.G, faint.G) + d(ink.B, faint.B))
	}
	items := sideItems()
	items[5].Faint = true
	s.SetItems(items, u)
	was := float32(1)
	for i := range 60 {
		run(1)
		v := far(rowInk(t, w, s, u, "c"))
		if v > was+0.01 || (i == 0 && v < 0.5) {
			t.Fatalf("frame %d: the title %v of the way from faint, was %v", i, v, was)
		}
		was = v
	}
	if was > 0.01 {
		t.Fatalf("the faint title rests %v of the way from faint", was)
	}
	items[5].Faint = false
	s.SetItems(items, u)
	for i := range 60 {
		run(1)
		v := far(rowInk(t, w, s, u, "c"))
		if v < was-0.01 || (i == 0 && v > 0.5) {
			t.Fatalf("frame %d: the title coming back %v of the way from faint, was %v", i, v, was)
		}
		was = v
	}
	if was < 0.99 {
		t.Fatalf("the title rests %v of the way from faint", was)
	}
}

// The foot folds open under the list on every frame, the list giving it
// room, and folds shut again.
func TestSidePagesFootFolds(t *testing.T) {
	s, _, u, run := stageSide(t)
	if b, ok := u.Bounds(s.fold); ok && b.Size().H != 0 {
		t.Fatalf("the shut foot takes %v", b.Size().H)
	}
	s.SetFootShown(true, u)
	last := float32(0)
	for i := range 60 {
		run(1)
		b, _ := u.Bounds(s.fold)
		if b.Size().H < last-0.01 || b.Size().H-last > 25 {
			t.Fatalf("frame %d: the foot %v tall from %v", i, b.Size().H, last)
		}
		last = b.Size().H
	}
	if last != 30+20 || !s.FootShown() {
		t.Fatalf("the open foot is %v tall, want its child and its room", last)
	}
	s.SetFootShown(false, u)
	for i := range 60 {
		run(1)
		b, _ := u.Bounds(s.fold)
		if b.Size().H > last+0.01 {
			t.Fatalf("frame %d: the foot folding grew to %v", i, b.Size().H)
		}
		last = b.Size().H
	}
	if last != 0 {
		t.Fatalf("the shut foot takes %v", last)
	}
}

// Alt+Down moves a row of a group a place, among its group only, and a
// row with no group stays; OnReorder hears the new order.
func TestSidePagesReorderWithinAGroup(t *testing.T) {
	s, _, u, run := stageSide(t)
	var got []Key
	s.OnReorder = func(keys []Key, _ *gunim.UI) gunim.Intent { got = keys; return nil }
	u.Focus(s.list)
	s.list.cursor = "a"
	run(1)
	s.list.Handle(input.KeyPress{Key: input.KeyDown, Mods: input.ModAlt}, u)
	run(30)
	if want := []Key{"head", "log", "g", "b", "a", "c"}; !slices.Equal(got, want) {
		t.Fatalf("order %q, want %q", got, want)
	}
	got = nil
	s.list.cursor = "c"
	s.list.Handle(input.KeyPress{Key: input.KeyUp, Mods: input.ModAlt}, u)
	run(30)
	if got != nil {
		t.Fatalf("a row with no group moved: %q", got)
	}
	s.OnReorder = nil
	if g := s.list.ReorderGroup("a"); g != "" {
		t.Fatalf("with no OnReorder a row moves in group %q", g)
	}
}

// Enter picks the cursor's row, as a click does.
func TestSidePagesEnterPicks(t *testing.T) {
	s, _, u, run := stageSide(t)
	var picked Key
	s.OnSelect = func(k Key, _ *gunim.UI) gunim.Intent { picked = k; return nil }
	u.Focus(s.list)
	s.list.cursor = "c"
	s.list.Handle(input.KeyPress{Key: input.KeyEnter}, u)
	run(1)
	if picked != "c" || s.Selected() != "c" {
		t.Fatalf("Enter picked %q, selected %q", picked, s.Selected())
	}
	s.list.cursor = "g"
	s.list.Handle(input.KeyPress{Key: input.KeyEnter}, u)
	if picked != "c" || s.Selected() != "c" {
		t.Fatalf("Enter on a heading picked %q", picked)
	}
}

// A screen reader hears a heading as one, and a row by its title,
// picked or not, with the line under it and its badge.
func TestSidePagesAccess(t *testing.T) {
	s, _, _, _ := stageSide(t)
	if a := rowOfSide(t, s, "g").Access(); a.Role != access.RoleHeading || a.Name != "Profiles" {
		t.Fatalf("heading reads %+v", a)
	}
	head := rowOfSide(t, s, "head").Access()
	if head.Role != access.RoleListItem || head.Name != "web" || head.Description != "deploy@web" || head.State&access.StateSelected == 0 {
		t.Fatalf("the head reads %+v", head)
	}
	if log := rowOfSide(t, s, "log").Access(); log.Description != "1 problem" || log.State&access.StateSelected != 0 {
		t.Fatalf("the log reads %+v", log)
	}
}

// Everything it paints stays inside it, with a long title cut.
func TestSidePagesPaintsInsideItsBox(t *testing.T) {
	s, w, u, run := stageSide(t)
	items := sideItems()
	items[4].Title = "a very long profile name that cannot fit in the side at all, however wide"
	s.SetItems(items, u)
	run(60)
	if out := spills(w.Offscreen().Ops(), geom.Sz(800, 600), 3); len(out) > 0 {
		t.Fatalf("painted outside: %v", out)
	}
	title, _ := u.Bounds(rowOfSide(t, s, "b").words)
	if row := rowBox(t, s, u, "b"); title.Max.X > row.Max.X || title.Size().H > 32 {
		t.Fatalf("the long title takes %v, past its row %v", title, row)
	}
	// It fades out where it is cut, with no "…".
	row := rowBox(t, s, u, "b")
	faded := false
	for _, op := range w.Offscreen().Ops() {
		if op, ok := op.(*paint.TextOp); ok && row.Contains(op.Transform.Apply(geom.Point{})) {
			faded = faded || op.FadeTo > op.FadeFrom
		}
	}
	if !faded {
		t.Fatal("the long title is not faded where it is cut")
	}
	if got := rowOfSide(t, s, "b").tipText(u); got != items[4].Title {
		t.Fatalf("the cut title's tooltip says %q", got)
	}
	if got := rowOfSide(t, s, "c").tipText(u); got != "" {
		t.Fatalf("a title that fits has a tooltip %q", got)
	}
}

// Frames rest once nothing moves.
func TestSidePagesRest(t *testing.T) {
	_, w, _, run := stageSide(t)
	run(120)
	if !w.Still() {
		t.Fatal("still asking for frames at rest")
	}
}

// A row with an indent stands in by that many steps of [SideIndent]
// from the start: its icon, its words and their room. Once laid out, a
// row whose indent changes glides to its new place on every frame, its
// words keeping inside the row, and rests there.
func TestSidePagesIndentGlides(t *testing.T) {
	s, w, u, run := stageSide(t)
	step := SideIndent.Get(u.Theme())
	at := func(k Key) float32 {
		box, ok := u.Bounds(rowOfSide(t, s, k).words)
		if !ok {
			t.Fatalf("row %q not laid out", k)
		}
		if row := rowBox(t, s, u, k); box.Max.X > row.Max.X+0.5 {
			t.Fatalf("the words of %q run to %v, past the row's end %v", k, box.Max.X, row.Max.X)
		}
		return box.Min.X
	}
	items := sideItems()
	items[4].Indent = 1
	s2, _, u2, _ := stageSideWith(t, items)
	left := func(k Key) float32 {
		box, _ := u2.Bounds(rowOfSide(t, s2, k).words)
		return box.Min.X
	}
	if d := left("b") - left("c"); d < step-0.5 || d > step+0.5 {
		t.Fatalf("set before mounting, an indent of one stands in %v, want %v", d, step)
	}

	from := at("b")
	items = sideItems()
	items[4].Indent = 2
	s.SetItems(items, u)
	was := from
	for i := range 60 {
		run(1)
		x := at("b")
		// A spring may pass its mark a little as it settles, never far.
		if x < from-0.5 || x > from+2*step+step/4 {
			t.Fatalf("frame %d: the row is at %v, outside %v to %v", i, x, from, from+2*step)
		}
		if x-was > step {
			t.Fatalf("frame %d: the row jumped to %v from %v", i, x, was)
		}
		was = x
	}
	if d := was - from; d < 2*step-0.5 || d > 2*step+0.5 {
		t.Fatalf("the row rests %v in, want %v", d, 2*step)
	}
	run(60)
	if !w.Still() {
		t.Fatal("still asking for frames at rest")
	}
}

// stageSideWith is stageSide with items.
func stageSideWith(t *testing.T, items []SideItem) (*SidePages, *gunim.Window, *gunim.UI, func(int)) {
	t.Helper()
	s := NewSidePages(newSpot(100, 30))
	s.SetItems(items, nil)
	s.SetSelected("head", nil)
	s.Show(newSpot(400, 300), "head", nil)
	w, run := stage(t, &frame{child: s, size: geom.Sz(800, 600)})
	return s, w, stageUI(t, w, run), run
}

// A row joining under another, as a person under the share they are
// in, never draws over the row under it: on every frame as it grows in
// and as it shrinks out, the row under starts below where it ends.
func TestSidePagesAJoiningRowNeverCoversTheNext(t *testing.T) {
	s, _, u, run := stageSide(t)
	items := sideItems()
	more := slices.Insert(slices.Clone(items), 5,
		SideItem{Key: "new", Title: "Anna", Icon: icon.User, Indent: 1,
			Buttons: []SideButton{{Icon: icon.X, Tooltip: "Disconnect"}}})
	box := func(k Key) (geom.Rect, bool) {
		r, ok := s.list.rows[k]
		if !ok {
			return geom.Rect{}, false
		}
		return u.Bounds(r)
	}
	check := func(what string, frames int) {
		t.Helper()
		for i := range frames {
			run(1)
			n, ok := box("new")
			if !ok {
				continue
			}
			c, _ := box("c")
			if n.Max.Y > c.Min.Y+0.01 {
				t.Fatalf("%s, frame %d: the row ends at %v, over the row under it, which starts at %v",
					what, i, n.Max.Y, c.Min.Y)
			}
		}
	}
	s.SetItems(more, u)
	check("growing in", 60)
	s.SetItems(items, u)
	check("shrinking out", 90)
}
