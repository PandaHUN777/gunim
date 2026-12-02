//go:build !windows

package outstream

// markUntrusted marks a file as downloaded from the internet, which only
// Windows keeps a mark of.
func markUntrusted(string) error { return nil }
