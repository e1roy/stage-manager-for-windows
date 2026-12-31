//go:build windows

package winapi

import "unsafe"

var procGetClientRect = user32.NewProc("GetClientRect")

// FrameSize is how much larger a window is than its client area, across
// and down: the room its borders and title bar take, as its app last worked
// them out (WM_NCCALCSIZE).
func FrameSize(h HWND) Point {
	r := WindowRect(h)
	var c Rect
	if !boolCall(procGetClientRect, uintptr(h), uintptr(unsafe.Pointer(&c))) {
		return Point{}
	}
	return Point{X: r.W() - c.W(), Y: r.H() - c.H()}
}

// RestoredFrame is where a minimized window goes back to, as WindowRect and
// FrameBounds will tell then: minimized, they tell of its icon.
func RestoredFrame(h HWND) (rect, frame Rect, ok bool) {
	r, maximized, ok := RestoredRect(h)
	if !ok || maximized {
		return r, r, ok
	}
	const wsThickFrame, smCxSizeFrame, smCxPaddedBorder = 0x00040000, 32, 92
	style, _, _ := procGetWindowLongPtrW.Call(uintptr(h), uintptr(int32ToUintptr(gwlStyle)))
	if uint32(style)&wsThickFrame == 0 {
		return r, r, true
	}
	// The borders it is resized by, left, right and below, are out of sight
	// but for the line DWM draws.
	dpi := uintptr(DpiForWindow(h))
	size, _, _ := procGetSystemMetricsForDpi.Call(smCxSizeFrame, dpi)
	pad, _, _ := procGetSystemMetricsForDpi.Call(smCxPaddedBorder, dpi)
	b := max(int32(size)+int32(pad)-FrameBorder(h), 0)
	return r, Rect{Left: r.Left + b, Top: r.Top, Right: r.Right - b, Bottom: r.Bottom - b}, true
}

var procGetSystemMetricsForDpi = user32.NewProc("GetSystemMetricsForDpi")

var procIsWindowArranged = user32.NewProc("IsWindowArranged")

// IsArranged reports whether a window is snapped to a part of its display.
// Windows 10 before 1903 does not tell.
func IsArranged(h HWND) bool {
	return procIsWindowArranged.Find() == nil && boolCall(procIsWindowArranged, uintptr(h))
}

// CornerRadius is how far Windows rounds the corners of a window, in DIPs:
// by 8 on Windows 11, or 4 where its app asks for small ones, and not at all
// while the window is maximized or snapped, where its app asks for none, or
// on Windows 10.
func CornerRadius(h HWND) float32 {
	if !RoundsWindows() || IsZoomed(h) || IsArranged(h) {
		return 0
	}
	const (
		dwmwaWindowCornerPreference = 33
		doNotRound, roundSmall      = 1, 3
	)
	var v uint32
	if hr, _, _ := procDwmGetWindowAttribute.Call(uintptr(h), dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v)); hr == 0 {
		switch v {
		case doNotRound:
			return 0
		case roundSmall:
			return 4
		}
	}
	return 8
}

// FrameBorder is how thick the line is that Windows 11 draws around a
// window's frame, in pixels: the outermost of FrameBounds. 0 where Windows
// draws none, or does not say, as Windows 10.
func FrameBorder(h HWND) int32 {
	const dwmwaVisibleFrameBorderThickness = 37
	var v uint32
	if hr, _, _ := procDwmGetWindowAttribute.Call(uintptr(h), dwmwaVisibleFrameBorderThickness, uintptr(unsafe.Pointer(&v)), unsafe.Sizeof(v)); hr != 0 {
		return 0
	}
	return int32(min(v, 16))
}
