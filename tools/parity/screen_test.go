package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
)

// The screen lays out and steps in an offscreen window at both zooms, at the mockup's size and in rooms far too
// small for it, with no panic.
func TestScreenLaysOut(t *testing.T) {
	fs, err := loadFaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, zoom := range []float32{1, 2} {
		for _, size := range []geom.Size{geom.Sz(pageW, pageH), geom.Sz(480, 320), geom.Sz(1, 1)} {
			w := gunim.NewOffscreenWith(gunim.WindowOptions{Size: geom.Sz(size.W*zoom, size.H*zoom), Theme: appTheme(fs), Zoom: zoom})
			if err := mount(w); err != nil {
				t.Fatal(err)
			}
			for range 30 {
				w.Frame(time.Second / 60)
			}
		}
	}
}

// Every node the screen is built of is one of gunim's stock widgets: the port stays a check of what gunim gives an
// app, and a part gunim lacks is left out of it.
func TestScreenIsStock(t *testing.T) {
	const stock = "github.com/marrasen/gunim/widget"
	var walk func(n gunim.Node, path string)
	walk = func(n gunim.Node, path string) {
		typ := reflect.TypeOf(n)
		for typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		if typ.PkgPath() != stock {
			t.Errorf("%s%s is from %q, not %s", path, typ.Name(), typ.PkgPath(), stock)
		}
		if c, ok := n.(gunim.Composite); ok {
			for _, kid := range c.Children() {
				walk(kid, path+typ.Name()+" > ")
			}
		}
	}
	walk(screen(), "")
	walk(menuLayer(), "")
}
