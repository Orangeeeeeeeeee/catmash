//go:build windows

package main

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	logMaxLines    = 200
	logTrimToLines = 200
	logTrimAtLines = 300
	displayToken   = 20 // refresh config/policy display every 20 timer ticks (2s)

	uiFontFace  = "Microsoft YaHei UI"
	uiBrandFace = "Segoe UI"

	fwNormal   = 400
	fwSemibold = 600
	fwBold     = 700
)

type uiFonts struct {
	brand   uintptr
	caption uintptr
	body    uintptr
	button  uintptr
	title   uintptr
	display uintptr
	pill    uintptr
	log     uintptr
}

type uiState struct {
	hwnd       uintptr
	hwndLog    uintptr
	hwndBtn    uintptr
	hwndConfig uintptr

	dpi     int
	clientW int
	clientH int

	bgBrush      uintptr
	surfaceBrush uintptr
	mutedBrush   uintptr
	accentBrush  uintptr
	successBrush uintptr

	fonts uiFonts

	display    displayInfo
	phase      int
	notice     string
	admin      bool
	timerTicks int
	logLines   []string
	logShown   bool
}

func (u *uiState) dp(v int) int {
	return scaleForDPI(v, u.dpi)
}

func createUIFont(px, weight int, face string) uintptr {
	name := windows.StringToUTF16Ptr(face)
	h, _, _ := procCreateFontW.Call(
		uintptr(-int32(px)), 0, 0, 0, uintptr(weight),
		0, 0, 0, 1, 0, 0, cleartypeQual, 0,
		uintptr(unsafe.Pointer(name)),
	)
	return h
}

func windowDPI(hwnd uintptr) int {
	if procGetDpiForWindow.Find() == nil {
		if r, _, _ := procGetDpiForWindow.Call(hwnd); r > 0 {
			return int(r)
		}
	}
	return systemDPI()
}

func (u *uiState) init(hwnd uintptr) {
	u.hwnd = hwnd
	u.dpi = windowDPI(hwnd)
	u.clientW = u.dp(860)
	u.clientH = u.dp(600)
	u.phase = currentPhase()
	u.admin = currentAdmin
	u.logLines = nil
	u.logShown = false
	u.timerTicks = 0

	u.bgBrush = solidBrush(rgb(0xF6, 0xF5, 0xF2))
	u.surfaceBrush = solidBrush(rgb(0xFF, 0xFF, 0xFF))
	u.mutedBrush = solidBrush(rgb(0xF1, 0xEF, 0xEA))
	u.accentBrush = solidBrush(rgb(0xFF, 0xF1, 0xE4))
	u.successBrush = solidBrush(rgb(0xE8, 0xF5, 0xEE))
	u.createFonts()

	u.display = loadDisplayInfo(baseDir)
	u.createChildren()
	u.applyFonts()
}

func solidBrush(color uintptr) uintptr {
	h, _, _ := procCreateSolidBrush.Call(color)
	return h
}

func (u *uiState) createFonts() {
	dpi := u.dpi
	u.fonts = uiFonts{
		brand:   createUIFont(scaleForDPI(20, dpi), fwBold, uiBrandFace),
		caption: createUIFont(scaleForDPI(12, dpi), fwNormal, uiFontFace),
		body:    createUIFont(scaleForDPI(14, dpi), fwNormal, uiFontFace),
		button:  createUIFont(scaleForDPI(15, dpi), fwSemibold, uiFontFace),
		title:   createUIFont(scaleForDPI(16, dpi), fwSemibold, uiFontFace),
		display: createUIFont(scaleForDPI(28, dpi), fwBold, uiFontFace),
		pill:    createUIFont(scaleForDPI(12, dpi), fwSemibold, uiFontFace),
		log:     createUIFont(scaleForDPI(13, dpi), fwNormal, uiFontFace),
	}
}

func (u *uiState) applyFonts() {
	if u.hwndLog != 0 {
		sendMessage(u.hwndLog, wmSetFont, u.fonts.log, 1)
	}
	if u.hwndBtn != 0 {
		sendMessage(u.hwndBtn, wmSetFont, u.fonts.button, 1)
	}
	if u.hwndConfig != 0 {
		sendMessage(u.hwndConfig, wmSetFont, u.fonts.caption, 1)
	}
}

func (u *uiState) releaseFonts() {
	for _, f := range []*uintptr{
		&u.fonts.brand, &u.fonts.caption, &u.fonts.body, &u.fonts.button,
		&u.fonts.title, &u.fonts.display, &u.fonts.pill, &u.fonts.log,
	} {
		if *f != 0 {
			procDeleteObject.Call(*f)
			*f = 0
		}
	}
}

func (u *uiState) releaseResources() {
	u.releaseFonts()
	for _, b := range []*uintptr{&u.bgBrush, &u.surfaceBrush, &u.mutedBrush, &u.accentBrush, &u.successBrush} {
		if *b != 0 {
			procDeleteObject.Call(*b)
			*b = 0
		}
	}
}

func (u *uiState) createChildren() {
	hinst, _, _ := procGetModuleHandleW.Call(0)
	editStyle := uintptr(wsChild | wsVScroll | wsTabStop | esMultiline | esAutoVScroll | esReadOnly)
	u.hwndLog = createChildWindow(0, "EDIT", "", editStyle, 0, u.hwnd, hinst)
	buttonStyle := uintptr(wsChild | wsVisible | wsTabStop | bsOwnerDraw)
	u.hwndBtn = createChildWindow(0, "BUTTON", buttonLabelForPhase(u.phase), buttonStyle, idToggle, u.hwnd, hinst)
	configStyle := uintptr(wsChild | wsVisible | wsTabStop | bsPushButton)
	u.hwndConfig = createChildWindow(0, "BUTTON", "打开配置", configStyle, idConfigBtn, u.hwnd, hinst)
}

func createChildWindow(exStyle uintptr, class, text string, style uintptr, id uintptr, parent, hInst uintptr) uintptr {
	cls := windows.StringToUTF16Ptr(class)
	txt := windows.StringToUTF16Ptr(text)
	h, _, _ := procCreateWindowExW.Call(
		exStyle, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(txt)), style,
		0, 0, 10, 10, parent, id, hInst, 0,
	)
	return h
}

func (u *uiState) layout() uiLayout {
	return computeLayout(u.clientW, u.clientH, u.dpi)
}

func (u *uiState) relayout() {
	l := u.layout()
	if u.hwndBtn != 0 {
		w := maxInt(1, int(l.button.R-l.button.L))
		h := maxInt(1, int(l.button.B-l.button.T))
		procMoveWindow.Call(u.hwndBtn, uintptr(l.button.L), uintptr(l.button.T), uintptr(w), uintptr(h), 1)
	}
	if u.hwndLog != 0 {
		w := maxInt(1, int(l.logBody.R-l.logBody.L))
		h := maxInt(1, int(l.logBody.B-l.logBody.T))
		procMoveWindow.Call(u.hwndLog, uintptr(l.logBody.L), uintptr(l.logBody.T), uintptr(w), uintptr(h), 1)
	}
	if u.hwndConfig != 0 {
		w := maxInt(1, int(l.configBtn.R-l.configBtn.L))
		h := maxInt(1, int(l.configBtn.B-l.configBtn.T))
		procMoveWindow.Call(u.hwndConfig, uintptr(l.configBtn.L), uintptr(l.configBtn.T), uintptr(w), uintptr(h), 1)
	}
}

func (u *uiState) invalidate() {
	if u.hwnd != 0 {
		procInvalidateRect.Call(u.hwnd, 0, 0)
	}
}

// appendLogLines appends freshly drained lines to the edit control. The edit
// is hidden until the first line arrives so the card can show a placeholder.
func (u *uiState) appendLogLines(lines []string) {
	if u.hwndLog == 0 || len(lines) == 0 {
		return
	}
	if !u.logShown {
		u.logShown = true
		procShowWindow.Call(u.hwndLog, swShowNA)
		// The log edit may have been painted over while hidden.
		u.invalidate()
	}

	u.logLines = append(u.logLines, lines...)

	if len(u.logLines) > logTrimAtLines {
		trimmed := len(u.logLines) - logTrimToLines
		u.logLines = append([]string(nil), u.logLines[trimmed:]...)
		setWindowText(u.hwndLog, strings.Join(u.logLines, "\r\n")+"\r\n")
		sendMessage(u.hwndLog, emSetSel, ^uintptr(0), ^uintptr(0))
		sendMessage(u.hwndLog, emScrollCaret, 0, 0)
		return
	}

	chunk := strings.Join(lines, "\r\n") + "\r\n"
	sendMessage(u.hwndLog, emSetSel, ^uintptr(0), ^uintptr(0))
	replacesel(u.hwndLog, chunk)
	sendMessage(u.hwndLog, emScrollCaret, 0, 0)
}

func replacesel(hwnd uintptr, text string) {
	ptr := windows.StringToUTF16Ptr(text)
	// EM_REPLACESEL takes WPARAM = BOOL canRedo (only meaningful for rich edit);
	// zero is accepted for plain EDIT controls.
	procSendMessageW.Call(hwnd, emReplaceSel, 0, uintptr(unsafe.Pointer(ptr)))
}

func (u *uiState) setPhase(phase int) {
	if u.phase == phase {
		return
	}
	if u.phase == statusConnecting && phase != statusConnecting {
		u.notice = ""
	}
	u.phase = phase
	if u.hwndBtn != 0 {
		setWindowText(u.hwndBtn, buttonLabelForPhase(phase))
		procInvalidateRect.Call(u.hwndBtn, 0, 0)
	}
	u.invalidate()
}

func (u *uiState) onTimer() {
	if lines := gui.logs.take(); len(lines) > 0 {
		for _, line := range lines {
			if notice := interactiveNotice(line); notice != "" {
				u.notice = notice
			}
		}
		u.appendLogLines(lines)
	}
	u.setPhase(currentPhase())

	u.timerTicks++
	if u.timerTicks%displayToken == 0 {
		info := loadDisplayInfo(baseDir)
		if info != u.display {
			u.display = info
			u.invalidate()
		}
	}
}

func (u *uiState) onDpiChanged(newDPI int, suggested *rect) {
	if newDPI <= 0 {
		newDPI = 96
	}
	u.dpi = newDPI
	u.releaseFonts()
	u.createFonts()
	u.applyFonts()
	if suggested != nil {
		procSetWindowPos.Call(
			u.hwnd, 0,
			uintptr(suggested.L), uintptr(suggested.T),
			uintptr(suggested.R-suggested.L), uintptr(suggested.B-suggested.T),
			swpNoZOrder|swpNoActivate,
		)
	} else {
		w := u.dp(860)
		h := u.dp(620)
		procSetWindowPos.Call(u.hwnd, 0, 0, 0, uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate)
	}
	u.relayout()
	u.invalidate()
}

func (u *uiState) paint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	w := maxInt(1, u.clientW)
	h := maxInt(1, u.clientH)

	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	if memDC != 0 && bmp != 0 {
		old := selectObject(memDC, bmp)
		u.draw(memDC)
		procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, srcCopy)
		selectObject(memDC, old)
		procDeleteObject.Call(bmp)
		procDeleteDC.Call(memDC)
	} else {
		if memDC != 0 {
			procDeleteDC.Call(memDC)
		}
		if bmp != 0 {
			procDeleteObject.Call(bmp)
		}
		u.draw(hdc)
	}
	procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
}

func (u *uiState) draw(hdc uintptr) {
	dpi := u.dpi
	l := u.layout()

	textColor := rgb(0x1F, 0x2B, 0x4D)
	secondary := rgb(0x62, 0x6C, 0x7E)
	muted := rgb(0x99, 0xA1, 0xAF)
	border := rgb(0xE8, 0xE3, 0xDA)
	accent := rgb(0xF9, 0x92, 0x3B)
	accentStrong := rgb(0xB8, 0x5A, 0x16)
	success := rgb(0x1D, 0x8A, 0x5B)

	// Background.
	fillRect(hdc, rect{0, 0, int32(u.clientW), int32(u.clientH)}, u.bgBrush)

	// Brand row.
	markRadius := scaleForDPI(9, dpi)
	brandBrush := solidBrush(accent)
	u.roundRectWithBrush(hdc, l.brandMark, markRadius, brandBrush, 0, 0)
	procDeleteObject.Call(brandBrush)
	drawText(hdc, "C", l.brandMark, u.fonts.brand, rgb(0xFF, 0xFF, 0xFF),
		dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
	drawText(hdc, "CatMash", l.brandText, u.fonts.brand, textColor,
		dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)

	// Status pill.
	pillFill := u.mutedBrush
	pillTextColor := secondary
	dotColor := muted
	switch u.phase {
	case statusConnected:
		pillFill = u.successBrush
		pillTextColor = success
		dotColor = success
	case statusConnecting:
		pillFill = u.accentBrush
		pillTextColor = accentStrong
		dotColor = accent
	}
	u.roundRectWithBrush(hdc, l.pill, (int(l.pill.B-l.pill.T)+1)/2, pillFill, 0, 0)
	u.ellipse(hdc, l.pillDot, dotColor)
	drawText(hdc, phasePillTitle(u.phase), l.pillText, u.fonts.pill, pillTextColor,
		dtLeft|dtVCenter|dtSingleLine|dtNoPrefix)

	// Main status card.
	u.drawCard(hdc, l.status, border, dpi)
	drawText(hdc, "当前状态", l.statusCaption, u.fonts.caption, secondary,
		dtLeft|dtVCenter|dtSingleLine|dtNoPrefix)
	titleColor := textColor
	if u.phase == statusConnected {
		titleColor = success
	}
	drawText(hdc, phaseTitle(u.phase), l.statusTitle, u.fonts.display, titleColor,
		dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
	summaryColor := secondary
	if u.phase == statusIdle && u.display.ConfigState == configInvalid {
		summaryColor = rgb(0xC1, 0x3B, 0x33)
	}
	summaryText := u.display.summary(u.phase)
	if u.phase == statusConnecting && u.notice != "" {
		summaryText = u.notice
	} else if u.phase == statusIdle && !u.admin {
		summaryText = summaryText + "（当前非管理员，创建 TUN 需要管理员权限）"
	}
	drawText(hdc, summaryText, l.statusSummary, u.fonts.body, summaryColor,
		dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)

	// Connection info card.
	u.drawCard(hdc, l.info, border, dpi)
	drawText(hdc, "连接信息", l.infoHeader, u.fonts.title, textColor,
		dtLeft|dtVCenter|dtSingleLine|dtNoPrefix)
	fillRect(hdc, l.infoDivider, border)

	labels := [4]string{"网关", "虚拟 IP", "策略版本", "MTU"}
	values := [4]string{
		valueOrDash(u.display.Gateway),
		valueOrDash(u.display.VirtualIP),
		valueOrDash(u.display.PolicyVersion),
		valueOrDash(u.display.MTU),
	}
	for i := 0; i < 4; i++ {
		cell := l.infoCells[i]
		labelRect := rect{cell.L, cell.T, cell.R, cell.T + int32(scaleForDPI(16, dpi))}
		valueRect := rect{cell.L, cell.T + int32(scaleForDPI(17, dpi)), cell.R, cell.B}
		drawText(hdc, labels[i], labelRect, u.fonts.caption, secondary,
			dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
		valueColor := textColor
		if values[i] == "—" {
			valueColor = muted
		}
		drawText(hdc, values[i], valueRect, u.fonts.title, valueColor,
			dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
	}

	// Log card.
	u.drawCard(hdc, l.logCard, border, dpi)
	drawText(hdc, "日志", l.logHeader, u.fonts.title, textColor,
		dtLeft|dtVCenter|dtSingleLine|dtNoPrefix)
	drawText(hdc, "最近 "+itoa(logMaxLines)+" 行", l.logHint, u.fonts.caption, muted,
		dtRight|dtVCenter|dtSingleLine|dtNoPrefix)
	fillRect(hdc, l.logDivider, border)
	if !u.logShown {
		drawText(hdc, "暂无日志，启动 VPN 后这里会实时显示连接日志", l.logBody, u.fonts.body, muted,
			dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
	}

}

func phasePillTitle(phase int) string {
	if phase == statusConnected {
		return "已连接"
	}
	return "未连接"
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func (u *uiState) drawCard(hdc uintptr, r rect, borderColor uintptr, dpi int) {
	u.roundRectWithBrush(hdc, r, scaleForDPI(20, dpi), u.surfaceBrush, borderColor, maxInt(1, scaleForDPI(1, dpi)))
}

func (u *uiState) roundRectWithBrush(hdc uintptr, r rect, radius int, fillBrush, borderColor uintptr, borderWidth int) {
	brush := fillBrush
	if brush == 0 {
		brush, _, _ = procGetStockObject.Call(nullBrush)
	}
	var pen uintptr
	ownedPen := false
	if borderColor != 0 && borderWidth > 0 {
		pen, _, _ = procCreatePen.Call(psSolid, uintptr(borderWidth), borderColor)
		ownedPen = true
	} else {
		pen, _, _ = procGetStockObject.Call(nullPen)
	}
	oldBrush := selectObject(hdc, brush)
	oldPen := selectObject(hdc, pen)
	procRoundRect.Call(hdc, uintptr(r.L), uintptr(r.T), uintptr(r.R), uintptr(r.B), uintptr(radius*2), uintptr(radius*2))
	selectObject(hdc, oldBrush)
	selectObject(hdc, oldPen)
	if ownedPen {
		procDeleteObject.Call(pen)
	}
}

func (u *uiState) ellipse(hdc uintptr, r rect, color uintptr) {
	brush := solidBrush(color)
	pen, _, _ := procGetStockObject.Call(nullPen)
	oldBrush := selectObject(hdc, brush)
	oldPen := selectObject(hdc, pen)
	procEllipse.Call(hdc, uintptr(r.L), uintptr(r.T), uintptr(r.R), uintptr(r.B))
	selectObject(hdc, oldBrush)
	selectObject(hdc, oldPen)
	procDeleteObject.Call(brush)
}

func drawText(hdc uintptr, s string, r rect, font, color uintptr, flags uintptr) {
	if s == "" {
		return
	}
	ptr := windows.StringToUTF16Ptr(s)
	rc := r
	selectObject(hdc, font)
	procSetBkMode.Call(hdc, transparentBk)
	procSetTextColor.Call(hdc, color)
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(ptr)), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), flags)
}

func (u *uiState) drawButton(dis *drawItemStruct) {
	if dis == nil || dis.HDC == 0 {
		return
	}
	hdc := dis.HDC
	// The button sits on the white status card; clear with white first.
	fillRect(hdc, dis.RcItem, u.surfaceBrush)

	radius := scaleForDPI(14, u.dpi)
	bg := rgb(0x1F, 0x2B, 0x4D)
	if dis.ItemState&odsSelected != 0 {
		bg = rgb(0x2B, 0x3A, 0x63)
	}
	brush := solidBrush(bg)
	u.roundRectWithBrush(hdc, dis.RcItem, radius, brush, 0, 0)
	procDeleteObject.Call(brush)
	drawText(hdc, u.buttonLabelText(), dis.RcItem, u.fonts.button, rgb(0xFF, 0xFF, 0xFF),
		dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)

	if dis.ItemState&odsFocus != 0 {
		inset := scaleForDPI(4, u.dpi)
		ring := rect{
			dis.RcItem.L + int32(inset), dis.RcItem.T + int32(inset),
			dis.RcItem.R - int32(inset), dis.RcItem.B - int32(inset),
		}
		u.roundRectWithBrush(hdc, ring, maxInt(1, radius-inset), 0, rgb(0xF9, 0x92, 0x3B), maxInt(1, scaleForDPI(2, u.dpi)))
	}
}

// buttonLabelText mirrors the label the button child currently shows.
func (u *uiState) buttonLabelText() string {
	return buttonLabelForPhase(u.phase)
}
