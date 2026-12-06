package single

import (
	"bytes"
	"os"
	"strconv"
)

// started returns when the process numbered pid started, in clock
// ticks since the machine started, or zero where it cannot be read.
// Linux gives a number to a new process once the one that had it ends:
// the time tells the two apart.
func started(pid int) int64 {
	if pid <= 0 {
		return 0
	}
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	return startedIn(stat)
}

// startedIn returns the start time in a /proc/<pid>/stat line, its
// 22nd field, or zero. The second field, the program's name in
// brackets, can hold spaces and brackets of its own, so the fields are
// counted from the last closing bracket.
func startedIn(stat []byte) int64 {
	end := bytes.LastIndexByte(stat, ')')
	if end < 0 {
		return 0
	}
	// The fields after the name start at the third.
	fields := bytes.Fields(stat[end+1:])
	const at = 22 - 3
	if len(fields) <= at {
		return 0
	}
	t, err := strconv.ParseInt(string(fields[at]), 10, 64)
	if err != nil || t <= 0 {
		return 0
	}
	return t
}
