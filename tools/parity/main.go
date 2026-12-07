// Command parity draws kakel's Sharing page from gunim's stock widgets in a real window and saves a shot of it, for
// comparing with the HTML mockup in mockup/index.html. See README.md.
//
//	go run ./tools/parity               writes gunim-1x.png and gunim-2x.png
//	go run ./tools/parity -zoom 2       writes gunim-2x.png only
//	go run ./tools/parity -out ~/look   writes them in ~/look
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
)

// The mockup's page size in CSS px, as compare renders it.
const pageW, pageH = 1280, 940

func main() {
	out := flag.String("out", filepath.Join(os.TempDir(), "gunim-parity"), "folder the PNGs are written to")
	zoom := flag.Float64("zoom", 0, "zoom to draw at, 1 or 2; 0 draws both")
	settle := flag.Duration("settle", 2*time.Second, "how long the window draws before the shot")
	flag.Parse()

	zooms := []float32{1, 2}
	if *zoom > 0 {
		zooms = []float32{float32(*zoom)}
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fail(err)
	}
	fs, err := loadFaces()
	if err != nil {
		fail(err)
	}
	if err := shoot(*out, zooms, fs, *settle); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "parity:", err)
	os.Exit(1)
}

// shoot opens a window on the display for each zoom, lets it settle, and writes Client.Shot of it to
// gunim-<zoom>x.png in dir. The shot is from a real window because an offscreen window's Pixels skips the window's
// text settings (#549).
func shoot(dir string, zooms []float32, fs faces, settle time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(len(zooms))*(settle+30*time.Second))
	defer cancel()
	var shotErr error
	err := gunim.Main(ctx, func(a *gunim.App) error {
		defer cancel()
		for _, z := range zooms {
			path := filepath.Join(dir, fmt.Sprintf("gunim-%gx.png", z))
			if shotErr = shootOne(ctx, a, path, z, fs, settle); shotErr != nil {
				return nil
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return shotErr
}

func shootOne(ctx context.Context, a *gunim.App, path string, zoom float32, fs faces, settle time.Duration) error {
	w, err := a.NewWindow(gunim.WindowOptions{
		Title:       "Sharing",
		Size:        geom.Sz(pageW*zoom, pageH*zoom),
		Theme:       appTheme(fs),
		Zoom:        zoom,
		SystemFrame: true,
		Instant:     true,
	})
	if err != nil {
		return err
	}
	c := w.Client()
	defer c.Close()
	if err := mount(w); err != nil {
		return err
	}
	select {
	case <-time.After(settle):
	case <-ctx.Done():
		return ctx.Err()
	}
	img, err := c.Shot(ctx)
	if err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := errors.Join(png.Encode(f, img), f.Close()); err != nil {
		return err
	}
	fmt.Println(path, img.Bounds().Dx(), "×", img.Bounds().Dy())
	return nil
}

// mount puts the screen in w, and the open menu over it.
func mount(w *gunim.Window) error {
	gunim.RegisterView(w, "screen", func(struct{}) gunim.Node { return screen() }, nil)
	gunim.RegisterView(w, "menu", func(struct{}) gunim.Node { return menuLayer() }, nil)
	c := w.Client()
	if err := c.Mount(gunim.Root, "screen", "screen", struct{}{}); err != nil {
		return err
	}
	return c.Mount(gunim.Root, "menu", "menu", struct{}{})
}
