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
