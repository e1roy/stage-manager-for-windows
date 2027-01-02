package app

import (
	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

// updateAutoHide keeps the floating strip out of the way on the display the
// foreground window is on, when that window is an exception over its cards or
// a full-screen app, and lets the strips come out again otherwise.
func (a *App) updateAutoHide() {
	if a.anyOverview() {
		// The overview is in front only for the moment: what it was opened
		// over still decides.
		return
	}
	var hide *display
	fg := winapi.Foreground()
	if a.ready && fg != 0 && a.settings.Mode == settings.Floating && a.settings.AutoHideSidebar && a.hidesSidebar(fg) {
		hide = a.displayByHandle(winapi.MonitorFromWindow(fg))
	}
	for _, d := range a.displays {
		on := d == hide
		if d.autoHidden == on {
			continue
		}
		d.autoHidden = on
		debugf("auto-hide %s: %v (foreground %x)", d.mon.Device, on, fg)
		if on && d.strip != nil {
			// It slides out, and its poll hides the window after: hidden
			// mid-slide, it would come back in at once.
			d.strip.setShown(false)
		}
	}
}

// windowAt is Windows' own, for tests to stand in for.
var windowAt = winapi.WindowFromPoint

// keptAway reports whether the window that shows where strip s comes out
// would have auto-hide keep it away, were the user in it.
func (a *App) keptAway(s *strip) bool {
	if !a.settings.AutoHideSidebar {
		return false
	}
	r := s.cardBand()
	if r.Empty() {
		r = s.rect
	}
	h := windowAt(winapi.Point{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2})
	return h != 0 && a.hidesSidebar(h)
}

// hidesSidebar reports whether a window is an exception's over the cards of
// its display's strip, or a full-screen app's. An exception beside the cards
// is in nobody's way, and hiding them for it would leave no way to the strip
// for as long as the user is in it. Apps that only keep their windows
// together do not count: File Explorer is one, and is in front all day.
func (a *App) hidesSidebar(h winapi.HWND) bool {
	if fullScreen(h) {
		return true
	}
	d := a.displayByHandle(winapi.MonitorFromWindow(h))
	return d != nil && d.strip != nil && d.strip.under(winapi.FrameBounds(h)) && !catalog.IsShell(h) && a.exempt(h)
}

// fullScreen reports whether a window is a full-screen app's: it fills its
// display, and has no title bar or the shell reports an app in full screen.
// The shell does not say on which display, so its word alone is not enough.
// Its own windows, the wallpaper and Task View among them, fill the display
// too, and are left out.
func fullScreen(h winapi.HWND) bool {
	if h == 0 || catalog.IsShell(h) {
		return false
	}
	if !fills(winapi.WindowRect(h), winapi.MonitorInfo(winapi.MonitorFromWindow(h)).Monitor, winapi.IsZoomed(h)) {
		return false
	}
	if !winapi.HasCaption(h) {
		return true
	}
	state := winapi.NotificationState()
	return state == winapi.QunsBusy || state == winapi.QunsRunningD3DFullScreen
}

// fills reports whether a window at r fills the display at full as one in
// full screen does. Where no taskbar shows, a maximized window covers the
// display too, but its resize borders hang over the edges.
func fills(r, full winapi.Rect, zoomed bool) bool {
	if zoomed {
		return r == full
	}
	return r.Left <= full.Left && r.Top <= full.Top && r.Right >= full.Right && r.Bottom >= full.Bottom
}
