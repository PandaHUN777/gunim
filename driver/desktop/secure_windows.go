//go:build windows

package desktop

import (
	"golang.org/x/sys/windows"

	"github.com/marrasen/gunim/driver"
)

// Windows keeps a window out of screen capture with its display
// affinity. WDA_EXCLUDEFROMCAPTURE, from Windows 10 version 2004, leaves
// the window out of screenshots, recordings and shared screens, so they
// show what is behind it. Before that version only WDA_MONITOR is there,
// which shows the window black in them instead.

var procSetWindowDisplayAffinity = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowDisplayAffinity")

// The display affinities.
const (
	wdaNone               = 0x00
	wdaMonitor            = 0x01
	wdaExcludeFromCapture = 0x11
)

// Secure implements [driver.Securer], on the main thread. It keeps the
// window out of screen capture only: other programs' windows, as one
// kept on top, can still be drawn over it.
func (w *Window) Secure(on bool) error {
	return w.d.call(func() error {
		if procSetWindowDisplayAffinity.Find() != nil {
			return driver.ErrNoSecurer
		}
		hwnd, err := w.gw.GetWin32Window()
		if err != nil {
			return err
		}
		if !on {
			return setDisplayAffinity(hwnd, wdaNone)
		}
		if setDisplayAffinity(hwnd, wdaExcludeFromCapture) == nil {
			return nil
		}
		return setDisplayAffinity(hwnd, wdaMonitor)
	})
}

// setDisplayAffinity sets a window's display affinity.
func setDisplayAffinity(hwnd windows.HWND, affinity uint32) error {
	ok, _, err := procSetWindowDisplayAffinity.Call(uintptr(hwnd), uintptr(affinity))
	if ok == 0 {
		return err
	}
	return nil
}

var _ driver.Securer = (*Window)(nil)
