//go:build windows

package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// logStore buffers log lines produced by tunnel goroutines until the GUI timer
// drains them on the UI thread. The Win32 edit control is only touched there.
type logStore struct {
	mu      sync.Mutex
	pending []string
}

func (l *logStore) push(line string) {
	line = strings.TrimRight(line, "\r\n")
	l.mu.Lock()
	l.pending = append(l.pending, line)
	l.mu.Unlock()
}

func (l *logStore) take() []string {
	l.mu.Lock()
	if len(l.pending) == 0 {
		l.mu.Unlock()
		return nil
	}
	lines := l.pending
	l.pending = nil
	l.mu.Unlock()
	return lines
}

type guiState struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	running bool
	phase   int
	logs    logStore
}

var (
	gui     guiState
	ui      uiState
	baseDir string
)

func appendLog(s string) {
	gui.logs.push(s)
}

// currentPhase reports the tunnel phase for the UI. It is only meaningful while
// running; otherwise the GUI is idle.
func currentPhase() int {
	gui.mu.Lock()
	defer gui.mu.Unlock()
	if !gui.running {
		return statusIdle
	}
	return gui.phase
}

func main() {
	exe, err := os.Executable()
	baseDir = "."
	if err == nil {
		baseDir = filepath.Dir(exe)
	}

	initDPIAwareness()

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	className := windows.StringToUTF16Ptr("WVTunGUI")
	wc := wndClassEx{
		CbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		Style:         csHRedraw | csVRedraw,
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInstance,
		HCursor:       loadArrowCursor(),
		HbrBackground: 0,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	dpi := systemDPI()
	winW := scaleForDPI(860, dpi)
	winH := scaleForDPI(620, dpi)
	title := windows.StringToUTF16Ptr("CatMash")
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExControlParent,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow|wsVisible|wsClipChildren,
		uintptr(scaleForDPI(100, dpi)), uintptr(scaleForDPI(100, dpi)),
		uintptr(winW), uintptr(winH),
		0, 0, hInstance, 0,
	)
	if hwnd == 0 {
		return
	}

	procSetTimer.Call(hwnd, idTimer, 100, 0)
	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)
	if ui.hwndBtn != 0 {
		procSetFocus.Call(ui.hwndBtn)
	}

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if m.Message == wmKeyDown && m.WParam == vkReturn && getFocus() == ui.hwndBtn {
			go toggleTunnel()
			continue
		}
		if handled, _, _ := procIsDialogMessageW.Call(hwnd, uintptr(unsafe.Pointer(&m))); handled != 0 {
			continue
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func loadArrowCursor() uintptr {
	c, _, _ := procLoadCursorW.Call(0, idcArrow)
	return c
}

func wndProc(hwnd, message, wParam uintptr, lParam unsafe.Pointer) uintptr {
	switch uint32(message) {
	case wmCreate:
		ui.init(hwnd)
		return 0
	case wmSize:
		lp := uintptr(lParam)
		w := int(lp & 0xFFFF)
		h := int((lp >> 16) & 0xFFFF)
		if w == 0 && h == 0 {
			return 0
		}
		ui.clientW = w
		ui.clientH = h
		ui.relayout()
		ui.invalidate()
		return 0
	case wmGetMinMaxInfo:
		r, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, uintptr(lParam))
		if lParam != nil {
			mmi := (*minMaxInfo)(lParam)
			dpi := windowDPI(hwnd)
			mmi.MinTrackSize = point{
				X: int32(scaleForDPI(720, dpi)),
				Y: int32(scaleForDPI(520, dpi)),
			}
		}
		return r
	case wmPaint:
		ui.paint(hwnd)
		return 0
	case wmEraseBkgnd:
		return 1
	case wmDrawItem:
		if lParam != nil {
			ui.drawButton((*drawItemStruct)(lParam))
		}
		return 1
	case wmCtlColorEdit, wmCtlColorStatic:
		procSetBkColor.Call(wParam, rgb(0xFF, 0xFF, 0xFF))
		procSetTextColor.Call(wParam, rgb(0x1F, 0x2B, 0x4D))
		return ui.surfaceBrush
	case wmCommand:
		id := int(uint32(wParam) & 0xFFFF)
		code := int((uint32(wParam) >> 16) & 0xFFFF)
		if id == idToggle && code == bnClicked {
			go toggleTunnel()
		}
		return 0
	case wmTimer:
		if wParam == idTimer {
			ui.onTimer()
		}
		return 0
	case wmDpiChanged:
		if lParam != nil {
			ui.onDpiChanged(int(wParam&0xFFFF), (*rect)(lParam))
		}
		return 0
	case wmDestroy:
		procKillTimer.Call(hwnd, idTimer)
		stopTunnel()
		ui.releaseResources()
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, uintptr(lParam))
	return r
}

// toggleTunnel maps the single primary button to the preset start/stop flow.
func toggleTunnel() {
	gui.mu.Lock()
	if gui.running {
		gui.mu.Unlock()
		stopTunnel()
		return
	}
	gui.running = true
	gui.phase = statusConnecting
	gui.mu.Unlock()
	startTunnelLocked()
}

func startTunnelLocked() {

	exeDir, _ := os.Executable()
	base := filepath.Dir(exeDir)
	cfgPath := filepath.Join(base, "wvtun.json")
	tunExe := filepath.Join(base, "wvtun.exe")
	if _, err := os.Stat(cfgPath); err != nil {
		appendLog("未找到 wvtun.json: " + err.Error() + "\r\n")
		setIdle()
		return
	}
	if _, err := os.Stat(tunExe); err != nil {
		appendLog("未找到 wvtun.exe: " + err.Error() + "\r\n")
		setIdle()
		return
	}

	appendLog("正在打开 WebVPN 登录/审批控制台...\r\n")
	pairCmd := exec.Command("cmd.exe", "/c", "wvtun.exe -pair -config wvtun.json || (pause & exit /b 1)")
	pairCmd.Dir = base
	pairCmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	gui.mu.Lock()
	if !gui.running {
		gui.mu.Unlock()
		return
	}
	gui.cmd = pairCmd
	gui.mu.Unlock()
	if err := pairCmd.Start(); err != nil {
		gui.mu.Lock()
		gui.cmd = nil
		gui.running = false
		gui.phase = statusIdle
		gui.mu.Unlock()
		appendLog("启动登录控制台失败: " + err.Error() + "\r\n")
		return
	}
	pairErr := pairCmd.Wait()
	gui.mu.Lock()
	gui.cmd = nil
	cancelled := !gui.running
	if pairErr != nil {
		gui.running = false
		gui.phase = statusIdle
	}
	stillRunning := gui.running
	gui.mu.Unlock()
	if pairErr != nil {
		if cancelled {
			appendLog("已取消登录/审批\r\n")
		} else {
			appendLog("登录或审批未完成，隧道未启动: " + pairErr.Error() + "\r\n")
		}
		return
	}
	if !stillRunning {
		return
	}
	appendLog("登录与审批完成，正在启动隧道...\r\n")
	cmd := exec.Command(tunExe, "-config", cfgPath)
	cmd.Dir = base
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		appendLog("启动失败: " + err.Error() + "\r\n")
		setIdle()
		return
	}
	gui.mu.Lock()
	if !gui.running {
		// The user pressed stop while the tunnel process was starting.
		gui.mu.Unlock()
		_ = cmd.Process.Kill()
		return
	}
	gui.cmd = cmd
	gui.phase = statusConnected
	gui.mu.Unlock()
	appendLog("隧道进程已启动\r\n")

	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1024*1024), 1024*1024)
		for sc.Scan() {
			appendLog(sc.Text() + "\r\n")
		}
	}()
	go func() {
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 1024*1024), 1024*1024)
		for sc.Scan() {
			appendLog(sc.Text() + "\r\n")
		}
	}()
	go func() {
		err := cmd.Wait()
		gui.mu.Lock()
		// Only reset state if this process is still the active tunnel; prevents
		// a slow-exiting old process from clearing a newly started session.
		if gui.cmd == cmd {
			gui.cmd = nil
			gui.running = false
			gui.phase = statusIdle
		}
		gui.mu.Unlock()
		if err != nil {
			appendLog("隧道已退出: " + err.Error() + "\r\n")
		} else {
			appendLog("隧道已停止\r\n")
		}
	}()
}

func setIdle() {
	gui.mu.Lock()
	gui.running = false
	gui.phase = statusIdle
	gui.mu.Unlock()
}

func stopTunnel() {
	gui.mu.Lock()
	cmd := gui.cmd
	gui.running = false
	gui.phase = statusIdle
	gui.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		if err := kill.Run(); err != nil {
			_ = cmd.Process.Kill()
		}
		appendLog("正在停止隧道/登录进程...\r\n")
	} else {
		appendLog("隧道未运行\r\n")
	}
}
