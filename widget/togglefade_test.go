package widget

import (
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/input"
)

// A tick box or a switch whose label is cut short fades it out where it
// is cut, with no ellipsis, and shows the whole label in a tooltip while
// the pointer rests on it. One whose label fits does neither, on every
// frame.
func TestACutToggleLabelFadesAndShowsWholeInATooltip(t *testing.T) {
	const long = "deploy@web: ~/app on a machine with a very long name indeed"
	for name, make := range map[string]func() (gunim.Node, *toggle){
		"checkbox": func() (gunim.Node, *toggle) { c := NewCheckbox(long); return c, &c.toggle },
		"switch":   func() (gunim.Node, *toggle) { s := NewSwitch(long); return s, &s.toggle },
	} {
		t.Run(name, func(t *testing.T) {
			n, tg := make()
			fr := &frame{child: Row(n), size: geom.Sz(160, 40)}
			w, run := stage(t, fr)
			for i := range 3 {
				run(1)
				ops := textOps(w.Offscreen().Ops())
				if len(ops) != 1 {
					t.Fatalf("frame %d drew %d text ops, want the label alone", i, len(ops))
				}
				if o := ops[0]; o.FadeTo <= o.FadeFrom || o.FadeTo-o.FadeFrom != TextFade.Default() {
					t.Fatalf("frame %d: the cut label fades from %v to %v, want a fade of %v at its end", i, o.FadeFrom, o.FadeTo, TextFade.Default())
				}
			}
			w.Input(input.PointerMove{Pos: geom.Pt(10, 10), Time: time.Now()})
			run(60)
			if tg.tip.popup == nil || tg.tip.text != long {
				t.Fatalf("over the cut label the tooltip is up %v saying %q, want the whole label", tg.tip.popup != nil, tg.tip.text)
			}

			tg.Tooltip = "What it does"
			if got := tg.tipText(); got != "What it does" {
				t.Fatalf("with a tooltip of its own it says %q", got)
			}
			tg.Tooltip = ""

			fr.size = geom.Sz(900, 40)
			for i := range 3 {
				run(1)
				ops := textOps(w.Offscreen().Ops())
				if len(ops) != 1 || ops[0].FadeTo > ops[0].FadeFrom {
					t.Fatalf("frame %d: the label that fits drew %d ops, faded", i, len(ops))
				}
			}
			w.Input(input.PointerMove{Pos: geom.Pt(12, 10), Time: time.Now()})
			run(60)
			if tg.tip.popup != nil || tg.tipText() != "" {
				t.Fatalf("over the label that fits the tooltip is up %v saying %q, want none", tg.tip.popup != nil, tg.tipText())
			}
		})
	}
}
