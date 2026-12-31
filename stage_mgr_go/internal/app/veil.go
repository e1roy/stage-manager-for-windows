package app

import (
	"slices"
	"sync"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A flight and the real window it stands in for each cast a shadow, and they
// cannot be swapped in one frame of the desktop: what the layer draws shows
// zero to two frames later than a window moves. Both shadows, or neither,
// flash up for the frames between. Nor are they alike: DWM's is far darker
// around a dark window than around a light one.
//
// So the swap is made out of sight. A veil is a picture of the screen around
// the window, put over that very place: nothing changes as it shows. Under it
// the real window comes or goes, whichever frame that is, and then the veil
// fades, from the one shadow to the other.
const (
	// veilShown is how long a veil drawn takes to be on the screen for sure.
	veilShown = 25 * time.Millisecond
	// veilIn is how long the veil fades over a window that landed, and
	// veilOut around the place one took off from: shorter, as the window is
	// on its way and its old shadow must not stay behind.
	veilIn  = 120 * time.Millisecond
	veilOut = 60 * time.Millisecond
	// veilWait is how long a veil waits for the windows to come home under it.
	veilWait = 300 * time.Millisecond
	// veilReach is how far around a window it goes, in DIPs: past there its
	// shadow is too faint to see come and go.
	veilReach = 100
	// veilMost is the most pixels it may have: past that, taking and showing
	// it would cost the animation frames.
	veilMost = 14_000_000
)

// veil is a picture of parts of the screen, shown under the flights.
type veil struct {
	bands []veilBand
	span  time.Duration
	// fades is when it begins to fade, zero until then.
	fades time.Time
}

type veilBand struct {
	at  winapi.Rect // in screen pixels
	bmp *ui.Bitmap
}

// opacity is how opaque v is at now; a nil one is not there.
func (v *veil) opacity(now time.Time) float32 {
	switch {
	case v == nil:
		return 0
	case v.fades.IsZero():
		return 1
	}
	p := min(max(float32(now.Sub(v.fades))/float32(v.span), 0), 1)
	return 1 - p*p*(3-2*p)
}

// veilBands are the parts of the screen a veil around windows at rects takes:
// for each, above, below, left and right of what lies within its corners,
// within area.
func veilBands(area winapi.Rect, rects []winapi.Rect, scale float64) []winapi.Rect {
	var out []winapi.Rect
	for _, r := range rects {
		o := r.Inset(-int32(veilReach * scale))
		// Under the rounded corners and the line around the window too.
		in := r.Inset(int32((windowRadius + 2) * scale))
		for _, b := range []winapi.Rect{
			{Left: o.Left, Top: o.Top, Right: o.Right, Bottom: in.Top},
			{Left: o.Left, Top: in.Bottom, Right: o.Right, Bottom: o.Bottom},
			{Left: o.Left, Top: in.Top, Right: in.Left, Bottom: in.Bottom},
			{Left: in.Right, Top: in.Top, Right: o.Right, Bottom: in.Bottom},
		} {
			b = winapi.Rect{Left: max(b.Left, area.Left), Top: max(b.Top, area.Top), Right: min(b.Right, area.Right), Bottom: min(b.Bottom, area.Bottom)}
			if !b.Empty() {
				out = append(out, b)
			}
		}
	}
	return out
}

// takeVeil takes a veil around windows at rects off the screen, and hands it
// to fn on the main thread, nil if it cannot be had.
func takeVeil(area winapi.Rect, rects []winapi.Rect, scale float64, span time.Duration, fn func(*veil)) {
	bands := veilBands(area, rects, scale)
	px := 0
	for _, b := range bands {
		px += int(b.W()) * int(b.H())
	}
	if len(bands) == 0 || px > veilMost {
		fn(nil)
		return
	}
	t0 := time.Now()
	v := &veil{span: span, bands: make([]veilBand, len(bands))}
	go func() {
		var wg sync.WaitGroup
		for i, b := range bands {
			wg.Go(func() {
				if img := winapi.CaptureScreen(b); img != nil {
					v.bands[i] = veilBand{b, ui.NewBitmap(img)}
				}
			})
		}
		wg.Wait()
		mygo.RunOnMain(timed(func() {
			for _, b := range v.bands {
				if b.bmp == nil {
					fn(nil)
					return
				}
			}
			debugf("veil: %.1f MP taken in %v", float64(px)/1e6, time.Since(t0).Round(100*time.Microsecond))
			fn(v)
		}))
	}()
}

// early is a veil taken for a switch before its flights are ready to go.
type early struct {
	rects []winapi.Rect
	v     *veil
	done  bool
	fn    func(*veil) // who waits for it, once someone does
}

// foresee takes the veil the windows ws are to leave display d under now,
// while their stills are taken, so that the flights need not wait for it.
func (f *flights) foresee(d *display, ws []catalog.Window) {
	delete(f.early, d.mon.Device)
	if len(ws) == 0 {
		return
	}
	e := &early{}
	for _, w := range ws {
		e.rects = append(e.rects, w.Frame)
	}
	f.early[d.mon.Device] = e
	takeVeil(d.mon.Monitor, e.rects, d.mon.Scale(), veilOut, func(v *veil) {
		e.v, e.done = v, true
		if e.fn != nil {
			e.fn(v)
		}
	})
}

// leavingVeil hands fn the veil for the windows at rects to leave display d
// under: the one foreseen, if it was taken for them, else a new one.
func (f *flights) leavingVeil(d *display, rects []winapi.Rect, fn func(*veil)) {
	e := f.early[d.mon.Device]
	delete(f.early, d.mon.Device)
	same := e != nil && len(e.rects) == len(rects)
	for _, r := range rects {
		same = same && slices.Contains(e.rects, r)
	}
	switch {
	case !same:
		takeVeil(d.mon.Monitor, rects, d.mon.Scale(), veilOut, fn)
	case e.done:
		fn(e.v)
	default:
		e.fn = fn
	}
}

// drawVeil shows the layer's veil, under the flights.
func (l *layer) drawVeil(now time.Time) {
	op := l.veil.opacity(now)
	if op <= 0 {
		l.veil = nil
		return
	}
	for _, b := range l.veil.bands {
		ui.Image(b.bmp).Fit(ui.FillBox).Style(pos(
			float32(float64(b.at.Left-l.rect.Left)/l.scale), float32(float64(b.at.Top-l.rect.Top)/l.scale),
			float32(float64(b.at.W())/l.scale), float32(float64(b.at.H())/l.scale)), style.Opacity(op))
	}
	if !l.veil.fades.IsZero() {
		l.v.redraw()
	}
}

// lift lets the layer's veil v fade, if it still shows it.
func (l *layer) lift(v *veil) {
	if v != nil && l.veil == v && v.fades.IsZero() {
		v.fades = time.Now()
		l.v.redraw()
	}
}

// liftOnceHome lets v fade once the real windows the flights of list land as
// show where they land, or after veilWait.
func (l *layer) liftOnceHome(v *veil, list []flight) {
	at := map[winapi.HWND]winapi.Rect{}
	for i := range list {
		if fl := &list[i]; fl.lands {
			at[fl.hwnd] = rectOf(fl.to)
		}
	}
	go func() {
		for end := time.Now().Add(veilWait); len(at) > 0 && time.Now().Before(end); time.Sleep(4 * time.Millisecond) {
			for h, r := range at {
				// What DWM drew last, not only where the window was put.
				if winapi.FrameBounds(h) == r || !winapi.IsWindow(h) {
					delete(at, h)
				}
			}
		}
		time.Sleep(veilShown)
		mygo.RunOnMain(func() { l.lift(v) })
	}()
}

// faint is the shadow k times as strong.
func (sh shade) faint(k float32) shade {
	sh.ambient, sh.key, sh.rim = sh.ambient*k, sh.key*k, sh.rim*k
	return sh
}
