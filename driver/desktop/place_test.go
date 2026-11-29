//go:build linux || windows || darwin

package desktop

import (
	"errors"
	"image/color"
	"testing"
	"time"

	"github.com/marrasen/gunim/driver"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/paint"
)

// Work handed to the main thread with later runs there and not in the caller. The frame presented next waits for it,
// the frame after waits for nothing, and Present returns what went wrong in it.
func TestAFrameWaitsForWorkHandedToTheMainThread(t *testing.T) {
	d := &Driver{posted: make(chan struct{}, 1)}
	w := &Window{d: d, frames: make(chan frame, 1), quit: make(chan struct{})}
	refused := errors.New("refused")
	ran := false
	if err := w.later(func() error { ran = true; return refused }); err != nil {
		t.Fatal(err)
	}
	if ran {
		t.Fatal("the work ran in the caller, want it left for the main thread")
	}
	if err := w.Present(nil, nil); err != nil {
		t.Fatal(err)
	}
	first := <-w.frames
	select {
	case <-first.placed:
		t.Fatal("the frame is free to draw before the main thread has run the work")
	default:
	}
	d.runTasks()
	select {
	case <-first.placed:
	default:
		t.Fatal("the work has run, and the frame still waits")
	}
	if err := w.Present(nil, nil); !errors.Is(err, refused) {
		t.Fatalf("the next Present returned %v, want the work's error", err)
	}

	// A frame with no work handed over since the frame before waits for nothing
	w = &Window{d: d, frames: make(chan frame, 1), quit: make(chan struct{})}
	if err := w.later(func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	d.runTasks()
	for i, waits := range []bool{true, false} {
		if err := w.Present(nil, nil); err != nil {
			t.Fatal(err)
		}
		if f := <-w.frames; (f.placed != nil) != waits {
			t.Fatalf("frame %d waits for the main thread %v, want %v", i, f.placed != nil, waits)
		}
	}
}

// later returns an error, and leaves no frame waiting, once the driver has stopped.
func TestWorkForAStoppedDriverIsRefused(t *testing.T) {
	d := &Driver{posted: make(chan struct{}, 1), stopped: true}
	w := &Window{d: d, frames: make(chan frame, 1), quit: make(chan struct{})}
	if err := w.later(func() error { return nil }); !errors.Is(err, errStopped) {
		t.Fatalf("later returned %v, want %v", err, errStopped)
	}
	if w.placed != nil {
		t.Fatal("a frame would wait for work that never runs")
	}
}

// A popup placed at a new size and shown draws its next frame at that size: Place and Show return before the main
// thread has moved the window, and the frame waits for it.
func TestAPopupDrawsTheFrameAfterAPlaceAtItsNewSize(t *testing.T) {
	if display == nil {
		t.Skip("no display")
	}
	parent, err := display.NewWindow(driver.Options{Title: "gunim place test", Size: geom.Sz(320, 200)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Close() }()
	dw, err := display.NewWindow(driver.Options{Kind: driver.KindPopup, Parent: parent, Size: geom.Sz(60, 40), Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dw.Close() }()
	w := dw.(*Window)
	size := geom.Sz(150, 110)
	if err := w.Place(geom.Rc(10, 10, 20, 20), size); err != nil {
		t.Fatal(err)
	}
	if err := w.Show(); err != nil {
		t.Fatal(err)
	}
	ops := []paint.Op{&paint.RRectOp{Rect: geom.Rect{Max: size.Point()}, Fill: paint.Solid(color.NRGBA{R: 0x80, A: 0xff}),
		Transform: paint.Identity}}
	if err := w.Present(ops, []geom.Rect{paint.Everything}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.Presented():
	case <-time.After(5 * time.Second):
		t.Fatal("no frame presented")
	}
	// A size that is no whole number of device pixels is rounded to one, as 150 at 125% is 187.5
	px := 1 / w.Scale()
	if got := w.Size(); abs(got.W-size.W) > px || abs(got.H-size.H) > px {
		t.Fatalf("the popup is %v, want %v to within a device pixel", got, size)
	}
	w.mu.Lock()
	drawnW, drawnH, fbW, fbH := w.drawnW, w.drawnH, w.fbW, w.fbH
	w.mu.Unlock()
	if drawnW != fbW || drawnH != fbH {
		t.Fatalf("the frame was drawn at %dx%d, and the window is %dx%d", drawnW, drawnH, fbW, fbH)
	}
}

// PopupRoom gives the room the main thread works out from the window's place, on a system where it answers without
// the main thread too.
func TestPopupRoomIsTheRoomRoundTheWindowsPlace(t *testing.T) {
	if display == nil {
		t.Skip("no display")
	}
	dw, err := display.NewWindow(driver.Options{Title: "gunim room test", Size: geom.Sz(320, 200)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dw.Close() }()
	w := dw.(*Window)
	anchor := geom.Rc(20, 30, 100, 24)
	var want driver.Room
	if err := display.call(func() error {
		px, py, err := w.gw.GetPos()
		if err != nil {
			return err
		}
		want = roomRound(anchor, geom.Pt(float32(px), float32(py)), w.coordsPerLogical())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want == driver.NoRoomLimit {
		t.Skip("the monitor gives no work area")
	}
	if got := w.PopupRoom(anchor); got != want {
		t.Fatalf("PopupRoom gave %+v, want %+v", got, want)
	}
	if want.Below <= 0 || want.Right <= 0 {
		t.Fatalf("a window on the screen has room %+v, want some below and right of its anchor", want)
	}
}

// Hide returns the error of a Place that failed with no frame presented after it, so the window is not kept as a
// spare.
func TestHideReturnsTheErrorOfAPlaceThatFailed(t *testing.T) {
	if display == nil {
		t.Skip("no display")
	}
	parent, err := display.NewWindow(driver.Options{Title: "gunim hide test", Size: geom.Sz(320, 200)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Close() }()
	dw, err := display.NewWindow(driver.Options{Kind: driver.KindPopup, Parent: parent, Size: geom.Sz(60, 40), Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dw.Close() }()
	w := dw.(*Window)
	if err := w.Hide(); err != nil {
		t.Fatalf("Hide on a window with no error returned %v", err)
	}
	refused := errors.New("refused")
	if err := w.later(func() error { return refused }); err != nil {
		t.Fatal(err)
	}
	if err := w.Hide(); !errors.Is(err, refused) {
		t.Fatalf("Hide returned %v, want the error of the work before it", err)
	}
}

// PopupRoom on a popup takes a Place the main thread has yet to run as done, so a popup opened from it in the same
// frame gets the room round where it is going. Once the Place has run, PopupRoom gives the room round where it is.
func TestPopupRoomTakesAPlaceOnItsWayAsDone(t *testing.T) {
	if display == nil {
		t.Skip("no display")
	}
	if !workAreaAnyThread {
		t.Skip("PopupRoom waits for the main thread here, and so for the Place")
	}
	parent, err := display.NewWindow(driver.Options{Title: "gunim room test", Size: geom.Sz(320, 200)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Close() }()
	dw, err := display.NewWindow(driver.Options{Kind: driver.KindPopup, Parent: parent, Size: geom.Sz(60, 40), Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dw.Close() }()
	w := dw.(*Window)
	anchor := geom.Rc(4, 6, 40, 20)
	before := w.PopupRoom(anchor)

	// The main thread is held, so the Place cannot have run when PopupRoom is asked
	hold := make(chan struct{})
	if !display.post(func() { <-hold }) {
		t.Fatal("the driver has stopped")
	}
	if err := w.Place(geom.Rc(150, 90, 20, 20), geom.Sz(150, 110)); err != nil {
		t.Fatal(err)
	}
	early := w.PopupRoom(anchor)
	close(hold)

	var want driver.Room
	if err := display.call(func() error {
		px, py, err := w.gw.GetPos()
		if err != nil {
			return err
		}
		want = roomRound(anchor, geom.Pt(float32(px), float32(py)), w.coordsPerLogical())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want == driver.NoRoomLimit {
		t.Skip("the monitor gives no work area")
	}
	if want == before {
		t.Fatalf("the Place left the popup where it was, with room %+v", want)
	}
	if early != want {
		t.Fatalf("PopupRoom gave %+v before the Place had run, want the room round where it puts the popup, %+v", early, want)
	}
	if got := w.PopupRoom(anchor); got != want {
		t.Fatalf("PopupRoom gave %+v after the Place had run, want %+v", got, want)
	}
}
