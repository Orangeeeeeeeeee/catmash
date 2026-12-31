//go:build !windows

package main

import (
	"fmt"
	"os"
)

// main exists only so that cross-platform builds/tests of the module succeed;
// the GUI shell itself is Windows-only (Win32 APIs).
func main() {
	fmt.Fprintln(os.Stderr, "wvtungui 是 Windows 专用程序，请使用 GOOS=windows 构建")
	os.Exit(1)
}
