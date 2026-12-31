//go:build !windows

package tunnel

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// withFileLock serializes cross-process updates to gateway.json / pending.json
// between wvtun-gateway and LuCI. OpenWrt's nixio fd:lock("lock") uses POSIX
// fcntl(F_SETLKW) advisory locks, so Go must use FcntlFlock (not BSD flock)
// for both processes to share the same kernel lock namespace.
func withFileLock(targetPath string, fn func()) {
	if targetPath == "" {
		fn()
		return
	}
	lockPath := filepath.Join(filepath.Dir(targetPath), ".wvtun.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		fn()
		return
	}
	defer f.Close()
	lock := syscall.Flock_t{
		Type:   syscall.F_WRLCK,
		Whence: io.SeekStart,
		Start:  0,
		Len:    0,
	}
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_SETLKW, &lock); err == nil {
		defer func() {
			unlock := syscall.Flock_t{
				Type:   syscall.F_UNLCK,
				Whence: io.SeekStart,
				Start:  0,
				Len:    0,
			}
			_ = syscall.FcntlFlock(f.Fd(), syscall.F_SETLKW, &unlock)
		}()
	}
	fn()
}
