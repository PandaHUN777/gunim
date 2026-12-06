//go:build windows

package single

import (
	"log"

	"golang.org/x/sys/windows"
)

// alive reports whether a process numbered pid is running.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	// STILL_ACTIVE.
	return code == 259
}

// started returns when the process numbered pid started, in
// nanoseconds since 1970, or zero where it cannot be read. Windows gives
// a number to a new process soon after the one that had it ends: the
// time tells the two apart.
func started(pid int) int64 {
	if pid <= 0 {
		return 0
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0
	}
	return created.Nanoseconds()
}

var allowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// letToFront lets the process numbered pid bring its windows to the
// front. Windows lets only the program the user just started do that,
// so a copy handing over its command line passes the right on to the
// one running, or the window that one opens stays behind the taskbar
// or the window last used.
func letToFront(pid int) {
	if allowSetForegroundWindow.Find() != nil {
		return
	}
	// It fails where this copy had no right to pass on, as one started
	// by a task: the window then opens behind.
	if ok, _, err := allowSetForegroundWindow.Call(uintptr(pid)); ok == 0 {
		log.Printf("single: letting copy %d come to the front: %v", pid, err)
	}
}
