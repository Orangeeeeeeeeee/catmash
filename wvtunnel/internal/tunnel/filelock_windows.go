//go:build windows

package tunnel

func withFileLock(_ string, fn func()) {
	fn()
}
