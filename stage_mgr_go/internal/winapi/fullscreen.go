//go:build windows

package winapi

import "unsafe"

var procSHQueryUserNotificationState = shell32.NewProc("SHQueryUserNotificationState")

const (
	// wsCaption is a title bar: WS_BORDER and WS_DLGFRAME together.
	wsCaption = 0x00C00000

	// The states SHQueryUserNotificationState reports for a full-screen
	// app: a presentation or a full-screen window, and an exclusive
	// Direct3D game or video.
	QunsBusy                 = 2
	QunsRunningD3DFullScreen = 3
)

// NotificationState returns what the user is doing as the shell sees it,
// one of the Quns constants, or 0 when it cannot tell.
func NotificationState() int32 {
	var state int32
	if hr, _, _ := procSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&state))); hr != 0 {
		return 0
	}
	return state
}

// HasCaption reports whether a window has a title bar.
func HasCaption(h HWND) bool {
	r, _, _ := procGetWindowLongPtrW.Call(uintptr(h), uintptr(int32ToUintptr(gwlStyle)))
	return uint32(r)&wsCaption == wsCaption
}
