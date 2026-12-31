//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Window styles, messages and control identifiers used by the GUI.
const (
	wsOverlappedWindow = 0x00CF0000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsVScroll          = 0x00200000
	wsClipChildren     = 0x02000000
	wsTabStop          = 0x00010000
	wsExControlParent  = 0x00010000

	csVRedraw = 0x0001
	csHRedraw = 0x0002

	esMultiline   = 0x0004
	esAutoVScroll = 0x0040
	esReadOnly    = 0x0800
	bsOwnerDraw   = 0x0000000B
	bsPushButton  = 0x00000000

	wmKeyDown        = 0x0100
	wmCreate         = 0x0001
	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmGetTextLength  = 0x000E
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmGetMinMaxInfo  = 0x0024
	wmDrawItem       = 0x002B
	wmSetFont        = 0x0030
	wmCommand        = 0x0111
	wmTimer          = 0x0113
	wmCtlColorEdit   = 0x0133
	wmCtlColorStatic = 0x0138
	wmDpiChanged     = 0x02E0

	vkReturn = 0x0D

	idToggle    = 1001
	idConfigBtn = 1002
	idTimer     = 1

	mbOK              = 0x00000000
	mbYesNo           = 0x00000004
	mbIconWarning     = 0x00000030
	mbIconInformation = 0x00000040
	mbDefButton2      = 0x00000100
	idYes             = 6
	swShowNormal      = 1

	emSetSel              = 0x00B1
	emGetSel              = 0x00B0
	emGetRect             = 0x00B2
	emLinesScroll         = 0x00B6
	emScrollCaret         = 0x00B7
	emGetLineCount        = 0x00BA
	emReplaceSel          = 0x00C2
	emGetFirstVisibleLine = 0x00CE
	emSetMargins          = 0x00D3

	swHide   = 0
	swShow   = 5
	swShowNA = 8

	bnClicked = 0

	dtLeft        = 0x00000000
	dtCenter      = 0x00000001
	dtRight       = 0x00000002
	dtVCenter     = 0x00000004
	dtSingleLine  = 0x00000020
	dtCalcRect    = 0x00000400
	dtNoPrefix    = 0x00000800
	dtEndEllipsis = 0x00008000

	odsSelected = 0x0001
	odsGrayed   = 0x0002
	odsDisabled = 0x0004
	odsFocus    = 0x0010

	srcCopy = 0x00CC0020

	psSolid       = 0
	nullBrush     = 5
	nullPen       = 8
	transparentBk = 1
	cleartypeQual = 5

	idcArrow   = 32512
	smCxScreen = 0
	smCyScreen = 1
	logPixelsX = 88

	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010

	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is (HANDLE)-4.
	dpiAwarenessPerMonitorV2 = ^uintptr(3)
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW          = user32.NewProc("RegisterClassExW")
	procCreateWindowExW           = user32.NewProc("CreateWindowExW")
	procDefWindowProcW            = user32.NewProc("DefWindowProcW")
	procGetMessageW               = user32.NewProc("GetMessageW")
	procTranslateMessage          = user32.NewProc("TranslateMessage")
	procDispatchMessageW          = user32.NewProc("DispatchMessageW")
	procIsDialogMessageW          = user32.NewProc("IsDialogMessageW")
	procPostQuitMessage           = user32.NewProc("PostQuitMessage")
	procShowWindow                = user32.NewProc("ShowWindow")
	procUpdateWindow              = user32.NewProc("UpdateWindow")
	procSendMessageW              = user32.NewProc("SendMessageW")
	procSetFocus                  = user32.NewProc("SetFocus")
	procGetFocus                  = user32.NewProc("GetFocus")
	procMoveWindow                = user32.NewProc("MoveWindow")
	procSetWindowPos              = user32.NewProc("SetWindowPos")
	procSetTimer                  = user32.NewProc("SetTimer")
	procKillTimer                 = user32.NewProc("KillTimer")
	procBeginPaint                = user32.NewProc("BeginPaint")
	procEndPaint                  = user32.NewProc("EndPaint")
	procGetClientRect             = user32.NewProc("GetClientRect")
	procInvalidateRect            = user32.NewProc("InvalidateRect")
	procFillRect                  = user32.NewProc("FillRect")
	procDrawTextW                 = user32.NewProc("DrawTextW")
	procSetWindowTextW            = user32.NewProc("SetWindowTextW")
	procLoadCursorW               = user32.NewProc("LoadCursorW")
	procGetDC                     = user32.NewProc("GetDC")
	procReleaseDC                 = user32.NewProc("ReleaseDC")
	procGetSystemMetrics          = user32.NewProc("GetSystemMetrics")
	procGetDpiForWindow           = user32.NewProc("GetDpiForWindow")
	procSetProcessDpiAwarenessCtx = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware        = user32.NewProc("SetProcessDPIAware")

	procCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	procCreatePen              = gdi32.NewProc("CreatePen")
	procCreateFontW            = gdi32.NewProc("CreateFontW")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procSetBkMode              = gdi32.NewProc("SetBkMode")
	procSetTextColor           = gdi32.NewProc("SetTextColor")
	procSetBkColor             = gdi32.NewProc("SetBkColor")
	procRoundRect              = gdi32.NewProc("RoundRect")
	procEllipse                = gdi32.NewProc("Ellipse")
	procGetStockObject         = gdi32.NewProc("GetStockObject")
	procGetDeviceCaps          = gdi32.NewProc("GetDeviceCaps")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type point struct {
	X, Y int32
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type minMaxInfo struct {
	Reserved     point
	MaxSize      point
	MaxPosition  point
	MinTrackSize point
	MaxTrackSize point
}

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	HDC        uintptr
	RcItem     rect
	ItemData   uintptr
}

func rgb(r, g, b uint8) uintptr {
	return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16
}

func setWindowText(hwnd uintptr, s string) {
	p := windows.StringToUTF16Ptr(s)
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(p)))
}

func sendMessage(hwnd, message, wParam, lParam uintptr) uintptr {
	r, _, _ := procSendMessageW.Call(hwnd, message, wParam, lParam)
	return r
}

func selectObject(hdc, obj uintptr) uintptr {
	r, _, _ := procSelectObject.Call(hdc, obj)
	return r
}

func fillRect(hdc uintptr, r rect, brush uintptr) {
	rc := r
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), brush)
}

func getSystemMetrics(index int) int {
	r, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int(r)
}

func getFocus() uintptr {
	r, _, _ := procGetFocus.Call()
	return r
}

func initDPIAwareness() {
	if err := procSetProcessDpiAwarenessCtx.Find(); err == nil {
		procSetProcessDpiAwarenessCtx.Call(dpiAwarenessPerMonitorV2)
		return
	}
	procSetProcessDPIAware.Call()
}

func systemDPI() int {
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return 96
	}
	defer procReleaseDC.Call(0, hdc)
	dpi, _, _ := procGetDeviceCaps.Call(hdc, logPixelsX)
	if dpi == 0 {
		return 96
	}
	return int(dpi)
}
