package desktop

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/marrasen/gunim/driver"
	"github.com/marrasen/gunim/geom"
)

var procGetWindowDisplayAffinity = windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowDisplayAffinity")

// affinity reads w's display affinity.
func affinity(t *testing.T, w *Window) uint32 {
	t.Helper()
	var a uint32
	if err := display.call(func() error {
		h, err := w.gw.GetWin32Window()
		if err != nil {
			return err
		}
		if ok, _, err := procGetWindowDisplayAffinity.Call(uintptr(h), uintptr(unsafe.Pointer(&a))); ok == 0 {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return a
}

// A secure window is kept out of screen capture, and is let back in.
func TestASecureWindowIsKeptOutOfCapture(t *testing.T) {
	if display == nil {
		t.Skip("no display")
	}
	dw, err := display.NewWindow(driver.Options{Title: "gunim test", Size: geom.Sz(200, 120)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dw.Close() }()
	w, ok := dw.(*Window)
	if !ok {
		t.Fatalf("the window is a %T", dw)
	}
	if a := affinity(t, w); a != wdaNone {
		t.Fatalf("a new window's affinity is %#x", a)
	}
	if err := w.Secure(true); err != nil {
		t.Fatal(err)
	}
	if a := affinity(t, w); a != wdaExcludeFromCapture && a != wdaMonitor {
		t.Fatalf("a secure window's affinity is %#x", a)
	}
	if err := w.Secure(false); err != nil {
		t.Fatal(err)
	}
	if a := affinity(t, w); a != wdaNone {
		t.Fatalf("the affinity after Secure(false) is %#x", a)
	}
}
