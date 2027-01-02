package app

import (
	"image"
	"math"
	"slices"
	"sync"
	"sync/atomic"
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
	// veilSoft is how far, in DIPs, a veil fades in beside the cards it leaves
	// out, whose column would show as an edge in it otherwise.
	veilSoft = 8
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

// punch clears what of img, a picture of the screen at band, is within the
// windows of around or over the cards at cards, and reports whether anything
// is left to show.
//
// A veil is for the shadows around windows. Of the windows themselves it
// would leave a frame standing where one took off from, as the flight shrinks
// away from over it; and over the cards it would hold them still as they
// make room.
func punch(img *image.RGBA, band winapi.Rect, around []winapi.Ring, cards winapi.Rect, scale float64) bool {
	// row is the pixels of img from x0 to x1 on the screen, at height y.
	row := func(y, x0, x1 int32) []uint8 {
		x0, x1 = max(x0, band.Left), min(x1, band.Right)
		if x0 >= x1 {
			return nil
		}
		o := int(y-band.Top) * img.Stride
		return img.Pix[o+int(x0-band.Left)*4 : o+int(x1-band.Left)*4]
	}
	for _, r := range around {
		in, radius := r.Inner, float64(r.Radius)
		// Half a pixel more, for those the rounded corners only cover in part.
		reach := radius + 0.5
		for y := max(in.Top, band.Top); y < min(in.Bottom, band.Bottom); y++ {
			mid := float64(y) + 0.5
			dx := int32(0)
			if dy := max(float64(in.Top)+radius-mid, mid-float64(in.Bottom)+radius); dy > 0 {
				dx = max(int32(math.Ceil(radius-math.Sqrt(max(reach*reach-dy*dy, 0))-0.5)), 0)
			}
			clear(row(y, in.Left+dx, in.Right-dx))
		}
	}
	if !cards.Empty() {
		soft := int32(math.Round(veilSoft * scale))
		for y := max(cards.Top, band.Top); y < min(cards.Bottom, band.Bottom); y++ {
			clear(row(y, cards.Left, cards.Right))
			for i := range soft {
				for _, x := range [2]int32{cards.Left - 1 - i, cards.Right + i} {
					px := row(y, x, x+1)
					for c := range px {
						px[c] = uint8(int32(px[c]) * (i + 1) / (soft + 1))
					}
				}
			}
		}
	}
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			return true
		}
	}
	return false
}

// takeVeil takes a veil around the windows of around off the screen, clear of
// the cards at cards, and hands it to fn on the main thread, nil if it cannot
// be had.
func takeVeil(area winapi.Rect, around []winapi.Ring, cards winapi.Rect, scale float64, span time.Duration, fn func(*veil)) {
	rects := make([]winapi.Rect, len(around))
	for i, r := range around {
		rects[i] = r.Inner
	}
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
		var failed atomic.Bool
		for i, b := range bands {
			wg.Go(func() {
				img := winapi.CaptureScreen(b)
				if img == nil {
					failed.Store(true)
				} else if punch(img, b, around, cards, scale) {
					v.bands[i] = veilBand{b, ui.NewBitmap(img)}
				}
			})
		}
		wg.Wait()
		mygo.RunOnMain(timed(func() {
			if failed.Load() {
				fn(nil)
				return
			}
			// All of a maximized window's may be within it: a veil of none
			// still times the swap.
			v.bands = slices.DeleteFunc(v.bands, func(b veilBand) bool { return b.bmp == nil })
			debugf("veil: %.1f MP taken in %v", float64(px)/1e6, time.Since(t0).Round(100*time.Microsecond))
			fn(v)
		}))
	}()
}

// early is a veil taken for a switch before its flights are ready to go.
type early struct {
	around []winapi.Ring
	v      *veil
	done   bool
	fn     func(*veil) // who waits for it, once someone does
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
		e.around = append(e.around, leavingRing(poseOf(w.Frame), squareness(w.HWND), d.mon.Scale()))
	}
	f.early[d.mon.Device] = e
	takeVeil(d.mon.Monitor, e.around, d.cardColumn(), d.mon.Scale(), veilOut, func(v *veil) {
		e.v, e.done = v, true
		if e.fn != nil {
			e.fn(v)
		}
	})
}

// leavingRing is what the veil goes around for a window at at to leave under:
// all of it goes, the line around it too.
func leavingRing(at pose, square float32, scale float64) winapi.Ring {
	return ringOf(at, 0, true, square, scale)
}

// leavingVeil hands fn the veil for the windows within around to leave
// display d under: the one foreseen, if it was taken for them, else a new one.
func (f *flights) leavingVeil(d *display, around []winapi.Ring, fn func(*veil)) {
	e := f.early[d.mon.Device]
	delete(f.early, d.mon.Device)
	same := e != nil && len(e.around) == len(around)
	for _, r := range around {
		same = same && slices.Contains(e.around, r)
	}
	switch {
	case !same:
		takeVeil(d.mon.Monitor, around, d.cardColumn(), d.mon.Scale(), veilOut, fn)
	case e.done:
		fn(e.v)
	default:
		e.fn = fn
	}
}

// fadeVeil takes the layer's veil away once it faded, and has it drawn again
// while it does.
func (l *layer) fadeVeil(now time.Time) {
	switch {
	case l.veil == nil:
	case l.veil.opacity(now) <= 0:
		l.veil = nil
	case !l.veil.fades.IsZero():
		l.v.redraw()
	}
}

// drawVeil shows the layer's veil, if it has one, under the flights and out
// of lives, the live windows, which DWM draws under the layer.
func (l *layer) drawVeil(now time.Time, lives []cover) {
	op := l.veil.opacity(now)
	if op <= 0 {
		return
	}
	var holes []ui.Rect
	for _, c := range lives {
		if c.op > 0 {
			holes = append(holes, l.inLayer(c.at))
		}
	}
	for _, b := range l.veil.bands {
		at := l.inLayer(b.at)
		parts := outside(at, holes)
		if len(parts) == 1 && parts[0] == at {
			ui.Image(b.bmp).Fit(ui.FillBox).Style(posRect(at), style.Opacity(op))
			continue
		}
		for _, p := range parts {
			ui.Box().Style(posRect(p), style.Overflow(style.Clip)).Children(func() {
				ui.Image(b.bmp).Fit(ui.FillBox).Style(pos(at.X-p.X, at.Y-p.Y, at.W, at.H), style.Opacity(op))
			})
		}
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
