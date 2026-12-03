package widget

import (
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/anim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/theme"
)

// Labelled tokens.
var (
	// LabelledRoom is the narrowest a [Labelled]'s lead may be beside its
	// control. With less room, the lead stands above the control.
	LabelledRoom = theme.Length("labelled.room", 160)
	// LabelledGap is the room between the lead and the control beside
	// it, and LabelledUnder the room between them when the lead stands
	// above.
	LabelledGap   = theme.Length("labelled.gap", 16)
	LabelledUnder = theme.Length("labelled.under", 6)
)

// Labelled is a lead, as a setting's name and what it does, with its
// control at the end of the row, as a field or a switch. Where the row
// would leave the lead narrower than Room, it stands above its control
// instead, the control at the start under it, so a name never breaks a
// letter to a line. With Whole, it stands above as soon as it would not
// fit beside on one line. Once laid out, it glides from the one layout to the
// other on [Quick] as its width crosses that mark, and what is under it
// in a [Flex] moves with it. It takes no keys of its own.
type Labelled struct {
	anim.Group
	// Room is the narrowest the lead may be beside the control; unset,
	// it is [LabelledRoom]. Gap is the room between them side by side,
	// and Under the room between them with the lead above; unset, they
	// are [LabelledGap] and [LabelledUnder].
	Room, Gap, Under theme.Token[float32]
	// Whole keeps the lead on one line: it stands above the control as
	// soon as its own width does not fit beside it, as a code or a word
	// that must not wrap, Room or not.
	Whole bool

	lead, control gunim.Node
	// stacked is how far the lead has gone to standing above the control,
	// from 0 to 1, and laid that it has been laid out.
	stacked *anim.Float
	laid    bool
	// beside and above are the heights of the two layouts at the last
	// layout, and grew how far the last step took the height.
	beside, above, grew float32
}

// NewLabelled returns lead with control at the end of its row.
func NewLabelled(lead, control gunim.Node) *Labelled {
	l := &Labelled{lead: lead, control: control, stacked: anim.NewFloat(0)}
	l.Add(l.stacked)
	return l
}

// Stacked reports whether the lead stands above the control, or is on its
// way there.
func (l *Labelled) Stacked() bool { return l.stacked.Target() > 0.5 }

// Children implements [gunim.Composite].
func (l *Labelled) Children() []gunim.Node { return []gunim.Node{l.lead, l.control} }

// Step implements [gunim.Animator], and keeps how far the height moved.
func (l *Labelled) Step(dt time.Duration) bool {
	was := l.stacked.Value()
	moving := l.Group.Step(dt)
	l.grew = (l.above - l.beside) * (l.stacked.Value() - was)
	return moving
}

// SizeMoved implements [gunim.SizeMover]: the height glides between the
// two layouts.
func (l *Labelled) SizeMoved() geom.Size { return geom.Sz(0, l.grew) }

// tok is t's value in th, or def's where t is unset.
func tok(t, def theme.Token[float32], th *theme.Live) float32 {
	if t.Key() != "" {
		return t.Get(th)
	}
	return def.Get(th)
}

// Layout implements [gunim.Node]: as wide as it is given, the control at
// its natural size. Side by side, the lead takes the rest and both are
// centred on the row; above, the lead takes the whole width and the
// control stands under it at the start. On the way, each part is where
// the glide has it.
func (l *Labelled) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	th := f.Theme
	gap, below := tok(l.Gap, LabelledGap, th), tok(l.Under, LabelledUnder, th)
	var lead, ctl gunim.Child
	for k := range kids.All {
		switch k.Node() {
		case l.lead:
			lead = k
		case l.control:
			ctl = k
		}
	}
	cs := ctl.Layout(gunim.Constraints{Max: c.Max})
	w := c.Max.W
	if w <= 0 {
		// Unbounded: the lead as wide as it would be, beside.
		w = lead.Layout(gunim.Constraints{}).W + gap + cs.W
	}
	room := w - gap - cs.W
	need := tok(l.Room, LabelledRoom, th)
	if l.Whole {
		// The lead's own width, unbounded, is the least it takes.
		need = lead.Layout(gunim.Constraints{}).W
	}
	stack := room < need
	if l.laid {
		l.stacked.Animate(anim.OnOff(stack), Quick.Get(th))
	} else {
		l.stacked.Jump(anim.OnOff(stack))
	}
	l.laid = true
	t := clamp01(l.stacked.Value())
	// The lead is set as wide as the layout it goes to gives it, so it
	// never wraps narrower on the way; only the places glide.
	lw := max(room, 0)
	if stack {
		lw = w
	}
	ls := lead.Layout(gunim.Constraints{Min: geom.Sz(lw, 0), Max: geom.Sz(lw, c.Max.H)})
	l.beside, l.above = max(ls.H, cs.H), ls.H+below+cs.H
	h := lerp(l.beside, l.above, t)
	lead.Place(geom.Pt(0, lerp((l.beside-ls.H)/2, 0, t)))
	ctl.Place(geom.Pt(lerp(w-cs.W, 0, t), lerp((l.beside-cs.H)/2, ls.H+below, t)))
	return c.Constrain(geom.Sz(w, h))
}

// Paint implements [gunim.Node].
func (l *Labelled) Paint(p *paint.Painter, _ gunim.Frame, _ geom.Size, kids gunim.Children) {
	for k := range kids.All {
		k.Paint(p)
	}
}
