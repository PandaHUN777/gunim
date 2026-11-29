package paint

import (
	"testing"

	"github.com/marrasen/gunim/geom"
)

// benchDamage times Damage over two frames of n ops: still, or with a
// few dots that come and go early in it, or with everything moved, as
// in a scroll.
func benchDamage(b *testing.B, n int, frame func(p *Painter, odd bool)) {
	var p Painter
	odd := false
	p.Reset()
	frame(&p, odd)
	for b.Loop() {
		odd = !odd
		p.Reset()
		frame(&p, odd)
		_ = p.DamageRects()
	}
}

func BenchmarkDamageOfAStillFrame(b *testing.B) {
	benchDamage(b, 20000, func(p *Painter, _ bool) {
		for i := range 20000 {
			p.RRect(geom.Rc(float32(i%100*10), float32(i/100*5), 8, 4), 0, dark)
		}
	})
}

func BenchmarkDamageOfDotsComingEarly(b *testing.B) {
	benchDamage(b, 20000, func(p *Painter, odd bool) {
		dots := 5
		if odd {
			dots = 40
		}
		for i := range dots {
			p.RRect(geom.Rc(float32(i*3), 0, 2, 2), 0, light)
		}
		for i := range 20000 {
			p.RRect(geom.Rc(float32(i%100*10), float32(10+i/100*5), 8, 4), 0, dark)
		}
	})
}

func BenchmarkDamageOfAScroll(b *testing.B) {
	benchDamage(b, 20000, func(p *Painter, odd bool) {
		dy := float32(0)
		if odd {
			dy = 3
		}
		for i := range 20000 {
			p.RRect(geom.Rc(float32(i%100*10), dy+float32(i/100*5), 8, 4), 0, dark)
		}
	})
}

// BenchmarkDamageOfPartsChangedInManyBoxes is 200 boxes over a wide window, each with a still frame round 48 small
// parts that change colour every frame, and a glow that comes and goes on some: ports lighting up as a cable is drawn.
func BenchmarkDamageOfPartsChangedInManyBoxes(b *testing.B) {
	benchDamage(b, 12000, func(p *Painter, odd bool) {
		fill := dark
		if odd {
			fill = light
		}
		for box := range 200 {
			x, y := float32(box%20*128), float32(box/20*142)
			for i := range 12 {
				p.RRect(geom.Rc(x, y+float32(i*7), 116, 6), 2, dark)
			}
			for i := range 48 {
				at := geom.Rc(x+float32(i%2*100), y+float32(i/2*3), 9, 9)
				if odd && i%32 == 0 {
					p.RRect(at.Inset(geom.Uniform(-6)), 6, light)
				}
				p.RRect(at, 4, fill)
			}
		}
	})
}

// BenchmarkRecordingInsideLayers is 12 000 small ops recorded inside two open layers, as a plane's parts are inside
// its camera: each op widens both layers' bounds.
func BenchmarkRecordingInsideLayers(b *testing.B) {
	var p Painter
	for b.Loop() {
		p.Reset()
		outer := p.Layer(LayerOpts{Bounds: geom.Rc(0, 0, 2560, 1420), Opacity: 1})
		inner := p.Layer(LayerOpts{Bounds: geom.Rc(0, 0, 2560, 1420), Opacity: 1})
		for i := range 12000 {
			p.RRect(geom.Rc(float32(i%100*25), float32(i/100*11), 9, 9), 4, dark)
		}
		inner()
		outer()
	}
}
