//go:build windows

package install

import (
	"strconv"
	"testing"
	"time"
)

// A scheme is registered under the classes key as a link Windows hands
// the program, marked the program's and listed; one another program
// has, the user's or the machine's, is left to it; registering again
// changes nothing; a scheme dropped from the App goes at the next
// registering, and the rest at the uninstall's.
func TestSchemesInTheRegistry(t *testing.T) {
	// Keys of the test's own, so the user's own are never touched.
	base := `Software\gunim-test-` + strconv.FormatInt(time.Now().UnixNano(), 36)
	t.Cleanup(func() { _ = deleteTree(base) })
	k := schemeKeys{
		classes: base + `\Classes\`,
		list:    base + `\Uninstall`,
		taken:   func(name string) bool { return name == "machine" },
	}
	exe := `C:\Users\u\AppData\Local\Programs\studio\studio.exe`
	in := Installation{Dir: `C:\Users\u\AppData\Local\Programs\studio`, Exe: exe}
	a := &App{Name: "Studio", Schemes: []Scheme{
		{Name: "studio", Args: []string{"-join", "a b"}}, {Name: "taken"}, {Name: "empty"}, {Name: "machine"},
	}}
	if err := setDefault(k.classes+`taken\shell\open\command`, `"C:\other.exe" "%1"`); err != nil {
		t.Fatal(err)
	}
	// A key of another's with no command is still another's.
	if err := setValue(k.classes+"empty", "Note", "x"); err != nil {
		t.Fatal(err)
	}
	changed, err := setSchemes(k, a, in)
	if err != nil || !changed {
		t.Fatalf("setSchemes: changed %v, %v", changed, err)
	}
	key := k.classes + "studio"
	if got := getDefault(key); got != "URL:Studio link" {
		t.Errorf("default value %q", got)
	}
	if v, err := readValue(key, "URL Protocol"); err != nil || v != "" {
		t.Errorf("URL Protocol %q, %v; want an empty value", v, err)
	}
	if got := getDefault(key + `\DefaultIcon`); got != `"`+exe+`",0` {
		t.Errorf("icon %q", got)
	}
	want := `"` + exe + `" -join "a b" "%1"`
	if got := getDefault(key + `\shell\open\command`); got != want {
		t.Errorf("command %q, want %q", got, want)
	}
	if got := getDefault(k.classes + `taken\shell\open\command`); got != `"C:\other.exe" "%1"` {
		t.Errorf("another program's scheme was taken: %q", got)
	}
	if keyExists(k.classes+`empty\shell`) || keyExists(k.classes+"machine") {
		t.Error("a scheme another program has was taken")
	}
	if got := getValue(k.list, "Schemes"); got != "studio" {
		t.Errorf("listed %q, want studio", got)
	}

	// Again, as an update does: nothing differs, so nothing is said.
	if changed, err := setSchemes(k, a, in); err != nil || changed {
		t.Errorf("again: changed %v, %v; want no change", changed, err)
	}

	// A dropped scheme goes.
	a.Schemes = []Scheme{{Name: "other", Label: "Other"}}
	if changed, err := setSchemes(k, a, in); err != nil || !changed {
		t.Fatalf("setSchemes: changed %v, %v", changed, err)
	}
	if keyExists(key) {
		t.Error("the dropped scheme is still there")
	}
	if got := getDefault(k.classes + "other"); got != "URL:Other" {
		t.Errorf("default value %q", got)
	}
	if took, err := dropSchemes(k, a); err != nil || !took {
		t.Fatalf("dropSchemes: took %v, %v", took, err)
	}
	if keyExists(k.classes+"other") || !keyExists(k.classes+"taken") || !keyExists(k.classes+"empty") {
		t.Error("the uninstall took the wrong schemes")
	}
}

// readValue tells a missing value from an empty one.
func TestReadValue(t *testing.T) {
	base := `Software\gunim-test-` + strconv.FormatInt(time.Now().UnixNano(), 36)
	t.Cleanup(func() { _ = deleteTree(base) })
	if err := setValue(base, "Empty", ""); err != nil {
		t.Fatal(err)
	}
	if v, err := readValue(base, "Empty"); err != nil || v != "" {
		t.Errorf("an empty value read as %q, %v", v, err)
	}
	if _, err := readValue(base, "Gone"); err == nil {
		t.Error("a missing value read")
	}
}
