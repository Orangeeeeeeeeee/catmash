//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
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
	gui          guiState
	ui           uiState
	baseDir      string
	currentAdmin bool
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

	// 创建 TUN 需要管理员权限。manifest 声明 asInvoker，这里在运行时检测并
	// 询问是否通过 UAC 提升；选择“否”时仍可查看界面与配置，但会明确提示失败原因。
	currentAdmin = windows.GetCurrentProcessToken().IsElevated()
	if !currentAdmin {
		ret, _ := windows.MessageBox(0,
			windows.StringToUTF16Ptr("创建虚拟网卡（TUN）需要管理员权限。\n\n点击“是”以管理员身份重新启动；点击“否”继续使用（启动隧道时将因权限不足失败）。"),
			windows.StringToUTF16Ptr("CatMash"),
			mbYesNo|mbIconWarning|mbDefButton2)
		if ret == idYes {
			exe, err := os.Executable()
			if err == nil {
				if err := windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), windows.StringToUTF16Ptr(exe), nil, windows.StringToUTF16Ptr(baseDir), swShowNormal); err == nil {
					return
				}
			}
			_, _ = windows.MessageBox(0,
				windows.StringToUTF16Ptr("以管理员身份重新启动失败，将继续使用当前权限（隧道可能无法启动）。"),
				windows.StringToUTF16Ptr("CatMash"), mbOK|mbIconWarning)
		}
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
	title := windows.StringToUTF16Ptr("CatMash " + guiVersion)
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
		if id == idConfigBtn && code == bnClicked {
			go openConfigFile()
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
	exePath, _ := os.Executable()
	base := filepath.Dir(exePath)
	cfgPath := filepath.Join(base, "wvtun.json")
	tunExe := filepath.Join(base, "wvtun.exe")
	if _, err := os.Stat(cfgPath); err != nil {
		appendLog("未找到 wvtun.json: " + err.Error() + "（请把配置文件放在 " + base + "，或点击“打开配置”查看）\r\n")
		setIdle()
		return
	}
	if _, err := os.Stat(tunExe); err != nil {
		appendLog("未找到 wvtun.exe: " + err.Error() + "（请把 wvtun.exe 放在 " + base + "）\r\n")
		setIdle()
		return
	}
	if !currentAdmin {
		appendLog("警告：当前不是管理员，创建 TUN 将失败。请退出后以管理员身份重新运行。\r\n")
	}

	// 阶段一：配对。使用 `cmd /c start /wait` 让 wvtun.exe 在新的控制台
	// 窗口中运行：Windows 会为它初始化真正的控制台 stdin/stdout，因此
	// 验证码、NEED_CONFIRM、密码等交互输入可以正常读取（GUI 进程本身没有
	// 控制台，直接 exec 子进程只能得到 NUL 或管道）。交互提示同时通过
	// -logfile 写入日志文件，由 GUI 实时读取并显示。
	pairLog := filepath.Join(base, "wvtun-pair.log")
	_ = os.WriteFile(pairLog, nil, 0o600)
	appendLog("正在打开 WebVPN 登录/审批控制台（新窗口中交互，完成后自动继续）...\r\n")
	pairCmd := launchConsole(base, "WVTun Pair", tunExe, "-pair", "-config", cfgPath, "-logfile", pairLog)
	stopPairTail := startLogTailer(pairLog)
	gui.mu.Lock()
	if !gui.running {
		gui.mu.Unlock()
		stopPairTail()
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
		stopPairTail()
		appendLog("启动登录控制台失败: " + err.Error() + "\r\n")
		return
	}
	pairErr := pairCmd.Wait()
	stopPairTail()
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

	// 阶段二：隧道。同样运行在独立控制台窗口中，以便 WebVPN 再次要求
	// 验证码或确认时仍可交互；日志通过 -logfile 进入 GUI。
	appendLog("登录与审批完成，正在启动隧道（控制台窗口保持可交互）...\r\n")
	tunnelLog := filepath.Join(base, "wvtun-tunnel.log")
	_ = os.WriteFile(tunnelLog, nil, 0o600)
	stopTunnelTail := startLogTailer(tunnelLog)
	cmd := launchConsole(base, "WVTun Tunnel", tunExe, "-config", cfgPath, "-logfile", tunnelLog)
	if err := cmd.Start(); err != nil {
		stopTunnelTail()
		appendLog("启动失败: " + err.Error() + "\r\n")
		setIdle()
		return
	}
	gui.mu.Lock()
	if !gui.running {
		// The user pressed stop while the tunnel process was starting.
		gui.mu.Unlock()
		_ = cmd.Process.Kill()
		stopTunnelTail()
		return
	}
	gui.cmd = cmd
	gui.phase = statusConnected
	gui.mu.Unlock()
	appendLog("隧道进程已启动\r\n")

	go func() {
		err := cmd.Wait()
		stopTunnelTail()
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

// launchConsole builds a hidden `cmd /c start /wait` wrapper. `start` creates a
// new console window for wvtun.exe with default console handles, so the child
// can read interactive input; /wait keeps the wrapper alive for exit status.
func launchConsole(base, title, exe string, args ...string) *exec.Cmd {
	cmdArgs := []string{"/c", "start", title, "/wait", exe}
	cmdArgs = append(cmdArgs, args...)
	cmd := exec.Command("cmd.exe", cmdArgs...)
	cmd.Dir = base
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

// startLogTailer follows a log file (created/truncated by the caller) and
// forwards complete lines into the GUI log store. It polls because Windows
// does not provide portable inotify semantics and the file is append-only.
func startLogTailer(path string) func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		var off int64
		partial := ""
		read := func() {
			data, err := os.ReadFile(path)
			if err != nil || int64(len(data)) <= off {
				return
			}
			chunk := partial + string(data[off:])
			off = int64(len(data))
			lines := strings.Split(chunk, "\n")
			partial = lines[len(lines)-1]
			for _, line := range lines[:len(lines)-1] {
				line = strings.TrimRight(line, "\r")
				if line != "" {
					appendLog(line + "\r\n")
				}
			}
		}
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				read()
				return
			case <-ticker.C:
				read()
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(stop) })
		<-done
	}
}

// openConfigFile opens wvtun.json in the associated editor, or explains where
// the file must be placed when it is missing.
func openConfigFile() {
	cfgPath := configPathForBase(baseDir)
	if _, err := os.Stat(cfgPath); err != nil {
		_, _ = windows.MessageBox(windows.HWND(ui.hwnd),
			windows.StringToUTF16Ptr("未找到 wvtun.json。\n\n请把客户端配置文件 wvtun.json 放在：\n"+baseDir+"\n\n然后点击“启动 VPN”完成登录与配对。"),
			windows.StringToUTF16Ptr("CatMash"), mbOK|mbIconInformation)
		appendLog("未找到 wvtun.json，配置文件目录: " + baseDir + "\r\n")
		return
	}
	if err := windows.ShellExecute(windows.Handle(ui.hwnd), windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(cfgPath), nil, windows.StringToUTF16Ptr(baseDir), swShowNormal); err != nil {
		edit := exec.Command("notepad.exe", cfgPath)
		if err2 := edit.Start(); err2 != nil {
			appendLog("无法打开配置文件 " + cfgPath + ": " + err.Error() + "\r\n")
		}
	}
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
