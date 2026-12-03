package widget

import (
	"image/color"
	"slices"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/access"
	"github.com/marrasen/gunim/anim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/text"
	"github.com/marrasen/gunim/theme"
)

// SidePages tokens.
var (
	// SideWidth is how wide the list on the left is, and SideDivider how
	// wide the line between it and the page, drawn in [PanelBorder], with
	// the theme's [Gap] on either side of it.
	SideWidth   = theme.Length("sidepages.side.width", 280)
	SideDivider = theme.Length("sidepages.divider", 1)
	// SidePad is the room round the list, SidePagePad round the page and
	// SideFootPad round the foot.
	SidePad     = theme.Insets("sidepages.side.pad", geom.Insets{Left: 8, Right: 8, Top: 12, Bottom: 12})
	SidePagePad = theme.Insets("sidepages.page.pad", geom.Insets{Left: 28, Right: 28, Top: 20, Bottom: 28})
	SideFootPad = theme.Insets("sidepages.foot.pad", geom.Uniform(10))
	// SideRowHeight is a row's height, SideRowInset the room at its ends
	// and SideRowGap the room between its parts.
	SideRowHeight = theme.TextRow("sidepages.row.height", 32)
	SideRowInset  = theme.Length("sidepages.row.inset", 10)
	SideRowGap    = theme.Length("sidepages.row.gap", 8)
	// SideIndent is one step of a row's indent, as a person under the
	// share they are in.
	SideIndent = theme.Length("sidepages.indent", 20)
	// SideHeadingRoom is the room above a group's heading.
	SideHeadingRoom = theme.Length("sidepages.heading.room", 12)
	// SideHeadHeight is the head row's height, SideHeadSize its title's
	// size and SideHeadIcon its icon's.
	SideHeadHeight = theme.TextRow("sidepages.head.height", 64)
	SideHeadSize   = theme.FontSize("sidepages.head.size", 20)
	SideHeadIcon   = theme.Length("sidepages.head.icon", 28)
	// SideSubSize is the size of the line under a row's title.
	SideSubSize = theme.FontSize("sidepages.sub.size", 12)
	// SideFaint inks a heading, the line under a title, and a faint row.
	SideFaint = theme.Foreground("sidepages.faint", color.NRGBA{R: 0x8a, G: 0x93, B: 0xa6, A: 0xff})
	// SideNarrowBelow is the width under which side pages are narrow:
	// the list takes the whole width, and a page picked slides in over
	// it, under a bar with a back button. SideBackPad is the room round
	// that bar.
	SideNarrowBelow = theme.Length("sidepages.narrow.below", 640)
	SideBackPad     = theme.Insets("sidepages.back.pad", geom.Insets{Left: 8, Right: 16, Top: 8, Bottom: 0})
)

// SideItem is one row of a [SidePages] list: a group's heading, the head
// of the list, or a row to pick.
type SideItem struct {
	// Key names the row across [SidePages.SetItems], so it keeps its
	// place, its selection and the focus ring as rows come and go.
	Key Key
	// Title is what the row says, and Sub a smaller, fainter line under
	// it, as who and where a machine is. Either, cut short, fades out
	// where it is cut, and a tooltip shows both whole while the pointer
	// rests on them.
	Title, Sub string
	// Icon stands before the title. Ink colours it; unset, it is [Ink].
	// Once laid out, a new ink fades in from the colour before.
	Icon *icon.Icon
	Ink  theme.Token[color.NRGBA]
	// Faint draws the title and the icon in [SideFaint], for a row that
	// is hidden or idle. Once laid out, they fade to it and back.
	Faint bool
	// Heading makes the row a group's heading: bold, faint, with room
	// above it. It cannot be picked.
	Heading bool
	// Plus, on a heading, shows a + button at its end with Plus as its
	// tooltip. [SidePages.OnPlus] runs on a click on it.
	Plus string
	// Head makes the row the head of the list: taller, with a larger
	// icon and a larger bold title.
	Head bool
	// Group names the rows a drag moves among, as a group's rows under
	// its heading. A row moves only among the rows of its own group, and
	// a row with no group does not move.
	Group string
	// Badge is a short word at the row's end, as a count of problems; ""
	// hides it, shrinking and fading. BadgeInk colours it; unset, it is
	// the theme's [Accent].
	Badge    string
	BadgeInk theme.Token[color.NRGBA]
	// Trail is a node of the app's own, drawn after the title and before
	// the badge, as a little graph. The row keeps it while the same node
	// comes back.
	Trail gunim.Node
	// Buttons are icon buttons at the row's end, in order.
	// [SidePages.OnButton] runs on a click on one, with its place.
	Buttons []SideButton
	// Indent sets the row in from the start by that many steps of
	// [SideIndent], as a row under the one it belongs to. Once laid out,
	// a row whose indent changes glides to its new place.
	Indent int
}

// SideButton is an icon button at the end of a [SideItem].
type SideButton struct {
	Icon *icon.Icon
	// Tooltip says what it does, and names it for a screen reader.
	Tooltip string
	// Ink colours the icon; unset, it is the button's own ink.
	Ink theme.Token[color.NRGBA]
	// Disabled greys the button, and Why says why.
	Disabled bool
	Why      string
}

// SidePages is a list down the left and a page to its right, as a
// settings pane or a machine's pane: rows in groups under headings, a
// foot under the list, and the page of the row picked.
//
// It moves as a [List] and a [Pages] do. Picking a row glides the
// selection's fill to it, and its page slides in from above or below,
// by where its row stands from the one shown before, as the old page
// fades where it stood. A page built again for the same row fades in
// where it stands. Rows grow in and shrink out as items come and go. A
// row's parts do too: an icon, a node of the app's own, a button or a
// badge added grows and fades in, and one taken away shrinks and fades
// out, its gap with it, as the rest glide. A row made faint fades, an
// icon's ink changed fades to the new colour, a row set in further or
// less glides there, and the foot folds open and shut. Rows of a group
// are dragged into a new order.
//
// Narrower than [SideNarrowBelow], the list takes the whole width, and
// the page picked slides in from the right over it, the list sliding
// off to the left, under a bar with a back button and the row's title.
// Back slides the page off again. Crossing that width either way, the
// list and the page glide between the two layouts, a page shown staying
// in sight. Laid out narrow at first, it shows the list.
//
// It is for a short list, as a settings pane's: every row is laid out
// each frame, as in a [List].
//
// Keys: the list takes the keyboard. Up, Down, Home and End move its
// cursor, Enter and Space pick the cursor's row, and Alt+Up and Alt+Down
// move a row of a group a place. Tab reaches each row's buttons. While
// a page is open over the list, Escape, Alt+Left and Back go back to
// the list, the keyboard on the row whose page it was. Narrow, Tab and a
// screen reader reach only the half in sight.
type SidePages struct {
	anim.Group
	// Label names the list for a screen reader.
	Label string

	// OnSelect runs as the user picks a row, by a click, Enter or Space,
	// once the selection has moved to it. The app shows the row's page
	// with [SidePages.Show].
	OnSelect func(k Key, u *gunim.UI) gunim.Intent
	// OnPlus runs on a click on a heading's + button, with the heading's
	// key.
	OnPlus func(k Key, u *gunim.UI) gunim.Intent
	// OnButton runs on a click on one of a row's buttons, with the row's
	// key and the button's place in [SideItem.Buttons].
	OnButton func(k Key, i int, u *gunim.UI) gunim.Intent
	// OnReorder runs as a drag drops a row in a new place, with every
	// row's key in the order the drop leaves. Unset, no row moves.
	OnReorder func(keys []Key, u *gunim.UI) gunim.Intent

	items []SideItem
	list  *List
	pages *Pages
	fold  *Fold
	side  *Flex
	right *Pad
	line  *sideLine
	// shownAt is the row the page shown was asked for at.
	shownAt Key

	// top is the bar over the page while narrow: back and the title of
	// the row picked.
	top     *Pad
	back    *IconButton
	heading *Label
	// narrow is how far the layout has gone to narrow, from 0 to 1, and
	// opened how far the page has slid in over the list while narrow.
	// open says the page is open, or opening, over the list; isNarrow
	// says the last layout was narrower than [SideNarrowBelow], and laid
	// that there has been one.
	narrow, opened *anim.Float
	open, isNarrow bool
	laid           bool
	// listBox and pageBox are where the last layout put the list and the
	// page, shown or not.
	listBox, pageBox geom.Rect
}

// NewSidePages returns side pages with foot under the list, folded shut,
// and no rows. foot may be nil.
func NewSidePages(foot gunim.Node) *SidePages {
	s := &SidePages{list: NewList(), pages: NewPages(&sideBlank{}), line: &sideLine{},
		narrow: anim.NewFloat(0), opened: anim.NewFloat(0)}
	s.Add(s.narrow, s.opened)
	s.back = NewIconButton(icon.ArrowLeft, "Back")
	s.back.OnClick = func(u *gunim.UI) gunim.Intent {
		s.SetPageOpen(false, u)
		return nil
	}
	s.heading = NewLabel("")
	s.heading.Face, s.heading.MaxLines, s.heading.Fades = BoldFont, 1, true
	bar := Row(s.back, s.heading).Grow(s.heading, 1)
	bar.Cross = CrossCenter
	s.top = NewPad(bar)
	s.top.Padding = SideBackPad
	s.list.ClickOnce = true
	s.list.ReorderGroup = func(k Key) string {
		if s.OnReorder == nil {
			return ""
		}
		if it, ok := s.Item(k); ok && !it.Heading {
			return it.Group
		}
		return ""
	}
	s.list.OnReorder = func(keys []Key, u *gunim.UI) gunim.Intent {
		if s.OnReorder == nil {
			return nil
		}
		return s.OnReorder(keys, u)
	}
	s.list.OnActivate = func(k Key, u *gunim.UI) gunim.Intent {
		it, ok := s.Item(k)
		if !ok || it.Heading {
			return nil
		}
		s.SetSelected(k, u)
		if s.isNarrow {
			// Narrow, the page comes in over the list, and the keyboard
			// goes to its back button.
			s.SetPageOpen(true, u)
			u.Focus(s.back)
		}
		if s.OnSelect == nil {
			return nil
		}
		return s.OnSelect(k, u)
	}
	list := NewPad(NewScroll(s.list))
	list.Padding = SidePad
	if foot == nil {
		foot = &sideBlank{}
	}
	footPad := NewPad(foot)
	footPad.Padding = SideFootPad
	s.fold = NewFold(footPad, false)
	s.side = Column(list, s.fold).Grow(list, 1)
	s.side.Cross = CrossStretch
	s.right = NewPad(s.pages)
	s.right.Padding = SidePagePad
	return s
}

// Children implements [gunim.Composite].
func (s *SidePages) Children() []gunim.Node { return []gunim.Node{s.side, s.line, s.top, s.right} }

// Layout implements [gunim.Node]: all the room it is given. Wide, the
// list is [SideWidth] wide down the left, the line between gaps, and the
// page in the rest. Narrow, the list takes the whole width, and the page
// under its bar stands to its right, out of sight, or over it as far as
// it has slid in. Between the two, everything glides, and the keyboard
// follows to what shows ([SidePages.keyboardFollows]).
func (s *SidePages) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	th := f.Theme
	full, h := c.Max.W, c.Max.H
	was := s.isNarrow
	s.isNarrow = full < SideNarrowBelow.Get(th)
	if s.laid && s.isNarrow && !was && s.Page() != nil {
		// Going narrow with a page shown, the page stays in sight, over
		// the list.
		s.open = true
	}
	if s.laid && was != s.isNarrow {
		s.keyboardFollows(f.UI())
	}
	if s.laid {
		s.narrow.Animate(anim.OnOff(s.isNarrow), Quick.Get(th))
		if s.narrow.Value() < 0.001 && !s.isNarrow || !was && s.isNarrow {
			// Wide, how far the page is open over the list shows nowhere;
			// going narrow, the page glides straight to where it goes.
			s.opened.Jump(anim.OnOff(s.open))
		}
		s.opened.Animate(anim.OnOff(s.open), Quick.Get(th))
	} else {
		s.narrow.Jump(anim.OnOff(s.isNarrow))
		s.opened.Jump(anim.OnOff(s.open))
	}
	s.laid = true
	n, o := clamp01(s.narrow.Value()), s.opened.Value()
	if it, ok := s.Item(s.shownAt); ok {
		s.heading.Text = it.Title
	}

	w := min(SideWidth.Get(th), full)
	gap := Gap.Get(th)
	line := SideDivider.Get(th)
	// Wide, then narrow, and the glide between.
	wideX := w + 2*gap + line
	listX, listW := lerp(0, -full*o, n), lerp(w, full, n)
	pageX, pageW := lerp(wideX, full*(1-o), n), lerp(max(full-wideX, 0), full, n)
	topH := float32(0)
	for k := range kids.All {
		if k.Node() == s.top {
			// The bar's room opens with the narrow layout.
			topH = k.Layout(gunim.Constraints{Max: geom.Sz(full, h)}).H * n
		}
	}
	for k := range kids.All {
		switch k.Node() {
		case s.side:
			k.Layout(gunim.Constraints{Min: geom.Sz(listW, h), Max: geom.Sz(listW, h)})
			k.Place(geom.Pt(listX, 0))
			s.listBox = geom.Rect{Min: geom.Pt(listX, 0), Max: geom.Pt(listX, 0).Add(k.Size().Point())}
		case s.line:
			k.Layout(gunim.Constraints{Min: geom.Sz(line, h), Max: geom.Sz(line, h)})
			k.Place(geom.Pt(listX+listW+gap, 0))
		case s.top:
			k.Layout(gunim.Constraints{Min: geom.Sz(pageW, 0), Max: geom.Sz(pageW, h)})
			k.Place(geom.Pt(pageX, topH-k.Size().H))
		case s.right:
			k.Layout(gunim.Constraints{Min: geom.Sz(pageW, h-topH), Max: geom.Sz(pageW, h-topH)})
			k.Place(geom.Pt(pageX, topH))
			s.pageBox = geom.Rect{Min: geom.Pt(pageX, topH), Max: geom.Pt(pageX, topH).Add(k.Size().Point())}
		default:
			k.Layout(gunim.Constraints{})
		}
	}
	return c.Max
}

// keyboardFollows keeps the keyboard on what shows as the side pages go
// narrow or wide. Going narrow with the page shown over the list, a
// keyboard in the list goes to Back; going wide, Back hides, and a
// keyboard on it comes to the list, its cursor on the row whose page
// shows. u may be nil.
func (s *SidePages) keyboardFollows(u *gunim.UI) {
	if u == nil {
		return
	}
	switch {
	case s.isNarrow && s.open && u.HasFocus(s.side):
		u.Focus(s.back)
	case !s.isNarrow && u.HasFocus(s.top):
		s.listFocus(u)
	}
}

// listFocus puts the keyboard on the list, its cursor on the row whose
// page shows, or else the row selected.
func (s *SidePages) listFocus(u *gunim.UI) {
	at := s.shownAt
	if s.index(at) < 0 {
		at = s.Selected()
	}
	s.list.SetCursor(at, u)
	u.Focus(s.list)
}

// lerp is a to b, t of the way.
func lerp(a, b, t float32) float32 { return a + (b-a)*t }

// Paint implements [gunim.Node]: wide, the list, the line and the page;
// narrow, or on the way, the same held inside the box, the line and the
// back bar faded as far as the layout is from theirs. Narrow and at
// rest, the half slid out of sight is left unpainted, so Tab and a
// screen reader reach only what shows: the list once the page has slid
// in over it, and the page and its bar once they have slid off.
func (s *SidePages) Paint(p *paint.Painter, _ gunim.Frame, box geom.Size, kids gunim.Children) {
	n := clamp01(s.narrow.Value())
	if n > 0.001 {
		defer p.Layer(paint.LayerOpts{Bounds: geom.Rect{Max: box.Point()}, Opacity: 1, Clip: true})()
	}
	o := s.opened.Value()
	listGone := n > 0.999 && o > 0.999
	pageGone := n > 0.999 && o < 0.001
	for k := range kids.All {
		switch k.Node() {
		case s.side:
			if !listGone {
				k.Paint(p)
			}
		case s.right:
			if !pageGone {
				k.Paint(p)
			}
		case s.line:
			if n < 0.999 {
				func() {
					defer p.Layer(paint.LayerOpts{Bounds: geom.Rect{Max: box.Point()}, Opacity: 1 - n})()
					k.Paint(p)
				}()
			}
		case s.top:
			if n > 0.001 && !pageGone {
				func() {
					defer p.Layer(paint.LayerOpts{Bounds: geom.Rect{Max: box.Point()}, Opacity: n})()
					k.Paint(p)
				}()
			}
		default:
			k.Paint(p)
		}
	}
}

// Narrow reports whether the side pages were last laid out narrow: the
// list the whole width, and a page over it.
func (s *SidePages) Narrow() bool { return s.isNarrow }

// PageOpen reports whether the page is open over the list, or opening,
// as it is while narrow once a row is picked.
func (s *SidePages) PageOpen() bool { return s.open }

// SetPageOpen opens the page over the list, or closes it back to the
// list, and sends no intent. Picking a row opens it; the back button,
// Escape, Alt+Left and Back close it. Narrow and once laid out, the page
// slides in from the right as the list slides off to the left, or back;
// before, it is there at once. Wide, both show and nothing moves, and
// the page shows over the list as the side pages go narrow. Narrow, with
// the keyboard in the side pages or nowhere, opening takes it to the back
// button, and closing to the list, its cursor on the row whose page it
// was; the keyboard elsewhere stays where it is. u may be nil.
func (s *SidePages) SetPageOpen(on bool, u *gunim.UI) {
	if s.open == on {
		return
	}
	s.open = on
	u.Invalidate()
	if u == nil || !s.laid || !s.isNarrow || u.Focused() != nil && !u.HasFocus(s) {
		return
	}
	if on {
		u.Focus(s.back)
		return
	}
	s.listFocus(u)
}

// TakesBack implements [gunim.BackTaker]: while a page is open over the
// list.
func (s *SidePages) TakesBack() bool { return s.isNarrow && s.open }

// TakesEscape implements [gunim.EscapeTaker]: while a page is open over
// the list.
func (s *SidePages) TakesEscape(*gunim.UI) bool { return s.TakesBack() }

// Handle implements [gunim.Handler]: Escape, Alt+Left and Back close a
// page open over the list, and give the keyboard to the list.
func (s *SidePages) Handle(e input.Event, u *gunim.UI) bool {
	if !s.TakesBack() {
		return false
	}
	switch e := e.(type) {
	case input.KeyPress:
		back := e.Key == input.KeyLeft && e.Mods == input.ModAlt || e.Key == input.KeyEscape && e.Mods == 0
		if !back {
			return false
		}
	case input.HistoryStep:
		if e.Forward {
			return false
		}
	default:
		return false
	}
	s.SetPageOpen(false, u)
	return true
}

// Access implements [gunim.Accessible]: a group named by Label.
func (s *SidePages) Access() access.Info { return access.Info{Role: access.RoleGroup, Name: s.Label} }

// List is the list down the left, to give the keyboard to.
func (s *SidePages) List() *List { return s.list }

// Items returns the rows, as last set.
func (s *SidePages) Items() []SideItem { return slices.Clone(s.items) }

// Item returns the row with key k, and whether there is one.
func (s *SidePages) Item(k Key) (SideItem, bool) {
	i := slices.IndexFunc(s.items, func(it SideItem) bool { return it.Key == k })
	if i < 0 {
		return SideItem{}, false
	}
	return s.items[i], true
}

// SetItems sets the rows and sends no intent. Rows are matched by key:
// once laid out, a new row grows in, a row gone shrinks out, and the rest
// glide to their new places, keeping what they show changed in place.
// Before, they are there at once. The selection stays on its row's key.
// u may be nil.
func (s *SidePages) SetItems(items []SideItem, u *gunim.UI) {
	s.items = slices.Clone(items)
	Sync(s.list, u, s.items, func(it SideItem) Key { return it.Key },
		func(it SideItem) *sideRow { return newSideRow(s, it) },
		func(r *sideRow, it SideItem, u *gunim.UI) { r.set(it, u) })
	u.Invalidate()
}

// Selected returns the key of the row picked, or "" for none.
func (s *SidePages) Selected() Key { return s.list.Selected() }

// SetSelected picks row k, or none with "", and sends no intent. Once
// laid out, the selection's fill glides to it from the row picked
// before; before, it is there at once. It leaves the page as it is: show
// the row's page with [SidePages.Show]. u may be nil.
func (s *SidePages) SetSelected(k Key, u *gunim.UI) { s.list.SetSelected(k, u) }

// Page returns the page shown, or nil.
func (s *SidePages) Page() gunim.Node {
	if _, blank := s.pages.Page().(*sideBlank); blank {
		return nil
	}
	return s.pages.Page()
}

// Show shows page on the right, for the row with key at, and sends no
// intent. Once laid out, it slides in from below when at stands under
// the row of the page shown before, from above when over it, and fades
// in where it stands for the same row, or a row not in the list, as the
// page before fades out. Before, it is there at once. Narrow, with the
// page open, the keyboard on the page before goes to the back button. A
// page that should scroll comes in a [Scroll]. u may be nil.
func (s *SidePages) Show(page gunim.Node, at Key, u *gunim.UI) {
	if u != nil && s.laid && s.isNarrow && s.open && page != s.pages.Page() && u.HasFocus(s.right) {
		defer u.Focus(s.back)
	}
	from := geom.Point{}
	was, now := s.index(s.shownAt), s.index(at)
	if at != s.shownAt && was >= 0 && now >= 0 {
		from.Y = 1
		if now < was {
			from.Y = -1
		}
	}
	s.shownAt = at
	s.pages.Show(page, from, u)
}

// index is where the row with key k stands, or -1.
func (s *SidePages) index(k Key) int {
	if k == "" {
		return -1
	}
	return slices.IndexFunc(s.items, func(it SideItem) bool { return it.Key == k })
}

// FootShown reports whether the foot is shown, or opening.
func (s *SidePages) FootShown() bool { return s.fold.Open() }

// SetFootShown opens or shuts the foot under the list, and sends no
// intent. Once laid out it folds open or shut, the list giving it room
// or taking it back; before, it jumps. u may be nil.
func (s *SidePages) SetFootShown(on bool, u *gunim.UI) { s.fold.SetOpen(on, u) }

// sideRow is a row of a [SidePages] list: its icon, title, the line
// under it, the app's node, the badge and the buttons, or a heading
// with its +.
//
// Its parts stand in one [Flex] for the row's life. As they change, the
// row moves them in and out of it in place, so the focus ring stays on
// a button that stays, and the parts left glide to their new places.
// Each part but the words and the badge stands in a [Fold] across that
// Comes, so a part added grows and fades in, and a part taken away
// shrinks and fades out, its gap with it.
type sideRow struct {
	anim.Group
	s     *SidePages
	it    SideItem
	inner *Flex
	icon  *sideIcon
	words *sideWords
	plus  *IconButton
	// badge is held by every row that is not a heading, hidden at no
	// width while the row has none, so the first one grows in.
	badge   *Badge
	buttons []*IconButton
	// folds hold the parts that come and go, by part, kept while one
	// leaves so it comes back from where it was; order is the parts in
	// the row's Flex, those leaving among them.
	folds map[gunim.Node]*Fold
	order []gunim.Node
	// faint is how far the title and the icon have faded to [SideFaint],
	// from 0 to 1, and laid says the row has been laid out, after which
	// it moves.
	faint *anim.Float
	laid  bool
	// indent is how many steps of [SideIndent] the row stands in, gliding
	// to its item's Indent.
	indent *anim.Float
	// inked is how far the icon has faded from inkFrom to its ink, from
	// 0 to 1, and drawn the ink it was last drawn in.
	inked          *anim.Float
	inkFrom, drawn color.NRGBA
}

func newSideRow(s *SidePages, it SideItem) *sideRow {
	r := &sideRow{s: s, badge: NewBadge(""), faint: anim.NewFloat(0), inked: anim.NewFloat(1),
		indent: anim.NewFloat(0), folds: map[gunim.Node]*Fold{}}
	r.Add(r.faint, r.inked, r.indent)
	r.icon, r.words = &sideIcon{r: r}, &sideWords{r: r}
	r.inner = Row()
	r.inner.Cross, r.inner.Gap, r.inner.PartGaps = CrossCenter, SideRowGap, true
	r.inner.Grow(r.words, 1)
	r.plus = NewIconButton(icon.Plus, "")
	r.plus.OnClick = func(u *gunim.UI) gunim.Intent {
		if r.s.OnPlus == nil {
			return nil
		}
		return r.s.OnPlus(r.it.Key, u)
	}
	r.set(it, nil)
	return r
}

// set shows it, moving the row's parts in and out of its Flex where they
// changed: in the tree, through u, once the row is in it.
func (r *sideRow) set(it SideItem, u *gunim.UI) {
	if it.Ink.Key() != r.it.Ink.Key() && r.laid {
		// The icon fades from the colour it shows to its new ink.
		r.inkFrom = r.drawn
		r.inked.Jump(0)
	}
	r.it = it
	kids := []gunim.Node{}
	if it.Heading {
		kids = append(kids, r.words)
		if it.Plus != "" {
			r.plus.Tooltip = it.Plus
			kids = append(kids, r.fold(r.plus))
		}
		r.place(kids, u)
		return
	}
	if it.Icon != nil {
		kids = append(kids, r.fold(r.icon))
	}
	kids = append(kids, r.words)
	if it.Trail != nil {
		kids = append(kids, r.fold(it.Trail))
	}
	r.badge.SetHidden(it.Badge == "", u)
	if it.Badge != "" {
		r.badge.Text = it.Badge
	}
	r.badge.Ink = it.BadgeInk
	kids = append(kids, r.badge)
	for len(r.buttons) < len(it.Buttons) {
		i := len(r.buttons)
		b := NewIconButton(nil, "")
		b.OnClick = func(u *gunim.UI) gunim.Intent {
			if r.s.OnButton == nil {
				return nil
			}
			return r.s.OnButton(r.it.Key, i, u)
		}
		r.buttons = append(r.buttons, b)
	}
	for i, sb := range it.Buttons {
		b := r.buttons[i]
		b.Icon, b.Tooltip, b.Disabled, b.Why = sb.Icon, sb.Tooltip, sb.Disabled, sb.Why
		b.Ink = sb.Ink
		kids = append(kids, r.fold(b))
	}
	r.place(kids, u)
}

// fold is the [Fold] part stands in: there at once while the row has not
// been laid out, and growing in once it has.
func (r *sideRow) fold(part gunim.Node) *Fold {
	f, ok := r.folds[part]
	if !ok {
		f = NewFold(part, !r.laid)
		f.Axis, f.Comes = Horizontal, true
		r.folds[part] = f
	}
	return f
}

// place makes kids the parts of the row's Flex, in order. Once in the
// tree, a part that stays is moved, never taken out, so it keeps the
// keyboard; a part gone leaves where it stood, shrinking out, after the
// new ones are in.
func (r *sideRow) place(kids []gunim.Node, u *gunim.UI) {
	if u == nil || !u.Holds(r.inner) {
		// Not shown yet: nobody saw the parts gone, so they go at once.
		for part, f := range r.folds {
			if !slices.Contains(kids, gunim.Node(f)) {
				delete(r.folds, part)
			}
		}
		r.order, r.inner.kids = kids, kids
		return
	}
	// The parts the Flex holds, those leaving among them.
	held := slices.DeleteFunc(slices.Clone(r.order), func(n gunim.Node) bool { return !u.Holds(n) })
	for part, f := range r.folds {
		if !u.Holds(f) && !slices.Contains(kids, gunim.Node(f)) {
			delete(r.folds, part)
		}
	}
	order := mergeNodes(held, kids)
	if slices.Equal(order, held) && slices.Equal(kids, r.inner.kids) {
		return
	}
	r.order, r.inner.kids = order, kids
	for i, k := range order {
		if slices.Contains(kids, k) {
			u.InsertAt(r.inner, i, k)
		}
	}
	r.keepFocus(order, kids, u)
	for _, k := range order {
		if !slices.Contains(kids, k) {
			u.Remove(k)
		}
	}
}

// keepFocus moves the keyboard off a part about to leave the row, onto
// the nearest button in order that stays, the one before it first, or
// onto the list when none does.
func (r *sideRow) keepFocus(order, kids []gunim.Node, u *gunim.UI) {
	focused := u.Focused()
	if focused == nil {
		return
	}
	at := slices.IndexFunc(order, func(k gunim.Node) bool {
		f, ok := k.(*Fold)
		return ok && f.child == focused && !slices.Contains(kids, k)
	})
	if at < 0 {
		return
	}
	for d := 1; d < len(order); d++ {
		for _, i := range []int{at - d, at + d} {
			if i < 0 || i >= len(order) || !slices.Contains(kids, order[i]) {
				continue
			}
			f, ok := order[i].(*Fold)
			if !ok {
				continue
			}
			if b, ok := f.child.(*IconButton); ok && b.Focusable() && u.Focus(b) {
				return
			}
		}
	}
	u.Focus(r.s.list)
}

// mergeNodes returns next with the nodes of prev that are not in it kept
// in the places they held among the rest, as [mergeOrder] does for keys.
func mergeNodes(prev, next []gunim.Node) []gunim.Node {
	out := make([]gunim.Node, 0, len(prev)+len(next))
	i := 0
	for _, n := range prev {
		if !slices.Contains(next, n) {
			out = append(out, n)
			continue
		}
		for i < len(next) {
			m := next[i]
			i++
			if !slices.Contains(out, m) {
				out = append(out, m)
			}
			if m == n {
				break
			}
		}
	}
	for ; i < len(next); i++ {
		if !slices.Contains(out, next[i]) {
			out = append(out, next[i])
		}
	}
	return out
}

// ink is the colour of the row's title, or of its icon when ofIcon is
// set, faded toward [SideFaint] as far as the row is faint. An icon's ink
// changed fades in from the colour it had.
func (r *sideRow) ink(th *theme.Live, ofIcon bool) color.NRGBA {
	c := Ink.Get(th)
	switch {
	case r.it.Heading:
		return SideFaint.Get(th)
	case ofIcon:
		if r.it.Ink.Key() != "" {
			c = r.it.Ink.Get(th)
		}
		if t := min(max(r.inked.Value(), 0), 1); t < 1 {
			c = anim.MixColor(r.inkFrom, c, t)
		}
		r.drawn = c
	}
	return anim.MixColor(c, SideFaint.Get(th), min(max(r.faint.Value(), 0), 1))
}

// Children implements [gunim.Composite].
func (r *sideRow) Children() []gunim.Node { return []gunim.Node{r.inner} }

// Layout implements [gunim.Node]: [SideRowHeight] tall, a heading with
// [SideHeadingRoom] above it, and the head [SideHeadHeight]; its parts
// set in by its indent.
func (r *sideRow) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	th := f.Theme
	height, top := SideRowHeight.Get(th), float32(0)
	switch {
	case r.it.Heading:
		top = SideHeadingRoom.Get(th)
	case r.it.Head:
		height = SideHeadHeight.Get(th)
	}
	faint := anim.OnOff(r.it.Faint && !r.it.Heading)
	indent := float32(max(r.it.Indent, 0))
	if r.laid {
		r.faint.Animate(faint, Quick.Get(th))
		r.inked.Animate(1, Quick.Get(th))
		r.indent.Animate(indent, Quick.Get(th))
	} else {
		r.faint.Jump(faint)
		r.inked.Jump(1)
		r.indent.Jump(indent)
	}
	r.laid = true
	inset := SideRowInset.Get(th)
	in := max(r.indent.Value(), 0) * SideIndent.Get(th)
	for k := range kids.All {
		if k.Node() != r.inner {
			k.Layout(gunim.Constraints{})
			continue
		}
		s := k.Layout(gunim.Constraints{Max: geom.Sz(max(0, c.Max.W-2*inset-in), height)})
		k.Place(geom.Pt(inset+in, top+(height-s.H)/2))
	}
	return c.Constrain(geom.Sz(c.Max.W, top+height))
}

// Paint implements [gunim.Node]: the row's parts; the list draws the
// selection's fill under it.
func (r *sideRow) Paint(p *paint.Painter, _ gunim.Frame, _ geom.Size, kids gunim.Children) {
	for k := range kids.All {
		if k.Node() == r.inner {
			k.Paint(p)
		}
	}
}

// tipText is the row's title, and the line under it, when either is
// cut short where it is laid out, and "" when both fit.
func (r *sideRow) tipText(u *gunim.UI) string {
	box, ok := u.Bounds(r.words)
	if !ok || !r.words.cut(u.Theme(), box.Size().W) {
		return ""
	}
	if r.it.Sub == "" {
		return r.it.Title
	}
	return r.it.Title + "\n" + r.it.Sub
}

// Access implements [gunim.Accessible]: a heading, or an item named by
// its title, picked or not, with the line under it and its badge as its
// description.
func (r *sideRow) Access() access.Info {
	if r.it.Heading {
		return access.Info{Role: access.RoleHeading, Name: r.it.Title}
	}
	info := access.Info{Role: access.RoleListItem, Name: r.it.Title}
	info.Description = strings.TrimSpace(r.it.Sub + " " + r.it.Badge)
	if r.s.list.Selected() == r.it.Key {
		info.State |= access.StateSelected
	}
	return info
}

// sideWords is a row's title, and the line under it where the row has
// one. Words cut short fade out where they are cut, and the row's
// tooltip shows them whole.
type sideWords struct {
	r                *sideRow
	titleRun, subRun shapedText
	// tip shows the title and the line under it whole when either is
	// cut short, while the pointer rests on them.
	tip PartTip
}

// Handle implements [gunim.Handler]: words cut short show whole in a
// tooltip as the pointer rests on them, and it goes as the pointer
// leaves them, onto one of the row's buttons too. It takes no event, so
// the list picks and drags the row.
func (w *sideWords) Handle(e input.Event, u *gunim.UI) bool {
	switch e.(type) {
	case input.PointerEnter, input.PointerMove:
		w.tip.Handle(e, u, w, w.r.tipText(u))
	case input.PointerLeave, input.PointerDown, input.Scroll:
		w.tip.Handle(e, u, w, "")
	}
	return false
}

// two reports whether the words take two lines.
func (w *sideWords) two() bool { return !w.r.it.Heading && (w.r.it.Sub != "" || w.r.it.Head) }

// runs are the title and the line under it, shaped in th.
func (w *sideWords) runs(th *theme.Live) (title, sub text.Run) {
	face, size := Font, TextSize
	switch {
	case w.r.it.Heading:
		face = BoldFont
	case w.r.it.Head:
		face, size = BoldFont, SideHeadSize
	}
	title = w.titleRun.shape(faceIn(face, th), w.r.it.Title, size.Get(th))
	if w.two() {
		sub = w.subRun.shape(faceIn(Font, th), w.r.it.Sub, SideSubSize.Get(th))
	}
	return title, sub
}

// cut reports whether the title or the line under it is longer than
// width.
func (w *sideWords) cut(th *theme.Live, width float32) bool {
	title, sub := w.runs(th)
	return max(title.Advance, sub.Advance) > width+0.5
}

// Layout implements [gunim.Node]: as wide as the longer line, and as
// tall as the lines with the theme's [Gap] between them.
func (w *sideWords) Layout(c gunim.Constraints, f gunim.Frame, _ gunim.Children) geom.Size {
	title, sub := w.runs(f.Theme)
	h := title.Height()
	if w.two() {
		h += Gap.Get(f.Theme) + sub.Height()
	}
	return c.Constrain(geom.Sz(max(title.Advance, sub.Advance), h))
}

// Paint implements [gunim.Node]: each line fading out over [TextFade]
// where it is cut at the box's end.
func (w *sideWords) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, _ gunim.Children) {
	th := f.Theme
	title, sub := w.runs(th)
	fade := TextFade.Get(th)
	title.PaintFaded(p, geom.Point{}, w.r.ink(th, false), box.W, fade)
	if w.two() {
		sub.PaintFaded(p, geom.Pt(0, title.Height()+Gap.Get(th)), SideFaint.Get(th), box.W, fade)
	}
}

// sideIcon is a row's icon, coloured as the row's ink fades.
type sideIcon struct{ r *sideRow }

// size is the icon's size: larger on the head.
func (i *sideIcon) size(th *theme.Live) float32 {
	if i.r.it.Head {
		return SideHeadIcon.Get(th)
	}
	return IconSize.Get(th)
}

// Layout implements [gunim.Node].
func (i *sideIcon) Layout(c gunim.Constraints, f gunim.Frame, _ gunim.Children) geom.Size {
	s := i.size(f.Theme)
	return c.Constrain(geom.Sz(s, s))
}

// Paint implements [gunim.Node]: the icon centred in its box.
func (i *sideIcon) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, _ gunim.Children) {
	s := i.size(f.Theme)
	drawIcon(p, f.Theme, i.r.it.Icon, geom.Rc((box.W-s)/2, (box.H-s)/2, s, s), i.r.ink(f.Theme, true), 1)
}

// sideLine is the line between the list and the page.
type sideLine struct{ _ byte }

// Layout implements [gunim.Node].
func (*sideLine) Layout(c gunim.Constraints, _ gunim.Frame, _ gunim.Children) geom.Size {
	return c.Max
}

// Paint implements [gunim.Node].
func (*sideLine) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, _ gunim.Children) {
	p.RRect(geom.Rect{Max: box.Point()}, 0, paint.Solid(PanelBorder.Get(f.Theme)))
}

// sideBlank stands for no page, and for no foot. It has a field, so two
// are two nodes.
type sideBlank struct{ _ byte }

// Layout implements [gunim.Node].
func (*sideBlank) Layout(gunim.Constraints, gunim.Frame, gunim.Children) geom.Size {
	return geom.Size{}
}

// Paint implements [gunim.Node].
func (*sideBlank) Paint(*paint.Painter, gunim.Frame, geom.Size, gunim.Children) {}
