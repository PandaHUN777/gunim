//go:build js && wasm

package web

import (
	"errors"
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/marrasen/gunim/driver"
	"github.com/marrasen/gunim/geom"
)

// browserError is what the browser threw or rejected a promise with. Name is the
// kind, as AbortError for a share the user closed.
type browserError struct{ name, message string }

func (e *browserError) Error() string {
	switch {
	case e.name == "":
		return "web: " + e.message
	case e.message == "":
		return "web: " + e.name
	}
	return "web: " + e.name + ": " + e.message
}

// errorOf reads what the browser threw. It is usually an Error or a DOMException,
// but a promise can reject with anything.
func errorOf(v js.Value) *browserError {
	if v.Type() == js.TypeObject {
		name, message := v.Get("name"), v.Get("message")
		if name.Type() == js.TypeString || message.Type() == js.TypeString {
			e := &browserError{}
			if name.Type() == js.TypeString {
				e.name = name.String()
			}
			if message.Type() == js.TypeString {
				e.message = message.String()
			}
			return e
		}
	}
	return &browserError{message: js.Global().Call("String", v).String()}
}

// call calls a browser method, and returns what it throws as an error, where
// syscall/js would raise a panic that ends the program.
func call(target js.Value, method string, args ...any) (value js.Value, err error) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case js.Error:
			err = errorOf(r.Value)
		default:
			err = fmt.Errorf("web: %s: %v", method, r)
		}
	}()
	return target.Call(method, args...), nil
}

// errNoAnswer is the error from a browser that has not settled a promise in time.
var errNoAnswer = errors.New("web: the browser has not answered")

// await waits on a browser promise without blocking JavaScript's event loop. A
// limit above zero gives up after that long.
func await(p js.Value, limit time.Duration) (js.Value, error) {
	type answer struct {
		value js.Value
		err   error
	}
	done := make(chan answer, 1)
	var resolve, reject js.Func
	// They are let go as the promise settles, however long after giving up: the
	// browser may yet call one of them.
	settle := func(a answer) {
		done <- a
		resolve.Release()
		reject.Release()
	}
	resolve = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v := js.Undefined()
		if len(a) > 0 {
			v = a[0]
		}
		settle(answer{value: v})
		return nil
	})
	reject = js.FuncOf(func(_ js.Value, a []js.Value) any {
		v := js.Undefined()
		if len(a) > 0 {
			v = a[0]
		}
		settle(answer{err: errorOf(v)})
		return nil
	})
	p.Call("then", resolve, reject)
	var giveUp <-chan time.Time
	if limit > 0 {
		t := time.NewTimer(limit)
		defer t.Stop()
		giveUp = t.C
	}
	select {
	case a := <-done:
		return a.value, a.err
	case <-giveUp:
		return js.Undefined(), errNoAnswer
	}
}

// clipboardWait is how long the clipboard may hold up its caller, which is the
// window's own goroutine: the window draws nothing meanwhile. A browser can ask the
// user first, with a permission prompt or Firefox's Paste button, and the user may
// never answer.
var clipboardWait = 3 * time.Second

func clipboardCall(method string, args ...any) (js.Value, error) {
	c := js.Global().Get("navigator").Get("clipboard")
	if c.IsUndefined() || c.Get(method).IsUndefined() {
		return js.Undefined(), errors.ErrUnsupported
	}
	p, err := call(c, method, args...)
	if err != nil {
		return js.Undefined(), err
	}
	return await(p, clipboardWait)
}

// Clipboard reads the system's clipboard, if the browser allows it. It waits
// clipboardWait at most for the browser's answer. On a paste key the program got, as
// one that claims the keys does, it is the text the browser pastes on that key, with
// no prompt: see keyPaste.
func (w *Window) Clipboard() (string, error) {
	if text, ok := w.d.pastedText(w); ok {
		return text, nil
	}
	v, err := clipboardCall("readText")
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

// SetClipboard writes the system's clipboard, if the browser allows it. It waits
// clipboardWait at most for the browser's answer.
func (w *Window) SetClipboard(s string) error {
	w.d.clipboardChanges()
	_, err := clipboardCall("writeText", s)
	return err
}

// Shoot has fn called with the next frame drawn.
func (w *Window) Shoot(fn func(*image.RGBA)) { w.d.mu.Lock(); w.shot = fn; w.d.mu.Unlock(); w.d.kick() }

// keepShot puts back a shot whose frame could not draw, for a later frame, unless
// a newer shot has taken its place.
func (w *Window) keepShot(fn func(*image.RGBA)) {
	w.d.mu.Lock()
	if w.shot == nil {
		w.shot = fn
	}
	w.d.mu.Unlock()
}

// SetTitle sets the page's title, for a window that fills the canvas.
func (w *Window) SetTitle(title string) {
	if w.fills {
		js.Global().Get("document").Set("title", title)
	}
}

// ShowKeyboard focuses what takes text, which brings up a phone's keyboard.
func (w *Window) ShowKeyboard() {
	w.d.syncText(w)
	w.d.text.Call("focus", map[string]any{"preventScroll": true})
}

// SetTextBox says where the text being edited is.
func (w *Window) SetTextBox(r geom.Rect) { w.d.mu.Lock(); w.textBox = r; w.d.mu.Unlock() }

// SafeArea returns what a phone's notch and corners take from the canvas.
func (w *Window) SafeArea() geom.Insets {
	w.d.mu.Lock()
	defer w.d.mu.Unlock()
	if !w.fills {
		return geom.Insets{}
	}
	return w.d.safe
}

// KeyboardCover returns how much of the canvas a phone's keyboard covers.
func (w *Window) KeyboardCover() float32 {
	w.d.mu.Lock()
	defer w.d.mu.Unlock()
	if !w.fills {
		return 0
	}
	return w.d.keyboard
}

// ContentOrigin returns where the window is on the canvas.
func (w *Window) ContentOrigin() (image.Point, error) {
	w.d.mu.Lock()
	at, scale := w.rectLocked().Min, w.d.scale
	w.d.mu.Unlock()
	r := w.d.canvas.Call("getBoundingClientRect")
	return image.Pt(int(math.Round((float64(at.X)+r.Get("left").Float())*float64(scale))), int(math.Round((float64(at.Y)+r.Get("top").Float())*float64(scale)))), nil
}

// SetTextCaret puts what takes text at the caret, so input methods open beside it.
func (w *Window) SetTextCaret(r geom.Rect) {
	w.d.mu.Lock()
	at := w.rectLocked().Min
	w.d.mu.Unlock()
	cr := w.d.canvas.Call("getBoundingClientRect")
	style := w.d.text.Get("style")
	style.Set("left", strconv.FormatFloat(cr.Get("left").Float()+float64(r.Min.X+at.X), 'f', -1, 64)+"px")
	style.Set("top", strconv.FormatFloat(cr.Get("top").Float()+float64(r.Min.Y+at.Y), 'f', -1, 64)+"px")
}
func (d *Driver) viewportChanged() { d.readViewport(true) }

// viewport is what the browser says of the page's view, in CSS pixels down from
// the viewport's top, for keyboardCover.
type viewport struct {
	// inner is the layout viewport's height, and held what it was as typing began:
	// a visual viewport shorter than that is a keyboard's doing.
	inner, held float64
	// visual says the page has a visual viewport at its own scale, whose top and
	// height are visualTop and visualHeight.
	visual                  bool
	visualTop, visualHeight float64
	// keys says the browser lays its keyboard over the page and says where it is:
	// keysTop down and keysHeight tall, no height for no keyboard.
	keys                bool
	keysTop, keysHeight float64
	// guess is how tall the keyboard was as the browser began to lay it over the
	// page, while it has yet to say where it is: it says so only as the keyboard
	// next moves.
	guess float64
	// edge is the canvas's bottom edge.
	edge float64
}

// keyboardCover returns where a phone's keyboard begins, down from the viewport's
// top, and how much of the canvas it covers. It covers the canvas only where the
// canvas reaches down to it, as a canvas in the middle of a page has its own bottom
// edge.
func keyboardCover(v viewport) (line float64, cover float32) {
	if v.keys {
		if v.keysHeight <= 0 {
			if v.guess > 0 {
				line = v.inner - v.guess
				return line, float32(max(0, v.edge-line))
			}
			return v.inner, 0
		}
		return v.keysTop, float32(max(0, v.edge-v.keysTop))
	}
	line = v.inner
	if v.visual {
		line = v.visualTop + v.visualHeight
	}
	if v.held-line > 0 {
		cover = float32(max(0, v.edge-line))
	}
	return line, cover
}

// readViewport takes in where the keyboard and safe area are, and with keepField
// brings a field the keyboard covers back into view. A scroll by the user leaves
// keepField off, or the page would pull them back.
func (d *Driver) readViewport(keepField bool) {
	win := js.Global()
	v := viewport{inner: win.Get("innerHeight").Float()}
	if vv := win.Get("visualViewport"); !vv.IsUndefined() && !vv.IsNull() && math.Abs(vv.Get("scale").Float()-1) < .05 {
		v.visual, v.visualTop, v.visualHeight = true, vv.Get("offsetTop").Float(), vv.Get("height").Float()
	}
	v.edge = d.canvas.Call("getBoundingClientRect").Get("bottom").Float()
	d.mu.Lock()
	if d.typing == nil || d.viewportHeight == 0 {
		d.viewportHeight = v.inner
	}
	v.held, v.keys = d.viewportHeight, d.keysOver
	if d.typing != nil {
		v.guess = d.keysGuess
	}
	d.mu.Unlock()
	if v.keys {
		r := d.virtualKeys.Get("boundingRect")
		v.keysTop, v.keysHeight = r.Get("top").Float(), r.Get("height").Float()
	}
	bottom, cover := keyboardCover(v)
	style := win.Call("getComputedStyle", d.safeProbe)
	read := func(name string) float32 {
		v, _ := strconv.ParseFloat(strings.TrimSuffix(style.Get(name).String(), "px"), 32)
		return float32(v)
	}
	safe := geom.Insets{Top: read("paddingTop"), Right: read("paddingRight"), Bottom: read("paddingBottom"), Left: read("paddingLeft")}
	d.mu.Lock()
	if !v.keys {
		d.keysTall = max(0, v.held-bottom)
	}
	changed := safe != d.safe || cover != d.keyboard
	d.safe, d.keyboard = safe, cover
	ws := append([]*Window(nil), d.windows...)
	typing := d.typing
	d.mu.Unlock()
	if changed {
		for _, w := range ws {
			w.in.Push(driver.Redraw{})
		}
	}
	if keepField && cover > 0 && typing != nil {
		d.mu.Lock()
		box := typing.textBox.Add(typing.rectLocked().Min)
		d.mu.Unlock()
		cr := d.canvas.Call("getBoundingClientRect")
		if delta := cr.Get("top").Float() + float64(box.Max.Y) - bottom + 8; delta > 0 {
			win.Call("scrollBy", 0, delta)
		}
	}
	d.resized()
}

// overlayKeys has the browser lay its keyboard over the page and say where it is,
// or shrink the page's view for it again, where the browser can do the first
// (Chrome's VirtualKeyboard). Only a page filling the screen has it: there the
// canvas is pinned, so the view need not shrink for the page to scroll a field up
// into it, and the shrinking view is what a browser gets wrong in full screen, as
// Chrome does on a phone with its camera in the screen, leaving the bottom of the
// page under its keyboard. A page in a browser's window scrolls, and needs the
// view to shrink.
func (d *Driver) overlayKeys(on bool) {
	d.mu.Lock()
	same := d.keysOver == on || !d.virtualKeys.Truthy()
	if !same {
		// A keyboard up already stays as tall as it was, until the browser says
		// where it is. Given back, the view shrinks for it again.
		d.keysOver, d.keysGuess = on, 0
		if on {
			d.keysGuess = d.keysTall
		}
	}
	d.mu.Unlock()
	if same {
		return
	}
	d.virtualKeys.Set("overlaysContent", on)
	d.viewportChanged()
}

// keysMoved hears the browser say where its keyboard is.
func (d *Driver) keysMoved() {
	d.mu.Lock()
	d.keysGuess = 0
	d.mu.Unlock()
	d.viewportChanged()
}

func (d *Driver) listenViewport(doc js.Value) {
	probe := doc.Call("createElement", "div")
	probe.Get("style").Set("cssText", "position:fixed;visibility:hidden;pointer-events:none;padding:env(safe-area-inset-top) env(safe-area-inset-right) env(safe-area-inset-bottom) env(safe-area-inset-left)")
	doc.Get("body").Call("appendChild", probe)
	d.safeProbe = probe
	vv := js.Global().Get("visualViewport")
	if !vv.IsUndefined() && !vv.IsNull() {
		d.on(vv, "resize", true, func(js.Value) { d.viewportChanged() })
		d.on(vv, "scroll", true, func(js.Value) { d.viewportChanged() })
	}
	if vk := js.Global().Get("navigator").Get("virtualKeyboard"); vk.Truthy() {
		d.virtualKeys = vk
		d.on(vk, "geometrychange", true, func(js.Value) { d.keysMoved() })
	}
	d.on(js.Global(), "orientationchange", true, func(js.Value) { d.mu.Lock(); d.viewportHeight = 0; d.mu.Unlock(); d.viewportChanged() })
	d.on(js.Global(), "resize", true, func(js.Value) { d.viewportChanged() })
	// The page scrolling moves the canvas against the keyboard.
	d.on(js.Global(), "scroll", true, func(js.Value) { d.readViewport(false) })
	d.viewportChanged()
}

var (
	_ driver.TextStater      = (*Window)(nil)
	_ driver.TextBoxPlacer   = (*Window)(nil)
	_ driver.KeyboardShower  = (*Window)(nil)
	_ driver.SafeAreaer      = (*Window)(nil)
	_ driver.KeyboardCoverer = (*Window)(nil)
	_ driver.Shooter         = (*Window)(nil)
	_ driver.Positioner      = (*Window)(nil)
	_ driver.Titler          = (*Window)(nil)
)
