package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// surface is the content of one of the app's custom-drawn windows (the
// strip, the corner button, the overview, the flight layer). The app's
// state lives in plain fields, changed from WinEvents, the poll and the
// switch's timers on the main thread, and these windows show a lot of it
// at once, so they are not bound to it property by property: each is cut
// into regions, every one drawn anew from that state when asked to
// (redrawRegion), at most once a frame, and all of them, after the
// window's layout (prepare), when anything may have changed (redraw).
// What moves frame after frame without changing what is drawn, as a card
// sliding to its place or growing under the pointer, is better moved by
// MyGo's animated values bound to an element's pose (ui.LivePose), which
// draw nothing anew; the strip's cards do so.
//
// What 1.0 makes anew loses what it held: a press on an element made
// again before its release would never click. So the pointer is taken by
// one element made once, the root, and handed to the targets the regions
// registered (target), by where they show; what is drawn ignores the
// pointer. Values animated by key across drawings (to) are kept here too.
type surface struct {
	// all redraws every region, after prepare; laid tells what reads the
	// layout (laidOut) that prepare ran.
	all, laid *ui.Signal[uint64]
	// cursor is bumped as the target under the pointer, or the one held,
	// changes, for the root's cursor to follow.
	cursor *ui.Signal[uint64]
	// dirty asks for all, relayout for prepare alone, and pointed for
	// cursor, in the next frame: signals are set there, never while a
	// region draws.
	dirty, relayout, pointed bool
	loop                     *ui.FrameLoop
	prepare                  func() bool
	// regions are those made, by key, and layers the keys of those that
	// take the pointer, bottom first; mainKey alone when none are given.
	regions map[any]*region
	layers  []any
	// cur is the region drawing, nil between drawings.
	cur *region
	// mounting tells that the window is being made: what shows in it was
	// there all along, and enters from nowhere.
	mounting bool
	// now is the time of the drawing under way: the frame's, which a
	// Tester's clock gives in tests. reduce tells that the desktop asks for
	// less motion, as the drawing found it.
	now    time.Time
	reduce bool

	tweens map[any]*tween
	gen    uint64

	// at is where the pointer is in the window, and in whether it is.
	at ui.Point
	in bool
	// over is the key of the target under the pointer, and down the key
	// of the one pressed, with the button pressing and the modifiers held.
	over, down any
	button     int
	mods       ui.Modifiers
	// pressAt is where the button went down, and stayed tells that it did
	// on a slot (hit.slot) and that the pointer has not left the place since.
	pressAt ui.Point
	stayed  bool
	// dragAt is where the pointer was as the last drawing read a drag
	// (dragged), from where the button went down.
	dragAt ui.Point
	// shift is how far the targets show moved from where they were
	// registered, as the strip slides in and out: nil for not at all.
	shift func() ui.Point
	// bare runs as the secondary button goes down where no target is.
	bare func()
	// scroll takes the wheel over the window, reporting whether it did.
	scroll func(ev ui.ScrollEvent) bool
	// c is the window's context.
	c *ui.Context
	// later are what the drawings asked to change of animated values,
	// done as the next frame starts (soon).
	later []func()
}

// region is a part of a window drawn anew as one: by a draw function, in
// a ui.Dynamic of its own.
type region struct {
	key   any
	tick  *ui.Signal[uint64]
	dirty bool
	// hits are the targets of its last drawing, in the order drawn: the
	// last is on top.
	hits, next []*hit
	gen        uint64
	// wake is when a redraw it was asked to make later comes (after).
	wake time.Time
}

// mainKey is the region of a window drawn as one (drawing).
const mainKey = "main"

// hit is a part of a drawing that takes the pointer: where it shows, in
// DIPs of the window, and what it does with a press.
type hit struct {
	key any
	r   ui.Rect
	// place, if set, says where it shows as it is asked, for a target
	// moved by animated values between drawings.
	place func() ui.Rect
	// flat, if set, takes a point of the window to where it is on the
	// target as rect has it, for one that shows slanted.
	flat func(p ui.Point) ui.Point
	reg  *region
	// press runs as the primary button goes down on it, click as it is
	// released over it, and menu fills its context menu.
	press func()
	click func(mods ui.Modifiers)
	menu  func(m *ui.Menu)
	// drag runs as the pointer moves with the primary button down on it,
	// by how far it moved, and release as the button goes up, wherever the
	// pointer is: handlers, which may move what animated values move.
	drag    func(dx, dy float32)
	release func(canceled bool)
	// move, if set, runs as the pointer moves over it with no button down.
	move func()
	// slot marks one of a row of targets that give way to each other, as the
	// card of the windows coming on the stage does to that of those leaving
	// it. Should that happen between a press and its release, the pointer
	// staying where it is, the click is the one's that is there by then: it
	// would be lost otherwise, the one pressed being gone.
	slot bool
	// cursor is the pointer's shape over it.
	cursor style.CursorShape
}

func (h *hit) rect() ui.Rect {
	if h.place != nil {
		return h.place()
	}
	return h.r
}

func newSurface() *surface {
	return &surface{tweens: map[any]*tween{}, regions: map[any]*region{}}
}

// onMount, set by the tests, learns of every surface mounted: they change
// the app's state by hand, without the redraw the app asks for with each
// change, and draw every window again before a frame (frame).
var onMount func(v *surface)

// redraw draws the whole window again in its next frame, after its
// layout: calls made before it make one drawing. Main thread.
func (v *surface) redraw() {
	if v == nil {
		return
	}
	v.dirty = true
	v.wake()
}

// redrawRegion draws the region of key again in its next frame.
func (v *surface) redrawRegion(key any) {
	if v == nil {
		return
	}
	if r := v.regions[key]; r != nil {
		v.mark(r)
	}
}

// relayoutSoon runs the window's layout again in its next frame, without
// drawing its regions again: what the layout moves follows by itself.
func (v *surface) relayoutSoon() {
	if v == nil {
		return
	}
	v.relayout = true
	v.wake()
}

func (v *surface) mark(r *region) {
	if r == nil {
		v.redraw()
		return
	}
	r.dirty = true
	v.wake()
}

func (v *surface) wake() {
	if v.loop != nil {
		v.loop.Start()
	}
}

// flush sets the signals the frame's redraws ask for. The loop stops as
// it does so: MyGo stops it before the drawings run, in the same frame,
// so that a drawing asking to be drawn again (an animation's next step)
// starts it for the next frame. A loop that kept running would ask for a
// frame every refresh even when nothing in the window moves; MyGo paces
// the frames it asks for to the display.
func (v *surface) flush() {
	v.now = v.c.Now()
	for len(v.later) > 0 {
		later := v.later
		v.later = nil
		for _, fn := range later {
			fn()
		}
	}
	switch {
	case v.dirty:
		v.dirty, v.relayout = false, false
		for _, r := range v.regions {
			r.dirty = false
		}
		v.layout(true)
		v.all.Set(v.all.Peek() + 1)
	case v.relayout:
		v.relayout = false
		v.layout(false)
	}
	for _, r := range v.regions {
		if r.dirty {
			r.dirty = false
			r.tick.Set(r.tick.Peek() + 1)
		}
	}
	if v.pointed {
		v.pointed = false
		v.cursor.Set(v.cursor.Peek() + 1)
	}
}

// layout runs the window's layout, telling what reads it (laidOut) if it
// changed, or for all.
func (v *surface) layout(all bool) {
	changed := v.prepare != nil && v.prepare()
	if changed || all {
		v.laid.Set(v.laid.Peek() + 1)
	}
}

// laidOut reads the window's layout, for what follows it, and runs again
// as prepare finds it changed.
func (v *surface) laidOut() { v.laid.Get() }

// mount makes the window's content, in its view: the root taking the
// pointer and, inside it, what build makes, once, after the layout
// (prepare, which may be nil, and reports whether what the regions read of
// the layout changed) ran. Build makes regions (region), drawn
// anew as asked, around what stays. The view calls it once, as 1.0 runs a
// view once.
func (v *surface) mount(prepare func() bool, build func()) ui.Element {
	c := ui.Current()
	v.c = c
	if onMount != nil {
		onMount(v)
	}
	// Signals of its own: a view made again, as the tests make one, draws
	// apart from the one before.
	v.all, v.laid, v.cursor = ui.NewSignal(uint64(0)), ui.NewSignal(uint64(0)), ui.NewSignal(uint64(0))
	v.regions = map[any]*region{}
	v.prepare = prepare
	v.loop = ui.OnFrame(func(ui.Frame) bool {
		v.flush()
		return false
	})
	v.now = c.Now()
	v.mounting = true
	defer func() { v.mounting = false }()
	v.dirty, v.relayout = false, false
	if prepare != nil {
		prepare()
	}
	root := ui.Box().Style(fillWindow, style.Cursor(func() style.CursorShape {
		v.cursor.Get()
		if h := v.find(v.over); h != nil && v.down == nil || h != nil && v.down == h.key {
			return h.cursor
		}
		return style.CursorDefault
	})).
		OnScroll(func(ev ui.ScrollEvent) bool {
			if v.scroll == nil || !v.scroll(ev) {
				return false
			}
			// What scrolls moves with the layout.
			v.relayoutSoon()
			return true
		}).
		OnHover(func(in bool) {
			v.in = in
			v.point(v.at)
		}).
		OnPointerMove(func(x, y float32) {
			v.in = true
			v.point(ui.Point{X: x, Y: y})
		}).
		OnPointer(v.pointer)
	root.ContextMenu(func(m *ui.Menu) {
		// MyGo asks for the menu as the button goes down, and tells
		// OnPointer nothing of that press.
		switch h := v.hitAt(v.at); {
		case h != nil && h.menu != nil:
			h.menu(m)
		case h == nil && v.in && v.bare != nil:
			v.bare()
		}
	})
	root.Children(func() {
		ui.Box().Style(fillWindow).IgnoreInput(true).Children(build)
	})
	if !v.dirty && !v.relayout && !v.pointed && !v.anyDirty() {
		// Made, it drew now, with the view.
		v.loop.Stop()
	}
	return root
}

// drawing mounts a window drawn as one region, by draw.
func (v *surface) drawing(draw func()) ui.Element {
	return v.mount(nil, func() { v.region(mainKey, draw) })
}

func (v *surface) anyDirty() bool {
	for _, r := range v.regions {
		if r.dirty {
			return true
		}
	}
	return false
}

// region makes a region of the window, of key, which draw draws anew as
// the window or the region is asked to. It goes with the component making
// it, as a row of the strip's cards goes with its card.
func (v *surface) region(key any, draw func()) {
	r := &region{key: key, tick: ui.NewSignal(uint64(0))}
	v.regions[key] = r
	ui.OnCleanup(func() {
		if v.regions[key] == r {
			delete(v.regions, key)
		}
	})
	ui.Dynamic(func() {
		v.all.Get()
		r.tick.Get()
		v.drawRegion(r, draw)
	})
}

func (v *surface) drawRegion(r *region, draw func()) {
	prev := v.cur
	v.cur = r
	v.now = v.c.Now()
	v.reduce = ui.Untrack(func() bool { return v.c.Preferences().ReduceMotion })
	v.gen++
	r.gen = v.gen
	r.next = r.next[:0]
	draw()
	r.hits, r.next = r.next, r.hits
	for k, t := range v.tweens {
		if t.owner == r && t.used != r.gen {
			delete(v.tweens, k)
		}
	}
	v.cur = prev
	// The pointer may be over another target now that they moved, as a
	// card slides from under it, or over the first drawn.
	v.repoint()
}

// layered sets the regions that take the pointer, by key, bottom first.
func (v *surface) layered(keys ...any) { v.layers = keys }

// pos places an element at x, y in its parent, w by h DIPs, as the
// drawings place nearly everything.
func pos(x, y, w, h float32) style.Attr {
	return style.Of(style.Position(style.Absolute), style.Left(x), style.Top(y), style.Width(w), style.Height(h))
}

// grown is r grown k times about the point cx, cy, as style.Scale grows
// an element about its origin: where a target shows, scaled as it is
// drawn.
func grown(r ui.Rect, k, cx, cy float32) ui.Rect {
	return ui.Rect{X: cx + (r.X-cx)*k, Y: cy + (r.Y-cy)*k, W: r.W * k, H: r.H * k}
}

// posRect is pos for a rectangle.
func posRect(r ui.Rect) style.Attr { return pos(r.X, r.Y, r.W, r.H) }

var fillWindow = style.Of(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(style.Fill), style.Height(style.Fill))

// target registers a part of the drawing under way that takes the
// pointer, at r in DIPs of the window, and returns it for its handlers.
func (v *surface) target(key any, r ui.Rect) *hit {
	h := &hit{key: key, r: r, reg: v.cur}
	if v.cur != nil {
		v.cur.next = append(v.cur.next, h)
	}
	return h
}

// visit calls fn with the targets, top first, until it returns true.
func (v *surface) visit(fn func(h *hit) bool) {
	layers := v.layers
	if layers == nil {
		layers = []any{mainKey}
	}
	for i := len(layers) - 1; i >= 0; i-- {
		r := v.regions[layers[i]]
		if r == nil {
			continue
		}
		for j := len(r.hits) - 1; j >= 0; j-- {
			if fn(r.hits[j]) {
				return
			}
		}
	}
}

func (v *surface) hitAt(p ui.Point) *hit {
	if !v.in {
		return nil
	}
	if v.shift != nil {
		d := v.shift()
		p.X, p.Y = p.X-d.X, p.Y-d.Y
	}
	var found *hit
	v.visit(func(h *hit) bool {
		q := p
		if h.flat != nil {
			q = h.flat(p)
		}
		if h.rect().Contains(q) {
			found = h
			return true
		}
		return false
	})
	return found
}

func (v *surface) keyAt(p ui.Point) any {
	if h := v.hitAt(p); h != nil {
		return h.key
	}
	return nil
}

// overAt is the key of the target the pointer at p is over, as hovered
// tells it: while the button is down on a target, no other is, as a card
// dragged across the panel must not light it up.
func (v *surface) overAt(p ui.Point) any {
	k := v.keyAt(p)
	if v.down != nil && k != v.down {
		return nil
	}
	return k
}

func (v *surface) find(key any) *hit {
	if key == nil {
		return nil
	}
	var found *hit
	v.visit(func(h *hit) bool {
		if h.key == key {
			found = h
			return true
		}
		return false
	})
	return found
}

// regionOf is the region of the target of key, nil for none.
func (v *surface) regionOf(key any) *region {
	if h := v.find(key); h != nil {
		return h.reg
	}
	return nil
}

// overTo makes the target of key the one under the pointer, drawing again
// the regions of the one it leaves and the one it comes on.
func (v *surface) overTo(key any) {
	if key == v.over {
		return
	}
	if r := v.regionOf(v.over); r != nil {
		v.mark(r)
	}
	v.over = key
	if r := v.regionOf(key); r != nil {
		v.mark(r)
	}
	v.pointed = true
	v.wake()
}

// point follows the pointer to p.
func (v *surface) point(p ui.Point) {
	v.at = p
	v.overTo(v.overAt(p))
	if h := v.find(v.over); h != nil && h.move != nil {
		h.move()
	}
}

// strayed reports whether p is further from q than a hand holding the mouse
// still moves it: a card pressed is dragged from there on (strip.drag).
func strayed(p, q ui.Point, by float32) bool {
	dx, dy := p.X-q.X, p.Y-q.Y
	return dx*dx+dy*dy > by*by
}

// dragSlop is how far, in DIPs, the pointer goes with the button down before
// a click becomes a drag.
const dragSlop = 8

// repoint finds what the pointer, resting, is over, as the targets moved
// under it.
func (v *surface) repoint() { v.overTo(v.overAt(v.at)) }

func (v *surface) pointer(ev ui.PointerEvent) {
	p := ui.Point{X: ev.X, Y: ev.Y}
	switch ev.Kind {
	case ui.PointerPress:
		v.at, v.in, v.dragAt = p, true, p
		h := v.hitAt(p)
		v.down, v.button, v.mods = nil, ev.Button, ev.Mods
		v.pressAt, v.stayed = p, h != nil && h.slot
		if h != nil {
			v.down = h.key
			v.overTo(h.key)
			v.mark(h.reg)
			if ev.Button == 0 && h.press != nil {
				h.press()
			}
		} else {
			v.overTo(nil)
		}
		v.pointed = true
		v.wake()
	case ui.PointerMove:
		if v.down != nil {
			// A drag: the target pressed follows it.
			v.at = p
			v.stayed = v.stayed && !strayed(p, v.pressAt, dragSlop)
			v.overTo(v.overAt(p))
			if h := v.find(v.down); h != nil && h.drag != nil && v.button == 0 {
				dx, dy := p.X-v.dragAt.X, p.Y-v.dragAt.Y
				v.dragAt = p
				h.drag(dx, dy)
			} else if h != nil {
				v.mark(h.reg)
			}
			return
		}
		v.point(p)
	case ui.PointerRelease, ui.PointerCancel:
		down := v.down
		dr := v.regionOf(down)
		v.down = nil
		v.at = p
		over := v.keyAt(p)
		if h := v.find(down); h != nil && h.release != nil && v.button == 0 {
			h.release(ev.Kind == ui.PointerCancel)
		}
		if ev.Kind == ui.PointerRelease && down != nil && v.button == 0 {
			h := v.find(over)
			heir := h != nil && h.slot && v.stayed && !strayed(p, v.pressAt, dragSlop)
			if h != nil && h.click != nil && (over == down || heir) {
				h.click(v.mods)
			}
		}
		if dr != nil {
			v.mark(dr)
		}
		v.overTo(over)
		v.pointed = true
		v.wake()
	}
}

// hovered reports whether the pointer is over the target of key, as the
// last drawing placed it.
func (v *surface) hovered(key any) bool { return key != nil && v.over == key }

// pressed reports whether the primary button is down on the target of
// key, with the pointer on it, as Element.Pressed did: slid off, it shows
// as it rests, as no click will come of it.
func (v *surface) pressed(key any) bool { return v.held(key) && v.over == key }

// held reports whether the primary button went down on the target of key
// and is down still, wherever the pointer is.
func (v *surface) held(key any) bool { return key != nil && v.down == key && v.button == 0 }

// dragged reports how far the pointer moved since the drawing before,
// with the primary button down on the target of key, and whether it is
// still down, wherever the pointer is, as Element.Dragged did.
func (v *surface) dragged(key any) (dx, dy float32, held bool) {
	if !v.held(key) {
		return 0, 0, false
	}
	dx, dy = v.at.X-v.dragAt.X, v.at.Y-v.dragAt.Y
	v.dragAt = v.at
	return dx, dy, true
}

// after draws the region drawing again once d has passed, as
// Context.After asked for a frame then: for what changes with the time
// alone.
func (v *surface) after(d time.Duration) {
	r := v.cur
	if v.c == nil || d < 0 || r == nil {
		return
	}
	at := v.now.Add(d)
	if r.wake.After(v.now) && !r.wake.After(at) {
		return
	}
	r.wake = at
	v.c.After(d, func() { v.mark(r) })
}

// keyPart keys a value animated for the target of key, apart from others
// animated for it.
type keyPart struct {
	key  any
	part string
}

// tween is a value animated by key across drawings, as Element.AnimateTo
// kept one on its element before 1.0: along a curve, or with a spring
// that keeps its velocity as its target changes on the way, as MyGo's
// animated values do (ui.Animated), which a value drawn anew each frame
// cannot be.
type tween struct {
	to float32
	a  ui.Animation
	// val and vel are where it is and how fast it goes, at at; from and
	// start are where and when a curve set off.
	val, vel float64
	at       time.Time
	from     float32
	start    time.Time
	rest     bool
	// m, k, c and eps are its spring's mass, stiffness, damping and
	// precision.
	m, k, c, eps float64
	used         uint64
	owner        *region
}

// value is where the tween is at now, and whether it rests there.
func (t *tween) value(now time.Time) (float32, bool) {
	if t.rest {
		return t.to, true
	}
	begin := t.start.Add(t.a.Delay)
	if now.Before(begin) {
		return float32(t.val), false
	}
	if t.a.Duration > 0 {
		d := now.Sub(begin)
		if d >= t.a.Duration {
			t.settle()
			return t.to, true
		}
		ease := t.a.Ease
		if ease == nil {
			ease = ui.EaseOut
		}
		p := ease(float32(d) / float32(t.a.Duration))
		return t.from + (t.to-t.from)*p, false
	}
	if t.at.Before(begin) {
		t.at = begin
	}
	if dt := now.Sub(t.at).Seconds(); dt > 0 {
		x, vel := springStep(t.val-float64(t.to), t.vel, t.m, t.k, t.c, dt)
		t.val, t.vel, t.at = float64(t.to)+x, vel, now
		if math.Abs(x) <= t.eps && math.Abs(vel) <= t.eps*math.Sqrt(t.k/t.m) {
			t.settle()
			return t.to, true
		}
	}
	return float32(t.val), false
}

func (t *tween) settle() {
	t.val, t.vel, t.rest = float64(t.to), 0, true
}

// velocity is how fast the tween goes at now, in units a second.
func (t *tween) velocity(now time.Time) float64 {
	if t.rest {
		return 0
	}
	if t.a.Duration == 0 {
		t.value(now)
		return t.vel
	}
	const dt = 4 * time.Millisecond
	a, _ := t.value(now.Add(-dt))
	b, _ := t.value(now)
	return float64(b-a) / dt.Seconds()
}

// aim heads the tween for target as a says, from where it is at now: a
// spring keeps the velocity it has, even a curve's; a value that moves
// something goes at once while the desktop asks for less motion.
func (t *tween) aim(target float32, a ui.Animation, now time.Time, reduce bool) {
	cur, _ := t.value(now)
	vel := t.velocity(now)
	t.to, t.a = target, a
	if reduce && !a.NonMotion || cur == target && vel == 0 {
		t.settle()
		return
	}
	t.rest = false
	t.start, t.from = now, cur
	t.val, t.vel, t.at = float64(cur), vel, now
	if a.Duration == 0 {
		t.m, t.k, t.c, t.eps = springPhysics(a.Spring)
		if a.Spring.Velocity != 0 {
			t.vel = float64(a.Spring.Velocity)
		}
	}
}

// springPhysics is the mass, stiffness, damping and precision of spring
// o, as MyGo makes them of its options: SwiftUI's, the period of the
// undamped spring being its Duration and its damping ratio 1 - Bounce.
func springPhysics(o ui.SpringOptions) (m, k, c, eps float64) {
	m, eps = o.Mass, o.Precision
	if m == 0 {
		m = 1
	}
	if eps == 0 {
		eps = 0.001
	}
	if o.Stiffness != 0 || o.Damping != 0 {
		k, c = o.Stiffness, o.Damping
		if k == 0 {
			k = 170
		}
		if c == 0 {
			c = 26
		}
		return m, k, c, eps
	}
	d := o.Duration
	if d == 0 {
		d = 500 * time.Millisecond
	}
	w := 2 * math.Pi / d.Seconds()
	ratio := 1 - o.Bounce
	if o.Bounce < 0 {
		ratio = 1 / (1 + o.Bounce)
	}
	return m, w * w * m, 2 * ratio * w * m, eps
}

// springStep is where a damped spring x from its rest, going at v, is
// after dt seconds, and its velocity there, solved in closed form so that
// frames however far apart follow one path.
func springStep(x, v, m, k, c, dt float64) (float64, float64) {
	if x == 0 && v == 0 {
		return 0, 0
	}
	w := math.Sqrt(k / m)
	a := c / m / 2
	switch d := a*a - w*w; {
	case math.Abs(d) < 1e-8*w*w:
		// Critically damped.
		b := v + a*x
		decay := math.Exp(-a * dt)
		return (x + b*dt) * decay, (v - a*b*dt) * decay
	case d < 0:
		// Underdamped: it swings about its rest.
		f := math.Sqrt(-d)
		sn, cs := math.Sincos(f * dt)
		b := (v + a*x) / f
		decay := math.Exp(-a * dt)
		y := x*cs + b*sn
		return y * decay, (f*(-x*sn+b*cs) - a*y) * decay
	default:
		// Overdamped.
		f := math.Sqrt(d)
		r1 := -w * w / (a + f)
		r2 := -a - f
		c1 := (v - r2*x) / (r1 - r2)
		c2 := x - c1
		u, z := c1*math.Exp(r1*dt), c2*math.Exp(r2*dt)
		return u + z, r1*u + r2*z
	}
}

// use is the tween of key, made at target if new, marked as used by the
// drawing under way.
func (v *surface) use(key any, target float32) *tween {
	t := v.tweens[key]
	if t == nil {
		t = &tween{to: target, rest: true, val: float64(target)}
		v.tweens[key] = t
	}
	t.used, t.owner = v.gen, v.cur
	if v.cur != nil {
		t.used = v.cur.gen
	}
	return t
}

// to is the value of key heading for target as a says, as the drawing
// under way shows it: target itself the first time, as AnimateTo began
// at its target. Its region draws again while the value moves.
func (v *surface) to(key any, target float32, a ui.Animation) float32 {
	t := v.use(key, target)
	if target != t.to {
		t.aim(target, a, v.now, v.reduce)
	}
	cur, rest := t.value(v.now)
	if !rest {
		v.mark(v.cur)
	}
	return cur
}

// jump sets the value of key at once and returns it, as Element.Jump did:
// to animates from there.
func (v *surface) jump(key any, value float32) float32 {
	t := v.use(key, value)
	t.to = value
	t.settle()
	return value
}

// settled reports whether the value of key is at its target, as
// Element.Settled did.
func (v *surface) settled(key any) bool {
	t := v.tweens[key]
	if t == nil {
		return true
	}
	_, rest := t.value(v.now)
	return rest
}

// aimAt heads animated value x for target as a says, unless it heads
// there already: a spring retargeted keeps its velocity, so the drawings
// that set the same target again must not restart it. In a handler, or
// in the window's layout (prepare); a drawing asks for it (aim).
func aimAt(x *ui.Animated, target float32, a ui.Animation) {
	if x.Target() != target {
		x.Animate(target, a)
	}
}

// soon does fn as the next frame starts: a drawing only reads signals,
// and an animated value is one, which handlers and the frame change. The
// value sets off a frame later, which nobody sees.
func (v *surface) soon(fn func()) {
	v.later = append(v.later, fn)
	v.wake()
}

// aim is aimAt asked for by a drawing.
func (v *surface) aim(x *ui.Animated, target float32, a ui.Animation) {
	if x.Target() != target {
		v.soon(func() { aimAt(x, target, a) })
	}
}

// jumpTo sets animated value x to value at once, as the next frame
// starts, unless it is there, at rest, already.
func (v *surface) jumpTo(x *ui.Animated, value float32) {
	if x.Target() != value || x.Peek() != value {
		v.soon(func() { x.Jump(value) })
	}
}
