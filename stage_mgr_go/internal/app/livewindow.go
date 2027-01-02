package app

import (
	"math"
	"slices"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

// liveWindow is a window in flight as DWM shows it, the way Alt+Tab does
// (settings.LiveFlights): sharp at any size, whatever still there is of it.
// DWM only draws it flat and upright, so near its card, where it is turned,
// its still flies, and it is upright by the time the live picture comes in
// (liveSpan).
//
// DWM draws it on the layer's under window (layer.uhwnd) rather than on the
// layer itself, where it would cover all the layer draws: the stills of the
// windows in front of it, their shadows, and the icons of the cards. What the
// layer draws of the windows behind it leaves its place out instead
// (layer.uncovered). Of several on one window, DWM draws the one registered last
// on top, as measured on Windows 11, so they are registered back to front.
//
// It takes one thumbnail a window. Slices of it would show it turned, but
// DWM pays for every thumbnail that changes its size in a frame, and a few
// dozen cost frames.
type liveWindow struct {
	t      winapi.Thumbnail
	src    winapi.Rect // the window's visible frame, in its own coordinates
	border int32       // how thick the line around it is, in pixels
}

// registerThumb and dropThumb are DWM's own, for tests to stand in for.
var (
	registerThumb = winapi.RegisterThumbnail
	dropThumb     = winapi.Thumbnail.Unregister
)

// liveSpan is how tall, in pixels, a window in flight is where its live
// picture takes over from its still: up to card it is turned as its card is,
// at from it is upright and the live picture begins to come in, and from full
// on that is all there is. The zero one is of a window that flies as its
// still, turned all the way as its card is.
//
// It goes with a flight taken over in mid-air (aloft), live or not: with
// another, the window would snap to another turn.
type liveSpan struct{ card, from, full float64 }

// stillStretch is how far a still may be blown up, for the few frames it is,
// with the window on the move.
const stillStretch = 1.4

// liveSpanOf is the span of a window card pixels tall in its card and stage
// pixels on the stage: none if its still is as sharp as the window all the
// way, or if it hardly grows.
//
// A still is taken at least plainStillHeight tall, or as tall as the window,
// so it need not go sooner. It goes a little later for a tall window, which
// grows past that in a few frames and would snap upright rather than turn,
// but not so late that its still shows as a blur (stillStretch).
func liveSpanOf(card, stage float64) liveSpan {
	from := min(max(plainStillHeight, card*1.5, min(stage*0.4, plainStillHeight*stillStretch)), stage*0.7)
	if stage <= plainStillHeight || card <= 0 || card >= from {
		return liveSpan{}
	}
	return liveSpan{card: card, from: from, full: min(from*1.25, stage*0.9)}
}

// share is how much of a window h pixels tall its live picture is, 0 to 1.
func (s liveSpan) share(h float64) float32 {
	if s == (liveSpan{}) {
		return 0
	}
	return float32(min(max((h-s.from)/(s.full-s.from), 0), 1))
}

// turn is how much of its turn a window h pixels tall keeps, 1 in its card
// and 0 once the live picture comes in.
func (s liveSpan) turn(h float64) float32 {
	if s == (liveSpan{}) {
		return 1
	}
	p := float32(min(max((h-s.card)/(s.from-s.card), 0), 1))
	return 1 - p*p*(3-2*p)
}

// newLiveWindow has DWM show window h on window dest, hidden until show. It
// is nil if DWM has no picture of it, as of a minimized one.
func newLiveWindow(dest, h winapi.HWND, border float64) *liveWindow {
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
	t, ok := registerThumb(dest, h)
	if !ok {
		debugf("flights: no live picture of %x", h)
		return nil
	}
	return &liveWindow{t: t, src: frame.Offset(-win.Left, -win.Top), border: int32(border)}
}

// show draws the window at at, in screen pixels, on a window at origin, with
// the line around it or without (place).
func (w *liveWindow) show(origin winapi.Rect, at pose, opacity float32, line bool) {
	if w == nil || w.t == 0 {
		return
	}
	dest, src := w.place(origin, at, line)
	w.t.Show(dest, src, float64(opacity))
}

// place is where on a window at origin the window goes, at at, and what of
// it. DWM's picture has the line around the window in it, see-through as on
// the desktop. Without line that is left out: over the real window, whose own
// shows there, the two would add up to a darker one.
func (w *liveWindow) place(origin winapi.Rect, at pose, line bool) (dest, src winapi.Rect) {
	dest, src = rectOf(at).Offset(-origin.Left, -origin.Top), w.src
	if !line {
		dest, src = dest.Inset(w.border), src.Inset(w.border)
	}
	return dest, src
}

func (w *liveWindow) release() {
	if w == nil || w.t == 0 {
		return
	}
	dropThumb(w.t)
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

// enliven has DWM show what it is to of the flights of list, on the layer's
// under window: the shadows apps draw themselves, and, with live, the windows
// still reports a still of. One window after the other, from the back: DWM
// draws what is registered later over what was before.
func (l *layer) enliven(list []flight, live bool, still func(winapi.HWND) bool) {
	for i := range list {
		fl := &list[i]
		// Without a shadow from DWM, a window may have one its app draws.
		if !fl.casts && fl.app == nil {
			fl.own = newOwnShadow(l.uhwnd, fl.hwnd)
		}
		// Not a window whose icon flies.
		if !live || fl.span == (liveSpan{}) || !still(fl.hwnd) {
			continue
		}
		if fl.live = newLiveWindow(l.uhwnd, fl.hwnd, fl.border); fl.live != nil && fl.turned {
			at, _, under, _ := fl.shown(fl.from, fl.fromOp)
			fl.live.show(l.rect, at, under, true)
		}
	}
}

// shown is f at at, op opaque, as it is drawn: how it is turned there, and how
// opaque its still and, under that, its live picture are, which make op
// between them. live is how much of it is live, 0 to 1.
func (f *flight) shown(at pose, op float32) (drawn pose, still, under, live float32) {
	at.tilt *= f.span.turn(at.h)
	if f.live == nil {
		return at, op, 0, 0
	}
	live = f.span.share(at.h)
	still = op * (1 - live)
	if still < 1 {
		under = op * live / (1 - still)
	}
	return at, still, under, live
}

// outside is what of area none of holes takes, in bands.
func outside(area ui.Rect, holes []ui.Rect) []ui.Rect {
	out := []ui.Rect{area}
	for _, h := range holes {
		var next []ui.Rect
		for _, r := range out {
			if overlap(r, h) {
				next = append(next, around(r, h)...)
			} else {
				next = append(next, r)
			}
		}
		out = next
	}
	return out
}

func overlap(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// inLayer is where r, in screen pixels, is on the layer, in its DIPs.
func (l *layer) inLayer(r winapi.Rect) ui.Rect {
	k := float32(l.scale)
	return ui.Rect{X: float32(r.Left-l.rect.Left) / k, Y: float32(r.Top-l.rect.Top) / k, W: float32(r.W()) / k, H: float32(r.H()) / k}
}

// cover is the place of a live window, in screen pixels, and how opaque it is;
// 0 for a flight that is not live.
type cover struct {
	at winapi.Rect
	op float32
}

// piece is a part of the layer, in its DIPs, and how much of what is drawn
// there shows.
type piece struct {
	at ui.Rect
	op float32
}

// uncovered splits the layer into the pieces to draw a flight at at in, or is
// nil if it can be drawn whole. front are the live windows in front of it.
// DWM draws those under the layer, so what the layer draws of the flight has
// to stay out of them; of one that fades, it shows through as much as that
// one is gone. Where two that fade lie over each other, it is left out.
func (l *layer) uncovered(at pose, front []cover) []piece {
	reach := rectOf(at).Inset(-int32(math.Ceil(cutReach * l.scale)))
	var holes []ui.Rect
	var ops []float32
	for _, c := range front {
		if c.op > 0 && c.at.Intersects(reach) {
			holes, ops = append(holes, l.inLayer(c.at)), append(ops, c.op)
		}
	}
	if len(holes) == 0 {
		return nil
	}
	var out []piece
	for _, r := range outside(l.inLayer(l.rect), holes) {
		out = append(out, piece{r, 1})
	}
	for i, h := range holes {
		if ops[i] >= 1 {
			continue
		}
		for _, r := range outside(h, slices.Delete(slices.Clone(holes), i, i+1)) {
			out = append(out, piece{r, 1 - ops[i]})
		}
	}
	return out
}
