package app

import (
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo"
)

// A window over a whole display keeps the buffers it was drawn in while it
// is hidden: two of 57 MB on a 5K display, of the GPU's memory or, where
// the GPU has none of its own, of the system's. MyGo lets go of a hidden
// window's textures but not of those, and a hidden window draws no frame
// that would make them anew. So one left hidden for idleAfter comes out for
// a moment as a speck that shows nothing, draws two frames of that size, and
// goes again. The next time it shows it takes its buffers back, in some
// 10 ms, before its animation begins.

const (
	// idleAfter is how long a window stays hidden with its buffers: they
	// are at hand while the user goes from app to app.
	idleAfter = 45 * time.Second
	// idleSettle is how long after its first frame the speck draws another.
	// MyGo takes a window that changes size for one being dragged by its
	// edge: it draws a smaller frame in the buffers it has, and only fits
	// them to the window with a frame half a second or more later.
	idleSettle = 700 * time.Millisecond
	// idleFrame is how long the speck stays out for that frame.
	idleFrame = 150 * time.Millisecond
	// idleSize is the speck's size, in pixels.
	idleSize = 8
)

// idleWindow gives back the buffers of a window that is hidden most of the
// time. Main thread.
type idleWindow struct {
	name string // for the debug log
	win  *mygo.Window
	hwnd winapi.HWND
	v    *surface
	// hidden reports whether nothing has a use for the window.
	hidden func() bool
	timer  *time.Timer
}

// hid tells that the window was hidden.
func (i *idleWindow) hid() {
	i.stop()
	i.timer = after(idleAfter, i.shrink)
}

// stop tells that the window is about to show, or to go for good.
func (i *idleWindow) stop() {
	if i != nil && i.timer != nil {
		i.timer.Stop()
		i.timer = nil
	}
}

func (i *idleWindow) shrink() {
	// Asked again by each step: the timer may have fired just as the
	// window came to use.
	if i.timer == nil || !i.hidden() {
		return
	}
	const flags = winapi.SwpNoActivate | winapi.SwpNoMove | winapi.SwpNoZOrder
	winapi.SetWindowPos(i.hwnd, 0, 0, 0, idleSize, idleSize, flags)
	i.win.ShowInactive()
	i.v.redraw()
	i.timer = after(idleSettle, func() {
		if i.timer == nil || !i.hidden() {
			return
		}
		i.v.redraw()
		i.timer = after(idleFrame, func() {
			if i.timer == nil || !i.hidden() {
				return
			}
			i.timer = nil
			i.win.Hide()
			debugf("%s: idle, its buffers given back", i.name)
		})
	})
}
