package install

import (
	"slices"
	"testing"
)

// SchemeLink takes exactly a scheme's Args and one link of that scheme,
// and refuses all else, as a link split by a quote or a backslash in it
// comes on Windows.
func TestSchemeLink(t *testing.T) {
	a := App{Name: "Kakel", Schemes: []Scheme{
		{Name: "kakel", Args: []string{"-join"}},
		{Name: "kakel-open"},
	}}
	const link = "kakel://join?link=https%3A%2F%2Frelay.example%2Fs%2Fab%23secret"
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-join", link}, link},
		{[]string{"-join", "KAKEL://join?x=1"}, "KAKEL://join?x=1"},
		{[]string{"kakel-open:files"}, "kakel-open:files"},
		// Windows splits `"kakel:x" -e "calc.exe"`, from the link
		// kakel:x" -e "calc.exe pasted into "%1".
		{[]string{"-join", "kakel:x", "-e", "calc.exe"}, ""},
		// A trailing backslash escapes the closing quote: kakel:x\
		// arrives as kakel:x", and kakel:x\\ as kakel:x\.
		{[]string{"-join", `kakel:x"`}, ""},
		{[]string{"-join", `kakel:x\`}, ""},
		// And with a space in the link, one argument with a space.
		{[]string{"-join", "kakel:x -e calc"}, ""},
		{[]string{"-join", "kakel:x\n"}, ""},
		// Past ASCII, as browsers percent-encode it: a no-break space,
		// a right-to-left override, and bytes that are no UTF-8.
		{[]string{"-join", "kakel:x\u00a0-e"}, ""},
		{[]string{"-join", "kakel:\u202eexe.x"}, ""},
		{[]string{"-join", "kakel:x\xff"}, ""},
		{[]string{"-join"}, ""},
		{[]string{"-join", "kakel:"}, ""},
		{[]string{"-join", "https://example.com"}, ""},
		{[]string{"-join", "kakelx:y"}, ""},
		{[]string{"-join", link, "-e", "calc"}, ""},
		{[]string{"-e", "calc", "-join", link}, ""},
		{[]string{link}, ""},
		{[]string{"-join", "kakel-open:x"}, ""},
		{[]string{"-join=" + link}, ""},
		{nil, ""},
	} {
		got, ok := a.SchemeLink(c.args)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("SchemeLink(%q) = %q, %v; want %q", c.args, got, ok, c.want)
		}
	}
	if _, ok := (&App{Name: "x"}).SchemeLink([]string{"kakel:x"}); ok {
		t.Error("an App with no schemes took a link")
	}
	if !slices.IsSorted(reservedSchemes) {
		t.Error("reservedSchemes is not in order")
	}
}

// SchemeStart says the system started the program for a link, a link
// SchemeLink refuses too, and nothing else.
func TestSchemeStart(t *testing.T) {
	a := App{Name: "Kakel", Schemes: []Scheme{
		{Name: "kakel", Args: []string{"-join"}},
		{Name: "kakel-open"},
	}}
	for _, c := range []struct {
		args []string
		want bool
	}{
		{[]string{"-join", "kakel://join?x=1"}, true},
		{[]string{"-join", "kakel:x", "-e", "calc.exe"}, true},
		{[]string{"-join", `kakel:x"`}, true},
		{[]string{"-join"}, true},
		{[]string{"kakel-open:files"}, true},
		{[]string{"KAKEL-OPEN:x", "-e", "calc"}, true},
		{nil, false},
		{[]string{"-e", "calc"}, false},
		{[]string{"-tray"}, false},
		{[]string{"-e", "-join", "kakel:x"}, false},
		{[]string{"kakel-open"}, false},
	} {
		start := a.SchemeStart(c.args)
		if start != c.want {
			t.Errorf("SchemeStart(%q) = %v, want %v", c.args, start, c.want)
		}
		if _, ok := a.SchemeLink(c.args); ok && !start {
			t.Errorf("SchemeLink took %q, which SchemeStart says is no link", c.args)
		}
	}
}
