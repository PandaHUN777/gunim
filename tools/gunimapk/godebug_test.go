package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The settings -godebug gives reach Go's runtime in the built program, after the package's own, which they win over.
// The test builds a program for this machine with the same flags, and asks it how panic(nil) ends, which panicnil
// decides.
// panicNil is a program that says whether recover() gives nil after panic(nil), which the setting panicnil decides.
const panicNil = `package main

import "fmt"

func main() {
	defer func() { fmt.Print(recover() == nil) }()
	panic(nil)
}
`

// buildPanicNil writes panicNil as a module with this go.mod, and gives a func that builds it with a package GODEBUG and
// -godebug settings, runs it, and says what it printed.
func buildPanicNil(t *testing.T, goMod string) (dir string, run func(own, godebug string) string) {
	t.Helper()
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(panicNil), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, func(own, godebug string) string {
		t.Helper()
		exe := filepath.Join(dir, "p")
		if runtime.GOOS == "windows" {
			exe += ".exe"
		}
		build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", linkFlags(own, godebug), "-o", exe, ".")
		build.Dir = dir
		build.Env = buildEnv()
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		cmd := exec.CommandContext(t.Context(), exe)
		cmd.Env = append(os.Environ(), "GODEBUG=")
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
}

func buildEnv() []string { return append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=", "GODEBUG=") }

// The settings -godebug gives reach Go's runtime in the built program, after the package's own, which they win over.
// The test builds a program for this machine with the same flags, and asks it how panic(nil) ends.
func TestTheGodebugSettingsReachTheRuntime(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	_, run := buildPanicNil(t, "module p\n\ngo 1.24\n")
	for _, c := range []struct {
		own, godebug, nilKept string
	}{
		{"", "", "false"},
		{"", "panicnil=1", "true"},
		{"panicnil=1", "", "false"},
		{"panicnil=0", "panicnil=1", "true"},
		{"panicnil=1", "panicnil=0", "false"},
	} {
		if got := run(c.own, c.godebug); got != c.nilKept {
			t.Errorf("own %q, -godebug %q: recover() == nil is %s, want %s", c.own, c.godebug, got, c.nilKept)
		}
	}
}

// A module whose go.mod has a godebug line keeps it, with -godebug's settings beside it, and -godebug= keeps it too.
// The package's own settings come from the same lookup a build for Android makes.
func TestAModulesOwnGodebugStays(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	dir, run := buildPanicNil(t, "module p\n\ngo 1.24\n\ngodebug panicnil=1\n")
	own, err := ownGODEBUG(t.Context(), dir, ".", buildEnv())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(own, "panicnil=1") {
		t.Fatalf("the module's own GODEBUG is %q, want panicnil=1 in it", own)
	}
	for _, c := range []struct{ godebug, nilKept string }{
		{"madvdontneed=1", "true"},
		{"", "true"},
		{"panicnil=0", "false"},
	} {
		if got := run(own, c.godebug); got != c.nilKept {
			t.Errorf("-godebug %q: recover() == nil is %s, want %s", c.godebug, got, c.nilKept)
		}
	}
}

func TestGodebugTakesOnlyNameValueSettings(t *testing.T) {
	for _, ok := range []string{"", "madvdontneed=1", "madvdontneed=1,panicnil=1"} {
		if err := checkGODEBUG(ok); err != nil {
			t.Errorf("%q is refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"madvdontneed", "=1", "a=", "a=1,", "a=1 -X=b=2", "a='1'", `a="1"`} {
		if checkGODEBUG(bad) == nil {
			t.Errorf("%q is taken", bad)
		}
	}
}
