//go:build js && wasm

package web

import (
	"syscall/js"
	"testing"
)

// Mirror returns what takes text just now, for the tests outside this package.
func (d *Driver) Mirror() js.Value { return d.text }

// Canvas returns the canvas.
func (d *Driver) Canvas() js.Value { return d.canvas }

// AfterLastWindow readies the driver for a new program, after a test closed its last
// window, which ends the one running.
func (d *Driver) AfterLastWindow() { d.quit = make(chan struct{}) }

// OnApple says the browser's shortcuts are Command's.
func OnApple() bool { return onApple }

// AsIOS has the test run as on an iPhone or an iPad, or as elsewhere.
func AsIOS(t testing.TB, on bool) {
	was := onIOS
	onIOS = on
	t.Cleanup(func() { onIOS = was })
}
