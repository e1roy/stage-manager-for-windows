//go:build windows

package winapi

var (
	procSetWindowRgn       = user32.NewProc("SetWindowRgn")
	procCombineRgn         = gdi32.NewProc("CombineRgn")
	procCreateRoundRectRgn = gdi32.NewProc("CreateRoundRectRgn")
)

// Ring is the surroundings of a window: what is within Outer, but not
// within Inner, a rectangle with corners rounded by Radius.
type Ring struct {
	Inner, Outer Rect
	Radius       int32
}

// CutRings has window h, which shows over all of area, show nothing in the
// rings, except in the rectangles of keep; all in screen pixels. It is for
// Stage Manager's own windows. Unlike what a window draws, which reaches the
// screen some frames later, it takes effect as moving a window does, so that
// one done right after the other shows in the same frame.
func CutRings(h HWND, area Rect, rings []Ring, keep []Rect) {
	const rgnOr, rgnDiff = 2, 4
	rect := func(r Rect) uintptr {
		r = r.Offset(-area.Left, -area.Top)
		g, _, _ := procCreateRectRgn.Call(int32ToUintptr(r.Left), int32ToUintptr(r.Top), int32ToUintptr(r.Right), int32ToUintptr(r.Bottom))
		return g
	}
	all := rect(area)
	combine := func(g uintptr, mode uintptr) {
		procCombineRgn.Call(all, all, g, mode)
		procDeleteObject.Call(g)
	}
	for _, r := range rings {
		combine(rect(r.Outer), rgnDiff)
	}
	for _, r := range rings {
		in := r.Inner.Offset(-area.Left, -area.Top)
		// Its right and bottom edges are left out of a round rectangle once
		// more than of a plain one.
		g, _, _ := procCreateRoundRectRgn.Call(int32ToUintptr(in.Left), int32ToUintptr(in.Top), int32ToUintptr(in.Right+1), int32ToUintptr(in.Bottom+1),
			uintptr(2*r.Radius), uintptr(2*r.Radius))
		combine(g, rgnOr)
	}
	for _, r := range keep {
		combine(rect(r), rgnOr)
	}
	// The window takes the region over, unless it refuses it.
	if r, _, _ := procSetWindowRgn.Call(uintptr(h), all, 0); r == 0 {
		procDeleteObject.Call(all)
	}
}

// Uncut has a window show all it draws again.
func Uncut(h HWND) { procSetWindowRgn.Call(uintptr(h), 0, 0) }
