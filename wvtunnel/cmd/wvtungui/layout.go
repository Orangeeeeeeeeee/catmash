package main

// Shared, platform-independent layout and geometry helpers. Pure Go so the
// geometry can be unit tested on any host; the Windows paint code consumes the
// resulting device-pixel rectangles.

// rect is a Win32 RECT (device pixels, right/bottom exclusive).
type rect struct {
	L, T, R, B int32
}

// uiLayout holds the scaled pixel rectangles for every painted region and
// for the two child controls (owner-drawn button and read-only log edit).
type uiLayout struct {
	brand         rect
	brandMark     rect
	brandText     rect
	pill          rect
	pillDot       rect
	pillText      rect
	status        rect
	statusCaption rect
	statusTitle   rect
	statusSummary rect
	button        rect
	info          rect
	infoHeader    rect
	configBtn     rect
	infoDivider   rect
	infoCells     [4]rect
	logCard       rect
	logHeader     rect
	logHint       rect
	logDivider    rect
	logBody       rect
	compact       bool
	pad           int
}

// scaleForDPI converts a DIP value to device pixels for dpi (96 = 100%).
func scaleForDPI(v, dpi int) int {
	if dpi <= 0 {
		dpi = 96
	}
	return (v*dpi + 48) / 96
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func computeLayout(W, H, dpi int) uiLayout {
	var l uiLayout

	compact := H < scaleForDPI(540, dpi)
	l.compact = compact

	marginX := scaleForDPI(20, dpi)
	top := scaleForDPI(14, dpi)
	bottom := scaleForDPI(14, dpi)
	gap := scaleForDPI(12, dpi)
	brandH := scaleForDPI(40, dpi)
	pad := scaleForDPI(20, dpi)
	statusH := scaleForDPI(168, dpi)
	infoH := scaleForDPI(160, dpi)
	if compact {
		marginX = scaleForDPI(16, dpi)
		top = scaleForDPI(10, dpi)
		bottom = scaleForDPI(10, dpi)
		gap = scaleForDPI(8, dpi)
		brandH = scaleForDPI(34, dpi)
		pad = scaleForDPI(12, dpi)
		statusH = scaleForDPI(152, dpi)
		infoH = scaleForDPI(136, dpi)
	}
	l.pad = pad

	innerW := W - 2*marginX
	if innerW < scaleForDPI(240, dpi) {
		innerW = scaleForDPI(240, dpi)
	}
	x0 := marginX

	y := top

	// Brand row.
	l.brand = rect{int32(x0), int32(y), int32(x0 + innerW), int32(y + brandH)}
	markSize := scaleForDPI(32, dpi)
	if compact {
		markSize = scaleForDPI(28, dpi)
	}
	markTop := y + (brandH-markSize)/2
	l.brandMark = rect{int32(x0), int32(markTop), int32(x0 + markSize), int32(markTop + markSize)}
	l.brandText = rect{int32(x0 + markSize + scaleForDPI(10, dpi)), int32(y), int32(x0 + innerW), int32(y + brandH)}

	pillW := scaleForDPI(104, dpi)
	pillH := scaleForDPI(30, dpi)
	pillX := x0 + innerW - pillW
	pillY := y + (brandH-pillH)/2
	l.pill = rect{int32(pillX), int32(pillY), int32(pillX + pillW), int32(pillY + pillH)}
	dotSize := scaleForDPI(8, dpi)
	dotX := pillX + scaleForDPI(14, dpi) - dotSize/2
	dotY := pillY + pillH/2 - dotSize/2
	l.pillDot = rect{int32(dotX), int32(dotY), int32(dotX + dotSize), int32(dotY + dotSize)}
	l.pillText = rect{int32(dotX + dotSize + scaleForDPI(7, dpi)), int32(pillY), int32(pillX + pillW - scaleForDPI(8, dpi)), int32(pillY + pillH)}

	y += brandH + gap

	// Main status card.
	l.status = rect{int32(x0), int32(y), int32(x0 + innerW), int32(y + statusH)}
	sx, sy := x0, y
	l.statusCaption = rect{int32(sx + pad), int32(sy + pad), int32(sx + innerW - pad), int32(sy + pad + scaleForDPI(18, dpi))}
	titleTop := sy + pad + scaleForDPI(16, dpi)
	l.statusTitle = rect{int32(sx + pad), int32(titleTop), int32(sx + innerW - pad), int32(titleTop + scaleForDPI(40, dpi))}
	summaryTop := sy + pad + scaleForDPI(56, dpi)
	l.statusSummary = rect{int32(sx + pad), int32(summaryTop), int32(sx + innerW - pad), int32(summaryTop + scaleForDPI(20, dpi))}
	buttonH := scaleForDPI(50, dpi)
	buttonBottom := sy + statusH - pad
	l.button = rect{
		int32(sx + pad), int32(buttonBottom - buttonH),
		int32(sx + innerW - pad), int32(buttonBottom),
	}
	y += statusH + gap

	// Connection info card.
	l.info = rect{int32(x0), int32(y), int32(x0 + innerW), int32(y + infoH)}
	ix, iy := x0, y
	headerH := scaleForDPI(22, dpi)
	configW := scaleForDPI(92, dpi)
	headerGap := scaleForDPI(8, dpi)
	l.configBtn = rect{int32(ix + innerW - pad - configW), int32(iy + pad), int32(ix + innerW - pad), int32(iy + pad + headerH)}
	l.infoHeader = rect{int32(ix + pad), int32(iy + pad), int32(ix + innerW - pad - configW - headerGap), int32(iy + pad + headerH)}
	dividerY := iy + pad + headerH + scaleForDPI(8, dpi)
	l.infoDivider = rect{int32(ix + pad), int32(dividerY), int32(ix + innerW - pad), int32(dividerY + maxInt(1, scaleForDPI(1, dpi)))}
	gridTop := dividerY + scaleForDPI(8, dpi)
	colGap := scaleForDPI(20, dpi)
	colW := (innerW - 2*pad - colGap) / 2
	rowH := scaleForDPI(45, dpi)
	for i := 0; i < 4; i++ {
		row := i / 2
		col := i % 2
		left := ix + pad + col*(colW+colGap)
		topY := gridTop + row*rowH
		l.infoCells[i] = rect{int32(left), int32(topY), int32(left + colW), int32(topY + rowH - scaleForDPI(8, dpi))}
	}
	y += infoH + gap

	// Log card fills the remaining height.
	logBottom := H - bottom
	minLogH := scaleForDPI(96, dpi)
	if logBottom-y < minLogH {
		logBottom = y + minLogH
	}
	l.logCard = rect{int32(x0), int32(y), int32(x0 + innerW), int32(logBottom)}
	lx, ly := x0, y
	logHeaderH := scaleForDPI(22, dpi)
	l.logHeader = rect{int32(lx + pad), int32(ly + pad), int32(lx + innerW - pad), int32(ly + pad + logHeaderH)}
	hintW := scaleForDPI(120, dpi)
	l.logHint = rect{int32(lx + innerW - pad - hintW), int32(ly + pad), int32(lx + innerW - pad), int32(ly + pad + logHeaderH)}
	logDividerY := ly + pad + logHeaderH + scaleForDPI(8, dpi)
	l.logDivider = rect{int32(lx + pad), int32(logDividerY), int32(lx + innerW - pad), int32(logDividerY + maxInt(1, scaleForDPI(1, dpi)))}
	bodyTop := logDividerY + scaleForDPI(10, dpi)
	bodyBottom := logBottom - pad
	if bodyBottom-bodyTop < scaleForDPI(40, dpi) {
		bodyBottom = bodyTop + scaleForDPI(40, dpi)
	}
	l.logBody = rect{int32(lx + pad), int32(bodyTop), int32(lx + innerW - pad), int32(bodyBottom)}
	return l
}
