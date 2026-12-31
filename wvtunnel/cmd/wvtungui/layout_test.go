package main

import (
	"testing"
)

func assertInside(t *testing.T, name string, inner, outer rect) {
	t.Helper()
	if inner.L < outer.L || inner.T < outer.T || inner.R > outer.R || inner.B > outer.B {
		t.Fatalf("%s %+v is not inside %+v", name, inner, outer)
	}
}

func assertPositive(t *testing.T, name string, r rect) {
	t.Helper()
	if r.R <= r.L || r.B <= r.T {
		t.Fatalf("%s has non-positive size: %+v", name, r)
	}
}

func checkLayout(t *testing.T, W, H, dpi int) uiLayout {
	t.Helper()
	l := computeLayout(W, H, dpi)
	frame := rect{0, 0, int32(W), int32(H)}

	assertInside(t, "brand", l.brand, frame)
	assertInside(t, "brandMark", l.brandMark, l.brand)
	assertInside(t, "brandText", l.brandText, l.brand)
	assertInside(t, "pill", l.pill, l.brand)
	assertInside(t, "pillDot", l.pillDot, l.pill)
	assertInside(t, "pillText", l.pillText, l.pill)
	assertPositive(t, "pillText", l.pillText)
	if l.pillText.L < l.pillDot.R {
		t.Fatalf("pill text overlaps dot: dot=%+v text=%+v", l.pillDot, l.pillText)
	}
	if l.brandText.L < l.brandMark.R {
		t.Fatalf("brand text overlaps brand mark")
	}

	assertInside(t, "status", l.status, frame)
	assertInside(t, "statusCaption", l.statusCaption, l.status)
	assertInside(t, "statusTitle", l.statusTitle, l.status)
	assertInside(t, "statusSummary", l.statusSummary, l.status)
	assertInside(t, "button", l.button, l.status)
	assertPositive(t, "button", l.button)
	if l.button.T < l.statusSummary.B {
		t.Fatalf("button overlaps status summary: summary=%+v button=%+v", l.statusSummary, l.button)
	}
	if l.statusTitle.B > l.statusSummary.T {
		t.Fatalf("status title overlaps summary: title=%+v summary=%+v", l.statusTitle, l.statusSummary)
	}

	assertInside(t, "info", l.info, frame)
	assertInside(t, "infoHeader", l.infoHeader, l.info)
	assertInside(t, "configBtn", l.configBtn, l.info)
	assertPositive(t, "configBtn", l.configBtn)
	if l.infoHeader.R > l.configBtn.L {
		t.Fatalf("info header overlaps config button: header=%+v button=%+v", l.infoHeader, l.configBtn)
	}
	assertInside(t, "infoDivider", l.infoDivider, l.info)
	for i, cell := range l.infoCells {
		assertInside(t, "infoCell", cell, l.info)
		assertPositive(t, "infoCell", cell)
		if i%2 == 1 && cell.L < l.infoCells[i-1].R {
			t.Fatalf("info columns overlap: %+v %+v", l.infoCells[i-1], cell)
		}
	}
	if l.infoCells[2].T < l.infoCells[0].B {
		t.Fatalf("info rows overlap")
	}

	assertInside(t, "logCard", l.logCard, frame)
	assertInside(t, "logHeader", l.logHeader, l.logCard)
	assertInside(t, "logHint", l.logHint, l.logCard)
	assertInside(t, "logDivider", l.logDivider, l.logCard)
	assertInside(t, "logBody", l.logBody, l.logCard)
	assertPositive(t, "logBody", l.logBody)
	if l.logBody.T < l.logDivider.B {
		t.Fatalf("log body overlaps divider")
	}

	// Cards stack vertically without overlapping.
	if l.status.B > l.info.T || l.info.B > l.logCard.T {
		t.Fatalf("cards overlap: status=%+v info=%+v log=%+v", l.status, l.info, l.logCard)
	}
	if l.brand.B > l.status.T {
		t.Fatalf("brand overlaps status card")
	}
	// The log area must leave room for content at the supported minimum size.
	if l.logBody.B-l.logBody.T < int32(scaleForDPI(40, dpi)) {
		t.Fatalf("log body too small: %+v", l.logBody)
	}
	return l
}

func TestLayoutDesktopAndMinimumSize(t *testing.T) {
	l := checkLayout(t, 844, 581, 96)
	if l.compact {
		t.Fatalf("expected non-compact layout for 844x581")
	}
	if got, want := l.logCard.B, int32(581-14); got != want {
		t.Fatalf("log card bottom = %d, want %d", got, want)
	}
	if got, want := l.button.R-l.button.L, l.status.R-l.status.L-2*int32(l.pad); got != want {
		t.Fatalf("button width = %d, want %d", got, want)
	}

	l = checkLayout(t, 704, 481, 96) // typical client area at the 720x520 outer minimum
	if !l.compact {
		t.Fatalf("expected compact layout for 704x481")
	}
}

func TestLayoutAtScaledDPI(t *testing.T) {
	for _, dpi := range []int{120, 144, 192} {
		W := scaleForDPI(860, dpi) - scaleForDPI(16, dpi)
		H := scaleForDPI(620, dpi) - scaleForDPI(39, dpi)
		l := checkLayout(t, W, H, dpi)
		// Minimum client ~= 704x481 scaled by DPI must also be supported.
		minW := scaleForDPI(704, dpi)
		minH := scaleForDPI(481, dpi)
		checkLayout(t, minW, minH, dpi)
		if l.button.B-l.button.T != int32(scaleForDPI(50, dpi)) {
			t.Fatalf("dpi %d: button height = %d, want %d", dpi, l.button.B-l.button.T, scaleForDPI(50, dpi))
		}
	}
}

func TestLayoutStaysWithinWindowForSmallSizes(t *testing.T) {
	// The window's min track size prevents these sizes in practice, but the
	// layout must still produce positive rectangles instead of panicking or
	// producing inverted rects if Windows reports a tiny client area.
	for _, tc := range []struct{ w, h int }{{640, 420}, {480, 360}, {200, 200}} {
		l := computeLayout(tc.w, tc.h, 96)
		assertPositive(t, "button", l.button)
		assertPositive(t, "logBody", l.logBody)
	}
}
