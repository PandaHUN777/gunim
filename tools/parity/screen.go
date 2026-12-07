package main

// screen.go builds kakel's Sharing page, the screen in mockup/index.html, from gunim's stock widgets. Every colour,
// size and font comes from theme tokens: the app's theme sets gunim's own, and the few values gunim has no token
// for get tokens of the app's own. Nothing here paints: where the mockup has a part no stock widget draws yet, the
// part is left out and a comment names the issue that adds it.

import (
	_ "embed"
	"fmt"
	"image/color"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/text"
	"github.com/marrasen/gunim/theme"
	"github.com/marrasen/gunim/widget"
)

// The mockup's colours, from the :root block of mockup/index.html.
var (
	cWin        = hex("#111318")
	cSide       = hex("#15171d")
	cPanel      = hex("#1a1d24")
	cRaised     = hex("#20242d")
	cHover      = hex("#262a34")
	cField      = hex("#0f1115")
	cLine       = hex("#262a33")
	cLineStrong = hex("#323844")
	cInk        = hex("#e8eaef")
	cInk2       = hex("#a2a8b5")
	cInk3       = hex("#7b8291")
	cAccent     = hex("#5b8cff")
	cAccentSoft = rgba(91, 140, 255, 0.14)
	cGreen      = hex("#3fbf7f")
	cAmber      = hex("#e5a54b")
	cWhite      = hex("#ffffff")
)

// The app's own tokens: inks for text that is quieter than [widget.Ink], and the sidebar's fill.
var (
	inkSoft  = theme.Foreground("sharing.ink.soft", cInk2)
	inkQuiet = theme.Foreground("sharing.ink.quiet", cInk3)
	inkGreen = theme.Foreground("sharing.ink.green", cGreen)
	inkAmber = theme.Foreground("sharing.ink.amber", cAmber)
	sideFill = theme.Color("sharing.side", cSide)
)

//go:embed mockup/fonts/DejaVuSansMono.ttf
var monoTTF []byte

// faces are the mockup's fonts: Inter for the UI, set here until Inter is gunim's default (#545), and DejaVu Sans
// Mono for the code.
type faces struct{ regular, semibold, mono *text.Face }

func loadFaces() (faces, error) {
	mono, err := text.Parse(monoTTF)
	if err != nil {
		return faces{}, fmt.Errorf("DejaVu Sans Mono: %w", err)
	}
	return faces{regular: text.Inter(false), semibold: text.Inter(true), mono: mono}, nil
}

// appTheme is the theme the app sets on its window: the mockup's colours, fonts and sizes poured into gunim's
// tokens.
func appTheme(fs faces) theme.Theme {
	return widget.Dark().With(
		theme.Set(widget.Background, cWin),
		theme.Set(widget.Ink, cInk),
		theme.Set(widget.Accent, cAccent),
		theme.Set(widget.TextSize, 13),
		theme.Set(widget.Font, fs.regular),
		theme.Set(widget.BoldFont, fs.semibold),
		theme.Set(widget.MonoFont, fs.mono),
		theme.Set(widget.IconStroke, 1.75),
		theme.Set(widget.ButtonFill, cRaised),
		theme.Set(widget.ButtonHover, cHover),
		theme.Set(widget.ButtonRadius, 8),
		theme.Set(widget.ButtonPadding, 12),
		theme.Set(widget.ButtonHeight, 32),
		theme.Set(widget.ButtonPrimaryFill, cAccent),
		theme.Set(widget.FieldFill, cField),
		theme.Set(widget.FieldBorder, cLineStrong),
		theme.Set(widget.FieldRadius, 8),
		theme.Set(widget.FieldHeight, 34),
		theme.Set(widget.Placeholder, cInk3),
		theme.Set(widget.MenuFill, hex("#252a34")),
		theme.Set(widget.MenuBorder, hex("#3a404d")),
		theme.Set(widget.MenuHot, cAccentSoft),
		theme.Set(widget.MenuHint, cInk3),
		theme.Set(widget.MenuRadius, 10),
		theme.Set(widget.MenuPadding, 5),
		theme.Set(widget.MenuRowHeight, 32),
		theme.Set(widget.MenuRowPadding, 10),
		theme.Set(widget.CheckSize, 16),
		theme.Set(widget.CheckRadius, 4),
		theme.Set(widget.SwitchWidth, 36),
		theme.Set(widget.SwitchHeight, 20),
		theme.Set(widget.SwitchOff, hex("#3a3f4b")),
		theme.Set(widget.Knob, cWhite),
		theme.Set(widget.KnobSize, 18),
		theme.Set(widget.ChipFill, cRaised),
		theme.Set(widget.ChipHeight, 28),
		theme.Set(widget.SegmentedTrack, cField),
		theme.Set(widget.SegmentedHeight, 32),
		theme.Set(widget.NavRowHeight, 32),
		theme.Set(widget.NavGap, 0),
		theme.Set(widget.NavPadding, 8),
		theme.Set(widget.NavRadius, 7),
		theme.Set(widget.NavSelected, cAccentSoft),
		theme.Set(widget.TooltipFill, hex("#2e3440")),
		theme.Set(widget.TooltipInk, cInk),
		theme.Set(widget.CardRadius, 10),
		theme.Set(widget.CardFill, cPanel),
		theme.Set(widget.BadgeHeight, 20),
		theme.Set(widget.BadgeSize, 11),
		theme.Set(widget.BadgeTint, 0.14),
		theme.Set(widget.TabHeight, 38),
		theme.Set(widget.DividerInk, cLine),
	)
}

// ---- small helpers ----------------------------------------------------------

// row and col are a Flex across and down with gap px between children.
func row(gap float32, kids ...gunim.Node) *widget.Flex {
	f := widget.Row(kids...)
	f.Gap = length(gap)
	return f
}

func col(gap float32, kids ...gunim.Node) *widget.Flex {
	f := widget.Column(kids...)
	f.Gap = length(gap)
	f.Cross = widget.CrossStretch
	return f
}

// fill is a row or a column whose spacer takes the room left, pushing what follows it to the end.
func fill(f *widget.Flex, spacer *widget.Spacer) *widget.Flex { return f.Grow(spacer, 1) }

// pad insets child by top, right, bottom and left px, as CSS padding gives them.
func pad(child gunim.Node, top, right, bottom, left float32) *widget.Pad {
	p := widget.NewPad(child)
	in := geom.Insets{Top: top, Right: right, Bottom: bottom, Left: left}
	p.Padding = theme.Insets(fmt.Sprintf("sharing.pad.%g.%g.%g.%g", top, right, bottom, left), in)
	return p
}

// tall holds child to h px high, as a CSS height does.
func tall(child gunim.Node, h float32) gunim.Node { return widget.NewSized(child, 0, h) }

// panel is a square box filled with the sidebar's colour, child inset by in.
func panel(child gunim.Node, in geom.Insets) gunim.Node {
	c := widget.NewCard(child)
	c.Fill = sideFill
	return widget.NewThemed(c, theme.Make("sharing.panel",
		theme.Set(widget.CardRadius, 0), theme.Set(widget.CardPadding, in)))
}

// label is a line of text in ink, at the theme's text size.
func label(s string, ink theme.Token[color.NRGBA]) *widget.Label {
	l := widget.NewLabel(s)
	l.Color = ink
	return l
}

// strong is a line of semibold text.
func strong(s string, ink theme.Token[color.NRGBA]) *widget.Label {
	l := label(s, ink)
	l.Face = widget.BoldFont
	return l
}

// sized is a line of text at size px.
func sized(l *widget.Label, size float32) *widget.Label {
	l.Size = theme.FontSize(fmt.Sprintf("sharing.size.%g", size), size)
	return l
}

func length(v float32) theme.Token[float32] { return theme.Length(fmt.Sprintf("sharing.len.%g", v), v) }

func glyph(i *icon.Icon, size float32, ink theme.Token[color.NRGBA]) gunim.Node {
	n := widget.NewIcon(i, "")
	n.Size, n.Color = length(size), ink
	return n
}

func hex(s string) color.NRGBA {
	var r, g, b uint8
	_, _ = fmt.Sscanf(strings.TrimPrefix(s, "#"), "%02x%02x%02x", &r, &g, &b)
	return color.NRGBA{R: r, G: g, B: b, A: 0xff}
}

func rgba(r, g, b uint8, a float64) color.NRGBA {
	return color.NRGBA{R: r, G: g, B: b, A: uint8(a*255 + 0.5)}
}

// ---- title bar --------------------------------------------------------------

// titleBar is the window's top row: a menu button, two window tabs, and the sharing state at the right. The
// mockup's window tabs are raised boxes with a ring; stock Chips are the closest part.
func titleBar() gunim.Node {
	menu := widget.NewIconButton(icon.SquareTerminal, "Menu")
	menu.Ink = inkSoft
	term := widget.NewChip("", "~/src/gunim")
	term.Icon = icon.Terminal
	term.SetCross(false, nil)
	share := widget.NewChip("", "Sharing")
	share.Icon = icon.Share2
	add := widget.NewIconButton(icon.Plus, "New tab")
	add.Ink = inkSoft

	remote := widget.NewChip("", "Remote access · 1")
	remote.Icon = icon.RadioTower
	remote.SetCross(false, nil)
	live := widget.NewBadge("Sharing · 1 on")
	live.Ink = inkGreen

	sp := widget.NewSpacer()
	bar := fill(row(6, menu, term, share, add, sp, remote, live), sp)
	return tall(pad(bar, 0, 10, 0, 8), 40)
}

// ---- sidebar ----------------------------------------------------------------

// groupHead is an upper-case heading over a group of rows, with an add button when plus is set. The mockup spaces
// its letters by 0.06 em; gunim has no letter spacing yet (#552).
func groupHead(s string, plus bool) gunim.Node {
	sp := widget.NewSpacer()
	kids := []gunim.Node{sized(strong(strings.ToUpper(s), inkQuiet), 11), sp}
	if plus {
		kids = append(kids, glyph(icon.Plus, 14, inkQuiet))
	}
	return tall(pad(fill(row(0, kids...), sp), 0, 8, 0, 8), 28)
}

// person is the row under a share for someone in it now. The mockup puts a round avatar with their initials
// before the name, which no stock widget draws.
func person() gunim.Node {
	return pad(col(0, label("Anna Berg", inkSoft), sized(label("since 15:23 · via relay", inkQuiet), 12)), 4, 8, 4, 64)
}

func sidebar() gunim.Node {
	brand := pad(row(10,
		glyph(icon.Share2, 20, widget.Accent),
		col(0, sized(strong("Sharing", widget.Ink), 15), sized(label("2 ways in on · 2 people in", inkQuiet), 12)),
	), 2, 6, 14, 6)

	search := widget.NewTextField()
	search.Placeholder, search.Icon = "Search shares", icon.Search

	shares := widget.NewNavList(
		widget.NavItem{Label: "Everything", Icon: icon.Monitor, CountLabel: "1 in", CountInk: inkGreen},
		widget.NavItem{Label: "Pair work", Icon: icon.Share2, CountLabel: "Anna in", CountInk: inkAmber},
	)
	shares.SetSelected(1, nil)
	more := widget.NewNavList(
		widget.NavItem{Label: "Demo for Kim", Icon: icon.Share2, CountLabel: "Off", CountInk: inkQuiet},
		widget.NavItem{Label: "Window links", Icon: icon.Globe},
		widget.NavItem{Label: "Share with an agent", Icon: icon.Bot},
	)
	more.SetSelected(-1, nil)
	people := widget.NewNavList(
		widget.NavItem{Label: "marcus@laptop", Icon: icon.KeyRound},
		widget.NavItem{Label: "Anna Berg", Icon: icon.User},
	)
	people.SetSelected(-1, nil)
	setUp := widget.NewNavList(
		widget.NavItem{Label: "Relays", Icon: icon.Server, Count: 2, CountInk: inkSoft},
		widget.NavItem{Label: "Tunnels with ssh", Icon: icon.Network},
	)
	setUp.SetSelected(-1, nil)

	stop := widget.NewButton("Stop all sharing")
	stop.Icon, stop.Kind = icon.Power, widget.ButtonDanger

	sp := widget.NewSpacer()
	body := fill(col(0,
		brand, pad(search, 0, 2, 14, 2),
		groupHead("Shares", true), shares, person(), more,
		tall(sp0(), 10), groupHead("People", true), people,
		tall(sp0(), 10), groupHead("Set up", false), setUp,
		sp, stop,
	), sp)
	return panel(body, geom.Insets{Top: 14, Right: 11, Bottom: 12, Left: 10})
}

// sp0 is a spacer that does not grow, for a fixed gap held by [tall].
func sp0() gunim.Node { return widget.NewSpacer() }

// ---- header and tabs ----------------------------------------------------------

func header() gunim.Node {
	title := sized(strong("Pair work", widget.Ink), 20)
	live := widget.NewBadge("Live")
	live.Ink = inkGreen
	on := widget.NewSwitch("")
	on.SetChecked(true, nil)
	more := widget.NewIconButton(icon.Ellipsis, "More")

	sp := widget.NewSpacer()
	titleRow := fill(row(12, title, live, sp, label("Share on", inkSoft), on, more), sp)
	status := row(8, label("On through", inkSoft), strong("relay.example.com", widget.Ink),
		label("·", inkQuiet), label("1 person in", inkSoft), label("·", inkQuiet), label("opened 2 hours ago", inkSoft))
	return pad(col(4, tall(titleRow, 32), status), 20, 28, 0, 28)
}

// page is the Access tab: the four sections, scrolled.
func page() gunim.Node {
	sections := col(0, sectionReach(), sectionWho(), sectionLinks(), sectionGet())
	return widget.NewScroll(pad(sections, 20, 28, 32, 28))
}

func tabs() gunim.Node {
	t := widget.NewTabs([]string{"Access", "People", "What they get", "Activity"},
		page(), label("", inkSoft), label("", inkSoft), label("", inkSoft))
	t.Icons = []*icon.Icon{icon.ShieldCheck, icon.Users, icon.Folder, icon.Activity}
	t.Inset = length(28)
	return t
}

// ---- sections -----------------------------------------------------------------

// section is a titled part of the page: the title and what it is for on the left, its controls on the right, a
// line under it unless it is the last.
func section(title, desc string, body gunim.Node, last bool) gunim.Node {
	about := sized(label(desc, inkQuiet), 13)
	left := widget.NewSized(col(4, sized(strong(title, widget.Ink), 15), about), 220, 0)
	r := row(28, left, body).Grow(body, 1)
	r.Cross = widget.CrossStart
	if last {
		return pad(r, 0, 0, 20, 0)
	}
	return col(0, pad(r, 0, 0, 20, 0), widget.NewDivider(), tall(sp0(), 20))
}

func sectionReach() gunim.Node {
	choices := widget.NewRadioGroup(
		widget.RadioItem{Label: "Through a relay", Detail: "From anywhere. The relay passes bytes along and can't read them."},
		widget.RadioItem{Label: "A port on this network", Detail: "Same network, or a VPN such as Tailscale."},
	)
	relay := widget.NewDropdown([]widget.MenuItem{{Label: "relay.example.com", Icon: icon.Server, Hint: "12 ms · Stockholm"}})
	body := col(0, choices, pad(sized(label("Relay", inkSoft), 12), 14, 0, 6, 0), relay)
	return section("Where they reach it", "How another kakel finds this one.", body, false)
}

// option is a checked way in: its checkbox, a line on what it does under it, and what goes with it.
func option(title, desc string, extra, right gunim.Node) gunim.Node {
	c := widget.NewCheckbox(title)
	c.SetChecked(true, nil)
	kids := []gunim.Node{c, pad(label(desc, inkQuiet), 0, 0, 0, 24)}
	if extra != nil {
		kids = append(kids, pad(extra, 6, 0, 0, 24))
	}
	body := col(2, kids...)
	if right == nil {
		return pad(body, 10, 0, 10, 0)
	}
	return pad(row(12, body, right).Grow(body, 1), 10, 0, 10, 0)
}

func smallButton(i *icon.Icon, s string) gunim.Node {
	b := widget.NewButton(s)
	b.Icon = i
	return b
}

func sectionWho() gunim.Node {
	anna := widget.NewChip("AB", "Anna Berg")
	add := widget.NewChip("", "Add a person")
	add.Icon = icon.Plus
	add.SetCross(false, nil)

	code := sized(label("QW7P-3XKD", widget.Ink), 15)
	code.Face = widget.MonoFont

	body := col(0,
		option("People you know", "Their kakel's key, remembered when you let them in.", row(8, anna, add), nil),
		option("A code", "Typed into Connect to Another kakel. Lasts until you make a new one.",
			row(10, code, smallButton(icon.Copy, "Copy"), smallButton(icon.RefreshCw, "New code")), nil),
		option("One-time links", "Each lets one person in, once.", nil, smallButton(icon.Link, "New link")),
		option("Ask me each time", "kakel asks before anyone gets in, known people too.", nil, nil),
	)
	return section("Who may come in", "Any of these lets a person in. Turn off the ones you don't use.", body, false)
}

func sectionLinks() gunim.Node {
	s := widget.NewSlider(0, 1)
	s.SetValue(.34, nil)
	value := widget.NewSized(strong("15 min", widget.Ink), 60, 0)
	// The ticks under the slider: a stock slider has no tick labels yet (#559), so they are a row of labels.
	a, b, c := widget.NewSpacer(), widget.NewSpacer(), widget.NewSpacer()
	ticks := row(0, sized(label("1 min", inkQuiet), 12), a, sized(label("15 min", inkQuiet), 12), b,
		sized(label("1 hour", inkQuiet), 12), c, sized(label("1 day", inkQuiet), 12)).Grow(a, 1).Grow(b, 1).Grow(c, 1)
	body := col(6, row(14, s, value).Grow(s, 1), pad(ticks, 0, 74, 0, 0))
	return section("Links last", "A link nobody opens stops working after this.", body, false)
}

func sectionGet() gunim.Node {
	seg := widget.NewSegmented("Everything", "Pick windows", "Read only")
	seg.Fit = true
	r := row(0, seg, widget.NewSpacer())
	return section("What they get", "Everything they see, they see live.", r, true)
}

// ---- footer and menu ----------------------------------------------------------

func footer() gunim.Node {
	discard := widget.NewButton("Discard")
	discard.Ghost = true
	save := widget.NewButton("Save changes")
	save.Kind = widget.ButtonPrimary
	sp := widget.NewSpacer()
	r := fill(row(10, label("You changed 2 things", inkSoft), sp, discard, save), sp)
	return col(0, widget.NewDivider(), tall(panel(r, geom.Insets{Top: 12, Right: 28, Bottom: 12, Left: 28}), 55))
}

// moreMenu is the menu the header's ··· button opens, drawn open as the mockup shows it.
func moreMenu() *widget.Menu {
	m := widget.NewMenu([]widget.MenuItem{
		{Label: "Pair work", Caption: true},
		{Label: "Rename", Icon: icon.Pencil, Hint: "F2"},
		{Label: "Copy invite link", Icon: icon.Link, Hint: "Ctrl L"},
		{Label: "Duplicate", Icon: icon.CopyPlus},
		{Label: "Share settings…", Icon: icon.Settings},
		{Label: "Delete share", Icon: icon.Trash2, Break: true},
	})
	m.MinWidth = 236
	m.Highlight(2)
	return m
}

// screen is the whole window but the open menu: the title bar over the sidebar and the page.
func screen() gunim.Node {
	t := tabs()
	main := col(0, header(), pad(t, 16, 0, 0, 0), footer())
	main.Grow(t, 1)
	side := widget.NewSized(sidebar(), 252, 0)
	split := widget.NewDivider()
	split.Axis = widget.Vertical
	body := row(0, side, split, main).Grow(main, 1)
	body.Cross = widget.CrossStretch
	page := col(0, titleBar(), widget.NewDivider(), body)
	return page.Grow(body, 1)
}

// menuLayer holds the open menu where the mockup has it, 1016 px in and 136 px down. It is a view of its own,
// mounted over the screen, as gunim has no overlay node yet (#555); a real app opens the menu from its button.
func menuLayer() gunim.Node {
	c := col(0, row(0, moreMenu()))
	c.Cross = widget.CrossStart
	return pad(c, 136, 0, 0, 1016)
}
