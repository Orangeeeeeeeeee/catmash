//go:build windows

package tunnel

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// withFileLock provides the same fail-closed cross-process exclusion as the
// Unix implementation, using LockFileEx on a companion .wvtun.lock file. The
// whole file (1 byte at offset 0) is locked exclusively and the call blocks
// until the lock is granted. If the lock file cannot be opened or the lock
// fails, fn is not executed.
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
	handle := windows.Handle(f.Fd())
	var overlapped windows.Overlapped
	if err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &overlapped); err != nil {
		return fmt.Errorf("获取文件锁 %s 失败: %w", lockPath, err)
	}
	defer func() {
		_ = windows.UnlockFileEx(handle, 0, 1, 0, &overlapped)
	}()
	return fn()
}
