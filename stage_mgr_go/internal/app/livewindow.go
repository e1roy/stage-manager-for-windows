package app

import "github.com/e1roy/stage_manager_for_windows/internal/winapi"

// liveWindow is a window in flight as DWM shows it, the way Alt+Tab does
// (settings.LiveFlights): at the size it is drawn, and with nothing captured
// beforehand. DWM only draws it flat and upright, so near its card, where it
// is turned, its still flies, which is as sharp while it is that small.
//
// It takes one thumbnail a window. Slices of it would show it turned, but
// DWM pays for every thumbnail that changes its size in a frame, and a few
// dozen cost frames.
type liveWindow struct {
	t   winapi.Thumbnail
	src winapi.Rect // the window's visible frame, in its own coordinates
}

// newLiveWindow has DWM show window h on window dest, hidden until show. It
// is nil if DWM has no picture of it, as of a minimized one.
func newLiveWindow(dest, h winapi.HWND) *liveWindow {
	if dest == 0 || winapi.IsIconic(h) {
		return nil
	}
	frame, win := winapi.FrameBounds(h), winapi.WindowRect(h)
	if frame.Empty() {
		frame = win
	}
	if frame.Empty() {
		return nil
	}
	t, ok := winapi.RegisterThumbnail(dest, h)
	if !ok {
		debugf("flights: no live picture of %x", h)
		return nil
	}
	return &liveWindow{t: t, src: frame.Offset(-win.Left, -win.Top)}
}

// show draws the window at at, in screen pixels, on a layer at origin.
func (w *liveWindow) show(origin winapi.Rect, at pose, opacity float64) {
	if w == nil {
		return
	}
	w.t.Show(rectOf(at).Offset(-origin.Left, -origin.Top), w.src, opacity)
}

func (w *liveWindow) release() {
	if w == nil || w.t == 0 {
		return
	}
	w.t.Unregister()
	w.t = 0
}

// takeLive takes the live windows off the flights of the layer, for the
// caller to release.
func (l *layer) takeLive() []*liveWindow {
	var out []*liveWindow
	for i := range l.list {
		if w := l.list[i].live; w != nil {
			out = append(out, w)
			l.list[i].live = nil
		}
	}
	return out
}

// liveShare is how much of a window h pixels tall in flight, on a display of
// scale, its live picture is, 0 to 1. It comes in over the still from where the
// still would have to be drawn larger than it was taken, and is all there
// before that shows.
func liveShare(h, scale float64) float32 {
	from := float64(cardStillHeight(scale))
	return float32(min(max((h-from)/(from*0.5), 0), 1))
}
