//go:build !windows && !linux

package single

// started returns when the process numbered pid started, or zero, as
// here, where it is not known.
func started(int) int64 { return 0 }
