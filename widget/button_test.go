package widget

import (
	"testing"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/paint"
)

// focusProbe returns what reports the node with the keyboard in w, the stage's window.
func focusProbe(t *testing.T, w *gunim.Window, run func(int)) func() gunim.Node {
	t.Helper()
	var focused gunim.Node
	gunim.RegisterPatch(w, "stage", func(_ gunim.Node, _ probeFocus, u *gunim.UI) { focused = u.Focused() })
	return func() gunim.Node {
		t.Helper()
		if err := w.Client().Patch("stage", probeFocus{}); err != nil {
			t.Fatal(err)
		}
		run(1)
		return focused
	}
}

type enable struct{}

func TestOnClickActsInTheWindowAndSendsWhatItReturns(t *testing.T) {
	b := NewButton("Go")
	var ui *gunim.UI
	answer := gunim.Intent(pressed{1})
	b.OnClick = func(u *gunim.UI) gunim.Intent {
		ui = u
		return answer
	}
	w, run := stage(t, &frame{child: b, size: geom.Sz(200, 40)})
	click(w, 10, 10)
	run(1)
	if ui == nil {
		t.Fatal("OnClick ran without the window's UI")
	}
	if got := sent(w); len(got) != 1 || got[0] != (pressed{1}) {
		t.Fatalf("a click sent %v, want pressed{1}", got)
	}
	answer = nil
	click(w, 10, 10)
	run(1)
	quiet(t, w, "an OnClick that returns nil")
	if in := Sends(pressed{2})(nil); in != (pressed{2}) {
		t.Fatalf("Sends returned %v", in)
	}
}

func TestADisabledButtonTakesNoClickKeyOrFocus(t *testing.T) {
	a, b, c := NewButton("A"), NewButton("B"), NewButton("C")
	b.OnClick = Sends(pressed{1})
	b.Disabled = true
	w, run := stage(t, &frame{child: Row(a, b, c), size: geom.Sz(400, 36)})
	focused := focusProbe(t, w, run)
	run(1)
	// B sits after A and the row's gap.
	mid := geom.Pt(a.size.W+8+b.size.W/2, 18)
	w.Input(input.PointerMove{Pos: mid})
	w.Input(input.PointerDown{Pos: mid, Clicks: 1})
	w.Input(input.PointerUp{Pos: mid})
	run(1)
	if n := len(sent(w)); n != 0 {
		t.Fatalf("clicked while disabled, the button sent %d intents", n)
	}
	tab(w, run, 0)
	tab(w, run, 0)
	if f := focused(); f != c {
		t.Fatalf("two Tabs put the keyboard on %T %p, want C past the disabled B", f, f)
	}
	if d := b.dim.Value(); d != 1 {
		t.Fatalf("the button made disabled is %v of the way faint, want all the way from the start", d)
	}

	// Enabled again, it fades back and takes the click.
	gunim.RegisterPatch(w, "stage", func(_ gunim.Node, _ enable, _ *gunim.UI) { b.Disabled = false })
	if err := w.Client().Patch("stage", enable{}); err != nil {
		t.Fatal(err)
	}
	run(2)
	if d := b.dim.Value(); d <= 0 || d >= 1 {
		t.Fatalf("a frame after enabling, the button is %v of the way faint, want part way back", d)
	}
	w.Input(input.PointerDown{Pos: mid, Clicks: 1})
	w.Input(input.PointerUp{Pos: mid})
	run(1)
	if n := len(sent(w)); n != 1 {
		t.Fatalf("clicked once enabled, the button sent %d intents, want 1", n)
	}
}

func TestADisabledButtonLetsARightClickPassToTheMenuRoundIt(t *testing.T) {
	b := NewButton("Delete")
	b.Disabled = true
	rights := 0
	fr := &frame{child: Row(b), size: geom.Sz(300, 40), handle: func(e input.Event, _ *gunim.UI) bool {
		if d, ok := e.(input.PointerDown); ok && d.Button == input.ButtonSecondary {
			rights++
			return true
		}
		return false
	}}
	w, run := stage(t, fr)
	rightClick(w, b.size.W/2, b.size.H/2)
	run(1)
	if rights != 1 {
		t.Fatalf("a right click on a disabled button reached the frame round it %d times, want once", rights)
	}
}

func TestLabelledControlsDrawInsideANarrowBox(t *testing.T) {
	long := "A label far too long for the narrow box it is given here"
	b := NewButton(long)
	ib := NewButton(long)
	ib.Icon = icon.Copy
	cb, sw := NewCheckbox(long), NewSwitch(long)
	for _, n := range []gunim.Node{b, ib, cb, sw} {
		box := n.Layout(gunim.Constraints{Max: geom.Sz(120, 100)}, gunim.Frame{Scale: 1}, gunim.Children{})
		if box.W > 120 {
			t.Fatalf("%T laid out %v wide in 120", n, box.W)
		}
		if bad := spills(painted(n, box), box, ringReach); len(bad) > 0 {
			t.Fatalf("%T drew past its %v box: %v", n, box, bad)
		}
	}
}

func TestAButtonThatKeepsFocusLeavesTheKeyboardOnAClick(t *testing.T) {
	field, b := NewTextField(), NewButton("Go")
	b.KeepFocus = true
	b.OnClick = Sends(pressed{1})
	w, run := stage(t, &frame{child: Column(field, b), size: geom.Sz(300, 200)})
	focused := focusProbe(t, w, run)
	click(w, 20, 10)
	run(1)
	top := FieldHeight.Default() + Gap.Default()
	click(w, 20, top+10)
	run(1)
	if f := focused(); f != field {
		t.Fatalf("a click on the button moved the keyboard to %T, want it left in the field", f)
	}
	if got := sent(w); len(got) != 1 {
		t.Fatalf("the click sent %v, want the button's intent", got)
	}
	tab(w, run, 0)
	if f := focused(); f != b {
		t.Fatalf("Tab from the field put the keyboard on %T, want the button", f)
	}
}

// A button that wraps sets a label too long for its width on more lines, grows taller to hold them, and draws them
// all inside its box, with an icon too. A label that fits, and a button that doesn't wrap, keep one line's height.
func TestAButtonThatWrapsGrowsToHoldItsLabel(t *testing.T) {
	long := "A label far too long for the narrow box it is given here"
	f := gunim.Frame{Scale: 1}
	in := gunim.Constraints{Max: geom.Sz(120, 1000)}
	one := NewButton(long).Layout(in, f, gunim.Children{})
	short := NewButton("Go")
	short.Wrap = true
	if got := short.Layout(in, f, gunim.Children{}); got.H != one.H {
		t.Fatalf("a short label that wraps is %v high, want one line's %v", got.H, one.H)
	}
	for _, withIcon := range []bool{false, true} {
		b := NewButton(long)
		b.Wrap = true
		if withIcon {
			b.Icon = icon.Copy
		}
		box := b.Layout(in, f, gunim.Children{})
		if box.W != 120 || box.H < 3*one.H/2 {
			t.Fatalf("with icon %v: a long label that wraps is %v, want 120 wide and taller than %v", withIcon, box, one.H)
		}
		ops := painted(b, box)
		if bad := spills(ops, box, ringReach); len(bad) > 0 {
			t.Fatalf("with icon %v: drew past its %v box: %v", withIcon, box, bad)
		}
		var lines int
		for _, op := range ops {
			if _, ok := op.(*paint.TextOp); ok {
				lines++
			}
		}
		if lines < 2 {
			t.Fatalf("with icon %v: %d lines of text, want the label on more than one", withIcon, lines)
		}
	}
	// With room, a long label that wraps is one line, as without Wrap.
	b := NewButton(long)
	b.Wrap = true
	if got, want := b.Layout(gunim.Constraints{Max: geom.Sz(2000, 1000)}, f, gunim.Children{}), NewButton(long).Layout(gunim.Constraints{Max: geom.Sz(2000, 1000)}, f, gunim.Children{}); got != want {
		t.Fatalf("with room, a button that wraps is %v, want %v", got, want)
	}
}

// A button that wraps still takes a click anywhere on its lines, and says its whole label.
func TestAButtonThatWrapsTakesAClickOnItsLowerLines(t *testing.T) {
	b := NewButton("A label far too long for the narrow box it is given here")
	b.Wrap = true
	b.OnClick = Sends(pressed{1})
	w, run := stage(t, &frame{child: Column(b), size: geom.Sz(120, 400)})
	run(1)
	click(w, 60, b.size.H-6)
	run(1)
	if got := sent(w); len(got) != 1 {
		t.Fatalf("a click on the last line sent %v", got)
	}
	if info := b.Access(); info.Name != b.Label {
		t.Fatalf("the button says %q", info.Name)
	}
}

// Given too little height for every line, a button that wraps shows the lines that fit, inside its box, and the last
// ends in "…". A very narrow one keeps its lines inside the padding Paint leaves.
func TestAButtonThatWrapsKeepsToAShortHeightAndANarrowWidth(t *testing.T) {
	long := "A label far too long for the narrow box it is given here"
	f := gunim.Frame{Scale: 1}
	one := NewButton(long).Layout(gunim.Constraints{Max: geom.Sz(120, 1000)}, f, gunim.Children{})
	b := NewButton(long)
	b.Wrap = true
	tall := b.Layout(gunim.Constraints{Max: geom.Sz(120, 1000)}, f, gunim.Children{})
	short := geom.Sz(120, one.H*2)
	box := b.Layout(gunim.Constraints{Max: short}, f, gunim.Children{})
	if box.H > short.H || box.H >= tall.H {
		t.Fatalf("in %v a button that wraps is %v, %v with room", short, box, tall)
	}
	if !b.lines.p.Truncated {
		t.Fatal("the lines that don't fit weren't cut")
	}
	if bad := spills(painted(b, box), box, ringReach); len(bad) > 0 {
		t.Fatalf("in a short box it drew past its %v box: %v", box, bad)
	}
	for _, w := range []float32{40, 60} {
		n := NewButton(long)
		n.Wrap = true
		box := n.Layout(gunim.Constraints{Max: geom.Sz(w, 1000)}, f, gunim.Children{})
		if bad := spills(painted(n, box), box, ringReach); len(bad) > 0 {
			t.Fatalf("%v wide, it drew past its %v box: %v", w, box, bad)
		}
	}
}

// In a column, which gives its children no height limit, and in a row, which gives them no width limit, a button that
// wraps does so only for a width limit, with every line it needs.
func TestAButtonThatWrapsInAColumnTakesEveryLine(t *testing.T) {
	long := "A label far too long for the narrow box it is given here"
	b := NewButton(long)
	b.Wrap = true
	_, run := stage(t, &frame{child: Column(b), size: geom.Sz(120, 400)})
	run(1)
	one := NewButton(long).Layout(gunim.Constraints{Max: geom.Sz(120, 1000)}, gunim.Frame{Scale: 1}, gunim.Children{})
	if b.size.W != 120 || b.size.H < 2*one.H || b.lines.p.Truncated {
		t.Fatalf("in a column 120 wide a button that wraps is %v, cut %v", b.size, b.lines.p.Truncated)
	}
	r := NewButton(long)
	r.Wrap = true
	_, run = stage(t, &frame{child: Row(r), size: geom.Sz(2000, 400)})
	run(1)
	if r.size.H != one.H {
		t.Fatalf("in a row with room a button that wraps is %v high, want one line's %v", r.size.H, one.H)
	}
}
