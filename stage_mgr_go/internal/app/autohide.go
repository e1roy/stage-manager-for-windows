package app

import (
	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

// updateAutoHide hides the floating strip of the display the foreground
// window is on, when that window is an exception or a full-screen app, and
// shows the strips again otherwise. A hidden strip takes no pointer.
func (a *App) updateAutoHide() {
	var hide *display
	fg := winapi.Foreground()
	if a.ready && fg != 0 && a.settings.Mode == settings.Floating && a.settings.AutoHideSidebar && a.hidesSidebar(fg) {
		hide = a.displayByHandle(winapi.MonitorFromWindow(fg))
	}
	for _, d := range a.displays {
		if on := d == hide; d.autoHidden != on {
			d.autoHidden = on
			debugf("auto-hide %s: %v (foreground %x)", d.mon.Device, on, fg)
			if d.strip != nil {
				d.strip.setAutoHidden(on)
			}
		}
	}
}

// hidesSidebar reports whether a window is an app in the Exceptions tab's
// companions list, or fills its display without a title bar or in a
// full-screen state the shell reports. Apps that only keep their windows
// together do not count: File Explorer is one, and is in front all day.
// The desktop fills its display too, and is left out.
func (a *App) hidesSidebar(h winapi.HWND) bool {
	if catalog.IsDesktop(h) {
		return false
	}
	pid, _ := winapi.ProcessID(h)
	if exe := winapi.ProcessPath(pid); exe != "" && a.settings.Companion(exe) {
		return true
	}
	full := winapi.MonitorInfo(winapi.MonitorFromWindow(h)).Monitor
	r := winapi.WindowRect(h)
	if r.Left > full.Left || r.Top > full.Top || r.Right < full.Right || r.Bottom < full.Bottom {
		return false
	}
	if state := winapi.NotificationState(); state == winapi.QunsBusy || state == winapi.QunsRunningD3DFullScreen {
		return true
	}
	return !winapi.HasCaption(h)
}
