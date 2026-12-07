// Command compare renders the Sharing mockup with headless Chrome at 1x and 2x, and sets each render beside the
// gunim shot of the same zoom. See ../README.md.
//
//	go run ./tools/parity/compare
//
// It reads and writes the folder the parity command writes to, and for each zoom N writes:
//
//	html-Nx.png  the mockup as Chrome draws it
//	side-Nx.png  the HTML on the left, gunim on the right
//	diff-Nx.png  both in one image: the HTML in red, gunim in cyan; where they agree it is grey
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const pageW, pageH = 1280, 940

func main() {
	dir := flag.String("out", filepath.Join(os.TempDir(), "gunim-parity"), "folder the gunim PNGs are in, and the output goes to")
	mockup := flag.String("mockup", defaultMockup(), "the mockup's index.html")
	chrome := flag.String("chrome", "", "Chrome or Chromium to render with; found on the PATH when empty")
	flag.Parse()

	if err := run(*dir, *mockup, *chrome); err != nil {
		fmt.Fprintln(os.Stderr, "compare:", err)
		os.Exit(1)
	}
}

func run(dir, mockup, chrome string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if chrome == "" {
		var err error
		if chrome, err = findChrome(); err != nil {
			return err
		}
	}
	page, err := filepath.Abs(mockup)
	if err != nil {
		return err
	}
	if _, err := os.Stat(page); err != nil {
		return fmt.Errorf("no mockup: %w; run from the repo's root or pass -mockup", err)
	}
	for _, z := range []int{1, 2} {
		html := filepath.Join(dir, fmt.Sprintf("html-%dx.png", z))
		if err := render(chrome, page, html, z); err != nil {
			return err
		}
		fmt.Println(html)
		gun := filepath.Join(dir, fmt.Sprintf("gunim-%dx.png", z))
		if _, err := os.Stat(gun); errors.Is(err, os.ErrNotExist) {
			fmt.Printf("no %s: run go run ./tools/parity first\n", gun)
			continue
		}
		if err := compare(dir, html, gun, z); err != nil {
			return err
		}
	}
	return nil
}

// defaultMockup is mockup/index.html, found from the repo's root, from tools/parity or from tools/parity/compare.
func defaultMockup() string {
	for _, p := range []string{
		filepath.Join("tools", "parity", "mockup", "index.html"),
		filepath.Join("mockup", "index.html"),
		filepath.Join("..", "mockup", "index.html"),
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join("tools", "parity", "mockup", "index.html")
}

func findChrome() (string, error) {
	names := []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome"}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p, nil
		}
	}
	for _, p := range []string{
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("no Chrome or Chromium found; pass -chrome")
}

// render has Chrome draw page at zoom into out, from a profile of its own so a running Chrome is left alone.
func render(chrome, page, out string, zoom int) error {
	profile, err := os.MkdirTemp("", "gunim-parity-chrome-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(profile) }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--disable-gpu", "--hide-scrollbars",
		fmt.Sprintf("--force-device-scale-factor=%d", zoom),
		fmt.Sprintf("--window-size=%d,%d", pageW, pageH),
		"--allow-file-access-from-files",
		"--user-data-dir="+profile,
		"--virtual-time-budget=2000",
		"--screenshot="+out,
		fileURL(page),
	)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w\n%s", chrome, err, b)
	}
	return nil
}

// fileURL is the file:// URL of the absolute path p, with a drive letter on Windows as file:///C:/...
func fileURL(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// compare writes side-Nx.png and diff-Nx.png from the two renders, and prints their mean difference.
func compare(dir, htmlPath, gunPath string, zoom int) error {
	html, err := load(htmlPath)
	if err != nil {
		return err
	}
	gun, err := load(gunPath)
	if err != nil {
		return err
	}
	if html.Bounds().Size() != gun.Bounds().Size() {
		fmt.Printf("sizes differ at %dx: HTML %v, gunim %v; comparing the part both cover\n",
			zoom, html.Bounds().Size(), gun.Bounds().Size())
	}
	w, h := max(html.Bounds().Dx(), gun.Bounds().Dx()), max(html.Bounds().Dy(), gun.Bounds().Dy())
	gap := 8 * zoom
	side := image.NewRGBA(image.Rect(0, 0, 2*w+gap, h))
	draw.Draw(side, side.Bounds(), image.NewUniform(color.RGBA{R: 255, B: 255, A: 255}), image.Point{}, draw.Src)
	draw.Draw(side, html.Bounds(), html, image.Point{}, draw.Src)
	draw.Draw(side, gun.Bounds().Add(image.Pt(w+gap, 0)), gun, image.Point{}, draw.Src)

	both := html.Bounds().Intersect(gun.Bounds())
	diff := image.NewRGBA(both)
	var sum float64
	for y := both.Min.Y; y < both.Max.Y; y++ {
		for x := both.Min.X; x < both.Max.X; x++ {
			a, b := grey(html.RGBAAt(x, y)), grey(gun.RGBAAt(x, y))
			diff.SetRGBA(x, y, color.RGBA{R: a, G: b, B: b, A: 255})
			sum += float64(max(a, b) - min(a, b))
		}
	}
	for name, img := range map[string]image.Image{"side": side, "diff": diff} {
		p := filepath.Join(dir, fmt.Sprintf("%s-%dx.png", name, zoom))
		if err := save(p, img); err != nil {
			return err
		}
		fmt.Println(p)
	}
	fmt.Printf("mean grey difference at %dx: %.2f of 255\n", zoom, sum/float64(both.Dx()*both.Dy()))
	return nil
}

// grey is c's lightness, as Pillow's ImageOps.grayscale weighs it.
func grey(c color.RGBA) uint8 {
	return uint8((299*int(c.R) + 587*int(c.G) + 114*int(c.B) + 500) / 1000)
}

func load(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	rgba := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	return rgba, nil
}

func save(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(f, img), f.Close())
}
