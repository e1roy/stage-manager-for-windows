//go:build windows

package winapi

import (
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// HWND is a window handle. It is a plain integer so that it can key maps
// and travel through JSON.
type HWND uintptr

// Rect is a rectangle in physical screen pixels, as Win32 reports them.
type Rect struct{ Left, Top, Right, Bottom int32 }

func (r Rect) W() int32    { return r.Right - r.Left }
func (r Rect) H() int32    { return r.Bottom - r.Top }
func (r Rect) Empty() bool { return r.W() <= 0 || r.H() <= 0 }
func (r Rect) Offset(dx, dy int32) Rect {
	return Rect{r.Left + dx, r.Top + dy, r.Right + dx, r.Bottom + dy}
}

// Intersects reports whether two rectangles share any pixel.

// Inset is r with every edge n pixels further in, or out for a negative n.
func (r Rect) Inset(n int32) Rect {
	return Rect{r.Left + n, r.Top + n, r.Right - n, r.Bottom - n}
}

func (r Rect) Intersects(o Rect) bool {
	return r.Left < o.Right && o.Left < r.Right && r.Top < o.Bottom && o.Top < r.Bottom
}

// Contains reports whether the point lies inside the rectangle.
func (r Rect) Contains(p Point) bool {
	return p.X >= r.Left && p.X < r.Right && p.Y >= r.Top && p.Y < r.Bottom
}

type Point struct{ X, Y int32 }

const (
	gaRoot      = 2
	gaRootOwner = 3
	gwOwner     = 4
	gwlStyle    = -16
	gwlExStyle  = -20

	WsExTopmost     = 0x00000008
	WsExTransparent = 0x00000020
	WsExToolWindow  = 0x00000080
	WsExAppWindow   = 0x00040000
	WsExLayered     = 0x00080000
	WsExNoActivate  = 0x08000000

	dwmwaNCRenderingEnabled       = 1
	dwmwaExtendedFrameBounds      = 9
	dwmwaCloaked                  = 14
	dwmwaTransitionsForceDisabled = 3

	SwpNoSize         = 0x0001
	SwpNoMove         = 0x0002
	SwpNoZOrder       = 0x0004
	SwpNoRedraw       = 0x0008
	SwpNoActivate     = 0x0010
	SwpNoOwnerZOrder  = 0x0200
	SwpAsyncWindowPos = 0x4000
	SwpFrameChanged   = 0x0020
	SwpShowWindow     = 0x0040

	HwndTop       HWND = 0
	HwndTopmost   HWND = ^HWND(0)     // -1
	HwndNoTopmost HWND = ^HWND(0) - 1 // -2

	swRestore         = 9
	swShowNoActivate  = 4
	swMinimize        = 6
	swShowMinimized   = 2
	swShowMinNoActive = 7
	swHide            = 0

	wsActiveCaption = 0x0001
)

var enumMu sync.Mutex
var enumFn func(HWND) bool
var enumCallback = syscall.NewCallback(func(h, _ uintptr) uintptr {
	if enumFn(HWND(h)) {
		return 1
	}
	return 0
})

// EnumWindows calls fn for every top-level window, front-most first, until
// fn returns false. Calls are serialized: fn must not enumerate again.
func EnumWindows(fn func(HWND) bool) {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumFn = fn
	procEnumWindows.Call(enumCallback, 0)
	enumFn = nil
}

var childMu sync.Mutex
var childFn func(HWND) bool
var childCallback = syscall.NewCallback(func(h, _ uintptr) uintptr {
	if childFn(HWND(h)) {
		return 1
	}
	return 0
})

// EnumChildWindows calls fn for the descendants of parent until it returns false.
func EnumChildWindows(parent HWND, fn func(HWND) bool) {
	childMu.Lock()
	defer childMu.Unlock()
	childFn = fn
	procEnumChildWindows.Call(uintptr(parent), childCallback, 0)
	childFn = nil
}

func boolCall(p *syscall.LazyProc, args ...uintptr) bool {
	r, _, _ := p.Call(args...)
	return r != 0
}

func IsWindow(h HWND) bool        { return h != 0 && boolCall(procIsWindow, uintptr(h)) }
func IsWindowVisible(h HWND) bool { return boolCall(procIsWindowVisible, uintptr(h)) }
func IsIconic(h HWND) bool        { return boolCall(procIsIconic, uintptr(h)) }
func IsZoomed(h HWND) bool        { return boolCall(procIsZoomed, uintptr(h)) }

// IsHung reports whether a window's app has stopped taking messages, as
// Windows tells when it shows a ghost window in its place.
func IsHung(h HWND) bool { return boolCall(procIsHungAppWindow, uintptr(h)) }

// smtoAbortIfHung makes SendMessageTimeout give up at once on a window
// Windows already counts as hung.
const smtoAbortIfHung = 0x0002

// Responsive reports whether a window's thread takes a message within
// timeout. IsHung only turns true once an app has not taken any for five
// seconds; this tells sooner, before a call that waits for the app.
func Responsive(h HWND, timeout time.Duration) bool {
	const wmNull = 0x0000
	var res uintptr
	ok, _, _ := procSendMessageTimeoutW.Call(uintptr(h), wmNull, 0, 0, smtoAbortIfHung, uintptr(timeout.Milliseconds()), uintptr(unsafe.Pointer(&res)))
	return ok != 0
}

// WindowRect returns the window's rectangle, invisible resize borders included.
func WindowRect(h HWND) Rect {
	var r Rect
	procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&r)))
	return r
}

// FrameBounds returns the visible frame DWM draws, without the invisible
// resize borders around it, or the window rectangle where DWM has none.
func FrameBounds(h HWND) Rect {
	var r Rect
	hr, _, _ := procDwmGetWindowAttribute.Call(uintptr(h), dwmwaExtendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r))
	if hr != 0 || r.Empty() {
		return WindowRect(h)
	}
	return r
}

// CastsFrameShadow reports whether DWM draws its shadow around the window.
// It draws none where it draws no frame, nor around a window shaped by a
// window region, as apps that draw their own rounded frame and shadow are.
func CastsFrameShadow(h HWND) bool {
	var enabled int32
	if hr, _, _ := procDwmGetWindowAttribute.Call(uintptr(h), dwmwaNCRenderingEnabled, uintptr(unsafe.Pointer(&enabled)), 4); hr != 0 || enabled == 0 {
		return false
	}
	const rgnError = 0
	rgn, _, _ := procCreateRectRgn.Call(0, 0, 0, 0)
	defer procDeleteObject.Call(rgn)
	kind, _, _ := procGetWindowRgn.Call(uintptr(h), rgn)
	return kind == rgnError
}

// IsCloaked reports whether DWM hides the window, as it hides windows of
// other virtual desktops and suspended UWP apps.
func IsCloaked(h HWND) bool {
	var v uint32
	hr, _, _ := procDwmGetWindowAttribute.Call(uintptr(h), dwmwaCloaked, uintptr(unsafe.Pointer(&v)), 4)
	return hr == 0 && v != 0
}

// SetTransitionsDisabled turns DWM's show, hide and restore animations of
// a window off or back on.
func SetTransitionsDisabled(h HWND, disabled bool) {
	var v int32
	if disabled {
		v = 1
	}
	procDwmSetWindowAttribute.Call(uintptr(h), dwmwaTransitionsForceDisabled, uintptr(unsafe.Pointer(&v)), 4)
}

func Title(h HWND) string {
	n, _, _ := procGetWindowTextLengthW.Call(uintptr(h))
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func ClassName(h HWND) string {
	buf := make([]uint16, 256)
	n, _, _ := procGetClassNameW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), 256)
	return syscall.UTF16ToString(buf[:n])
}

// ProcessID returns the process and thread that own the window.
func ProcessID(h HWND) (pid, tid uint32) {
	r, _, _ := procGetWindowThreadProcessId.Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
	return pid, uint32(r)
}

// Root returns the top-level window that contains h.
func Root(h HWND) HWND {
	r, _, _ := procGetAncestor.Call(uintptr(h), gaRoot)
	return HWND(r)
}

func Owner(h HWND) HWND {
	r, _, _ := procGetWindow.Call(uintptr(h), gwOwner)
	return HWND(r)
}

func ExStyle(h HWND) uint32 {
	r, _, _ := procGetWindowLongPtrW.Call(uintptr(h), uintptr(int32ToUintptr(gwlExStyle)))
	return uint32(r)
}

func int32ToUintptr(v int32) uintptr { return uintptr(int64(v)) }

func Foreground() HWND {
	r, _, _ := procGetForegroundWindow.Call()
	return HWND(r)
}

var procGetShellWindow = user32.NewProc("GetShellWindow")

// ShellWindow is the shell's desktop window, the one clicking the
// wallpaper activates.
func ShellWindow() HWND {
	r, _, _ := procGetShellWindow.Call()
	return HWND(r)
}

// SetWindowPos wraps the Win32 call; insertAfter is a window or one of the
// Hwnd* constants.
func SetWindowPos(h, insertAfter HWND, x, y, w, ht int32, flags uint32) bool {
	return boolCall(procSetWindowPos, uintptr(h), uintptr(insertAfter),
		uintptr(int64(x)), uintptr(int64(y)), uintptr(int64(w)), uintptr(int64(ht)), uintptr(flags))
}

// moveAsk is how long Move waits for an app to answer before it sends the
// move off instead: far above what a working app takes, short enough that
// the main thread does not stall on one that has stopped.
const moveAsk = 100 * time.Millisecond

// Move takes a window of another app to x, y, keeping its size and place in
// the z-order, without activating it. It waits for the app to take the
// move, so that the caller finds the window there right after, unless the
// app does not answer within moveAsk: then the move is sent off without
// waiting, as a move into a hung app's window would hold the caller until
// the app answers again.
//
// The probe bounds what a stopped app can hold the caller for, not what a
// working one can: an app that answers the probe and then turns busy makes
// the move itself wait, unbounded, in its message loop. Windows offers no
// move with a timeout; the callers that read the window right after need
// the move taken, so they wait, and the main-thread watchdog notes a
// stall longer than five seconds.
func Move(h HWND, x, y int32) bool {
	flags := uint32(SwpNoSize | SwpNoZOrder | SwpNoActivate)
	if !Responsive(h, moveAsk) {
		flags |= SwpAsyncWindowPos
	}
	return SetWindowPos(h, 0, x, y, 0, 0, flags)
}

// MoveAsync is Move without waiting for the app at all, for a caller that
// does not look at the window right after.
func MoveAsync(h HWND, x, y int32) bool {
	return SetWindowPos(h, 0, x, y, 0, 0, SwpNoSize|SwpNoZOrder|SwpNoActivate|SwpAsyncWindowPos)
}

func ShowNoActivate(h HWND) { procShowWindowAsync.Call(uintptr(h), swShowNoActivate) }
func Hide(h HWND)           { procShowWindow.Call(uintptr(h), swHide) }
func Minimize(h HWND)       { procShowWindowAsync.Call(uintptr(h), swMinimize) }

// Redraw asks a window to repaint everything, frame and children included,
// without erasing what it shows first.
func Redraw(h HWND) {
	const rdwInvalidate, rdwNoErase, rdwAllChildren, rdwFrame = 0x1, 0x20, 0x80, 0x400
	procRedrawWindow.Call(uintptr(h), 0, 0, rdwInvalidate|rdwNoErase|rdwAllChildren|rdwFrame)
}

// PaintNow has a window of this thread paint at once, if it asked to be
// painted, rather than when the message loop gets to it.
func PaintNow(h HWND) { procUpdateWindow.Call(uintptr(h)) }

// Close asks a window to close, as its close button does.
func Close(h HWND) {
	const wmClose = 0x0010
	procPostMessageW.Call(uintptr(h), wmClose, 0, 0)
}

type windowPlacement struct {
	Length         uint32
	Flags          uint32
	ShowCmd        uint32
	MinPosition    Point
	MaxPosition    Point
	NormalPosition Rect
	// The SDK's rcDevice exists only under _MAC: with it the length is 60,
	// which SetWindowPlacement rejects (GetWindowPlacement does not check).
}

// RestoredRect returns where a minimized window goes back to, in screen
// coordinates, and whether it returns maximized.
func RestoredRect(h HWND) (r Rect, maximized bool, ok bool) {
	wp := windowPlacement{Length: uint32(unsafe.Sizeof(windowPlacement{}))}
	if !boolCall(procGetWindowPlacement, uintptr(h), uintptr(unsafe.Pointer(&wp))) {
		return Rect{}, false, false
	}
	const restoreToMaximized = 0x2
	if wp.Flags&restoreToMaximized != 0 {
		return monitorInfo(MonitorFromRect(wp.NormalPosition)).Work, true, true
	}
	return wp.normal(h), false, true
}

// NormalRect is where a window goes, on the screen, once it is neither
// minimized, maximized nor snapped: for a window that is none of them, where
// it is.
func NormalRect(h HWND) (Rect, bool) {
	wp := windowPlacement{Length: uint32(unsafe.Sizeof(windowPlacement{}))}
	if !boolCall(procGetWindowPlacement, uintptr(h), uintptr(unsafe.Pointer(&wp))) {
		return Rect{}, false
	}
	return wp.normal(h), true
}

// normal is the normal position of the placement of window h, on the screen.
func (wp windowPlacement) normal(h HWND) Rect {
	n := wp.NormalPosition
	// Placement is in workspace coordinates unless the window is a tool window.
	if ExStyle(h)&WsExToolWindow != 0 {
		return n
	}
	mi := monitorInfo(MonitorFromRect(n))
	return n.Offset(mi.Work.Left-mi.Monitor.Left, mi.Work.Top-mi.Monitor.Top)
}

// MoveRestored changes where a minimized window goes back to, p in screen
// coordinates, leaving it minimized and inactive. Moving a minimized window
// only moves its icon, so it would come back where it was.
func MoveRestored(h HWND, p Point) bool {
	wp := windowPlacement{Length: uint32(unsafe.Sizeof(windowPlacement{}))}
	if IsHung(h) || !boolCall(procGetWindowPlacement, uintptr(h), uintptr(unsafe.Pointer(&wp))) {
		return false
	}
	n := wp.NormalPosition
	at := n.Offset(p.X-n.Left, p.Y-n.Top)
	// Placement is in workspace coordinates unless the window is a tool window.
	if ExStyle(h)&WsExToolWindow == 0 {
		mi := monitorInfo(MonitorFromRect(at))
		at = at.Offset(mi.Monitor.Left-mi.Work.Left, mi.Monitor.Top-mi.Work.Top)
	}
	wp.NormalPosition = at
	if wp.ShowCmd == swShowMinimized {
		wp.ShowCmd = swShowMinNoActive
	}
	return boolCall(procSetWindowPlacement, uintptr(h), uintptr(unsafe.Pointer(&wp)))
}

type windowInfo struct {
	Size           uint32
	Window         Rect
	Client         Rect
	Style          uint32
	ExStyle        uint32
	WindowStatus   uint32
	BorderX        uint32
	BorderY        uint32
	WindowType     uint16
	CreatorVersion uint16
}

// HasActiveFrame reports whether the window draws its frame as active.
func HasActiveFrame(h HWND) bool {
	wi := windowInfo{Size: uint32(unsafe.Sizeof(windowInfo{}))}
	return boolCall(procGetWindowInfo, uintptr(h), uintptr(unsafe.Pointer(&wi))) && wi.WindowStatus&wsActiveCaption != 0
}

// WindowFromPoint returns the top-level window under a screen point.
func WindowFromPoint(p Point) HWND {
	r, _, _ := procWindowFromPoint.Call(uintptr(*(*uint64)(unsafe.Pointer(&p))))
	if r == 0 {
		return 0
	}
	return Root(HWND(r))
}

// DpiForWindow returns the window's DPI, 96 at 100%.
func DpiForWindow(h HWND) uint32 {
	r, _, _ := procGetDpiForWindow.Call(uintptr(h))
	if r == 0 {
		return 96
	}
	return uint32(r)
}

var procSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")

// SetLayered makes a window layered and fully opaque, which leaves what it
// draws as it was and lets WS_EX_TRANSPARENT pass clicks through it.
func SetLayered(h HWND) {
	SetExStyleBits(h, WsExLayered, 0)
	const lwaAlpha = 0x2
	procSetLayeredWindowAttributes.Call(uintptr(h), 0, 255, lwaAlpha)
}

// SetExStyleBits adds and removes extended styles without touching the frame.
func SetExStyleBits(h HWND, add, remove uint32) {
	ex := (ExStyle(h) | add) &^ remove
	procSetWindowLongPtrW.Call(uintptr(h), uintptr(int32ToUintptr(gwlExStyle)), uintptr(ex))
}
