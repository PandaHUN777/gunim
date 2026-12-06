package single

import (
	"os"
	"os/exec"
	"testing"
)

// The start time is the 22nd field, counted past the program's name,
// whatever spaces and brackets the name holds.
func TestTheStartTimeIsReadPastTheName(t *testing.T) {
	rest := " S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 424242 20 21 22\n"
	for stat, want := range map[string]int64{
		"77 (hjortron-app)" + rest:    424242,
		"77 (a b) (c) d)" + rest:      424242,
		"77 ()" + rest:                424242,
		"77 (x) S 1 2 3":              0,
		"77 hjortron-app S 1 2 3 4 5": 0,
		"77 (x) S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 -1": 0,
		"": 0,
	} {
		if got := startedIn([]byte(stat)); got != want {
			t.Errorf("in %q the start time is %d, not %d", stat, got, want)
		}
	}
}

// A process's own start time is read, the same each time, and another
// process started later has another.
func TestAProcessStartTimeIsKnown(t *testing.T) {
	me := started(os.Getpid())
	if me == 0 || started(os.Getpid()) != me {
		t.Fatalf("this process started at %d, then %d", me, started(os.Getpid()))
	}
	if started(1<<30) != 0 {
		t.Fatal("a process that does not exist has a start time")
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	child := started(cmd.Process.Pid)
	_ = cmd.Wait()
	if child == 0 || child < me {
		t.Fatalf("a child started at %d, before this process at %d", child, me)
	}
}
