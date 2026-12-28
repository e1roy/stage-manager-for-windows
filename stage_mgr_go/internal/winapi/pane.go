//go:build windows

package winapi

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
)

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}

const paneClass = "StageManagerPane"

var registerPane = sync.OnceValue(func() bool {
	name, _ := syscall.UTF16PtrFromString(paneClass)
	inst, _, _ := procGetModuleHandleW.Call(0)
	// It has nothing to say to any message: Windows' own procedure is its.
	c := wndClassEx{WndProc: procDefWindowProcW.Addr(), Instance: inst, ClassName: name}
	c.Size = uint32(unsafe.Sizeof(c))
	atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&c)))
	return atom != 0
})

// NewPane creates a hidden top-level window that draws nothing, lets every
// click through and never takes the focus: a place on the screen for DWM to
// show thumbnails in. Without a redirection bitmap or a swap chain it takes
// no memory for its pixels, however large. It belongs to the calling
// thread, which has to run a message loop. 0 if it cannot be made.
func NewPane() HWND {
	if !registerPane() {
		return 0
	}
	name, _ := syscall.UTF16PtrFromString(paneClass)
	inst, _, _ := procGetModuleHandleW.Call(0)
	const (
		wsPopup               = 0x80000000
		wsExNoRedirectionBits = 0x00200000
	)
	h, _, _ := procCreateWindowExW.Call(
		WsExLayered|WsExTransparent|WsExToolWindow|WsExNoActivate|WsExTopmost|wsExNoRedirectionBits,
		uintptr(unsafe.Pointer(name)), 0, wsPopup, 0, 0, 0, 0, 0, 0, inst, 0)
	if h == 0 {
		return 0
	}
	// A layered window shows nothing, thumbnails included, until told how
	// opaque it is.
	SetLayered(HWND(h))
	return HWND(h)
}

// DestroyPane destroys a window NewPane made, on the thread that made it.
func DestroyPane(h HWND) {
	if h != 0 {
		procDestroyWindow.Call(uintptr(h))
	}
}
