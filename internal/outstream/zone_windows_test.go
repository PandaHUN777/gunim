package outstream

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// A file saved as not trusted carries the mark a browser gives a
// download; one saved plainly carries none.
func TestAnUntrustedFileIsMarkedAsDownloaded(t *testing.T) {
	dir := t.TempDir()
	saveOne := func(p string, untrusted bool) {
		save := Save
		if untrusted {
			save = SaveUntrusted
		}
		f := save(p)
		if _, err := io.WriteString(f, "x"); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	bad, good := filepath.Join(dir, "bad.bat"), filepath.Join(dir, "good.txt")
	saveOne(bad, true)
	saveOne(good, false)
	b, err := os.ReadFile(bad + ":Zone.Identifier")
	if err != nil || string(b) != zoneInternet {
		t.Errorf("the mark holds %q: %v", b, err)
	}
	if _, err := os.Stat(good + ":Zone.Identifier"); err == nil {
		t.Error("a file saved plainly is marked")
	}
}
