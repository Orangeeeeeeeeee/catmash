//go:build !windows

package tunnel

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// withFileLock serializes cross-process updates to gateway.json / pending.json
// between wvtun-gateway and LuCI. OpenWrt's nixio fd:lock("lock") uses POSIX
// fcntl(F_SETLKW) advisory locks, so Go must use FcntlFlock (not BSD flock)
// for both processes to share the same kernel lock namespace.
//
// Lock acquisition is fail-closed: if the lock file cannot be opened or the
// lock cannot be taken, fn is not run and an error is returned. Callers must
// abort the read-modify-write instead of continuing without the lock.
func withFileLock(targetPath string, fn func() error) error {
	if targetPath == "" {
		return fmt.Errorf("缺少需要加锁的文件路径")
	}
	lockPath := filepath.Join(filepath.Dir(targetPath), ".wvtun.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("打开锁文件 %s 失败: %w", lockPath, err)
	}
	defer f.Close()
	lock := syscall.Flock_t{
		Type:   syscall.F_WRLCK,
		Whence: io.SeekStart,
		Start:  0,
		Len:    0,
	}
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_SETLKW, &lock); err != nil {
		return fmt.Errorf("获取文件锁 %s 失败: %w", lockPath, err)
	}
	defer func() {
		unlock := syscall.Flock_t{
			Type:   syscall.F_UNLCK,
			Whence: io.SeekStart,
			Start:  0,
			Len:    0,
		}
		_ = syscall.FcntlFlock(f.Fd(), syscall.F_SETLKW, &unlock)
	}()
	return fn()
}
