package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/appshadow"
	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// flightTime is how long windows fly between a card and the stage at
	// the speed the settings start with (App.flightSpan).
	flightTime = 520 * time.Millisecond
	// A window the user left by way of the system fades where it is: as
	// quickly as the system's own animation of the window they went to,
	// so that the two do not linger over each other.
	fadeTime = 200 * time.Millisecond
	// The flights and the real windows overlap for a moment at each end:
	// both show the same picture, so the overlap cannot be seen, while
	// swapping them within one frame can. Their shadows differ, so a flight
	// casts none while the real window under it casts its own.
	takeOffDelay = 40 * time.Millisecond
	landingDelay = 70 * time.Millisecond
	// landLinger is how long a strip stays held out after its flights
	// landed, to show the cards they became before it goes, and how long
	// a window that landed waits for its animations (livenDelay is this
	// as well, said of the windows rather than the strip).
	landLinger = 700 * time.Millisecond
	// How far into a flight the icons of the cards it lands in fade in, so
	// that they are in place by the time the windows are.
	iconRevealPoint = 0.3
	iconFade        = 160 * time.Millisecond
	// iconFly is the size, in screen pixels, a window's icon flies at when
	// no picture of it came: as large as the picture would have been at
	// its smallest, the icon of the card it grows out of.
	iconFly = 96
	// How long a switch waits for its flights to be drawn before it hands
	// the real windows over anyway.
	flightTimeout = 1500 * time.Millisecond
)

// flightSpan is how long windows fly between a card and the stage, at
// the speed the settings give them.
func (a *App) flightSpan() time.Duration {
	return time.Duration(float64(flightTime) / a.settings.FlightSpeed)
}

// pose is where a window shows, in screen pixels, and how far it is turned.
type pose struct {
	x, y, w, h float64
	tilt       float32
}

func poseOf(r winapi.Rect) pose {
	return pose{x: float64(r.Left), y: float64(r.Top), w: float64(r.W()), h: float64(r.H())}
}

// shade is the shadow under a flight: a tight ambient glow around the
// window, plus a key shadow dropped below it from the outline shrunk by
// keyInset, so that it reaches far down but hardly past the sides. Blurs
// are CSS blurs in DIPs, twice the standard deviation.
type shade struct {
	ambient, ambientBlur         float32
	ambientGrow                  float32 // how far it is spread, for grown
	key, keyBlur, keyY, keyInset float32
	// line is how much of the line Windows draws around a window shows, 0
	// in a card and 1 at the window (frameLine).
	line float32
	// square is how much less the corners are rounded than those of a card
	// or an ordinary window: 1 at a window that has none (squareness).
	square float32
	// rim is how opaque the line is that some apps draw around the outside
	// of their windows (appshadow.Look).
	rim float32
}

// frameLine is the line Windows 11 draws around every window, active or
// not, over what is behind it: measured on light and dark backdrops. A
// window's own picture lacks it, so a flight without it lands with a thin
// frame flashing up all around as the real window shows.
var frameLine = style.RGBA(117, 117, 117, 0.4)

// roundWindows is whether this Windows rounds windows; tests set it.
var roundWindows = winapi.RoundsWindows()

// cardShade is the shadow of a card h DIPs tall; it grows less than the card.
func cardShade(h float32) shade {
	return shade{key: 0.34, keyBlur: min(h*0.16, h*0.04+14), keyY: min(h*0.05, h*0.02+4)}
}

// windowShade is the shadow DWM draws under a Windows 11 window, fitted to
// captures taken against the bare wallpaper and measured from the frame
// bounds; it is darker while the frame is drawn active. A flight hands over
// to the real window, so any difference shows as the shadow jumping.
func windowShade(active bool) shade {
	if active {
		return shade{ambient: 0.176, ambientBlur: 28.4, key: 0.235, keyBlur: 40.2, keyY: 37.9, keyInset: 5.7, line: 1}
	}
	return shade{ambient: 0.119, ambientBlur: 14, key: 0.164, keyBlur: 42, keyY: 38.1, keyInset: 7.6, line: 1}
}

// castsShadow reports whether DWM draws a shadow around window h on the
// stage: none while it is maximized, nor around a window shaped by a
// region, as apps that draw a frame and shadow of their own are.
func castsShadow(h winapi.HWND) bool {
	return !maximized(h) && winapi.CastsFrameShadow(h)
}

// maximized reports whether window h is maximized, or comes back so.
func maximized(h winapi.HWND) bool {
	if winapi.IsIconic(h) {
		_, m, _ := winapi.RestoredRect(h)
		return m
	}
	return winapi.IsZoomed(h)
}

// appShadow is the shadow w's app draws around it itself, nil if DWM draws
// one, if it shows none, or if the app's is not known (appshadow).
func appShadow(w catalog.Window) *appshadow.Shadow {
	if maximized(w.HWND) || winapi.CastsFrameShadow(w.HWND) {
		return nil
	}
	return appshadow.For(w.Exe, winapi.ClassName(w.HWND))
}

// looksActive reports whether window h, whose app draws app around it, shows
// the shadow of an active window, with fg in the foreground: DWM goes by the
// frame, and the apps that draw their own by the foreground.
func looksActive(h, fg winapi.HWND, app *appshadow.Shadow) bool {
	if app != nil {
		return h == fg
	}
	return winapi.HasActiveFrame(h)
}

// squareness is how much less than others window h has its corners rounded
// on the stage, from 0 to 1: Windows 11 leaves those of a window square
// while it is maximized or snapped, and rounds them less or not at all where
// its app asks for that.
func squareness(h winapi.HWND) float32 {
	if maximized(h) {
		return 1
	}
	return 1 - winapi.CornerRadius(h)/windowRadius
}

// ownShade is the look of a window on the stage: the shadow DWM casts, if it
// casts one, or else the one its app draws, if known, and its corners.
func ownShade(casts bool, app *appshadow.Shadow, active bool, square float32) shade {
	var sh shade
	switch {
	case casts:
		sh = windowShade(active)
	case app != nil:
		l := app.Of(active)
		sh = shade{key: l.Key, keyBlur: l.Blur, keyY: l.Y, keyInset: -l.Grow, rim: l.Rim}
	}
	sh.square = square
	return sh
}

func lerpShade(a, b shade, t float32) shade {
	l := func(a, b float32) float32 { return a + (b-a)*t }
	return shade{
		ambient: l(a.ambient, b.ambient), ambientBlur: l(a.ambientBlur, b.ambientBlur),
		key: l(a.key, b.key), keyBlur: l(a.keyBlur, b.keyBlur), keyY: l(a.keyY, b.keyY), keyInset: l(a.keyInset, b.keyInset),
		line: l(a.line, b.line), square: l(a.square, b.square), rim: l(a.rim, b.rim),
	}
}

// grown is the shadow cast from a box d smaller on every side, looking the
// same.
func (sh shade) grown(d float32) shade {
	sh.ambientGrow += d
	sh.keyInset -= d
	return sh
}

// cast gives el the shadow; the zero shade casts none.
func (sh shade) shadow() style.Attr {
	var list []style.BoxShadow
	if sh.rim > 0 {
		list = append(list, style.BoxShadow{Spread: 1 + sh.ambientGrow, Color: style.RGBA(0, 0, 0, sh.rim)})
	}
	if sh.ambient > 0 {
		list = append(list, style.BoxShadow{Blur: sh.ambientBlur, Spread: sh.ambientGrow, Color: style.RGBA(0, 0, 0, sh.ambient)})
	}
	if sh.key > 0 {
		list = append(list, style.BoxShadow{Y: sh.keyY, Blur: sh.keyBlur, Spread: -sh.keyInset, Color: style.RGBA(0, 0, 0, sh.key)})
	}
	if len(list) == 0 {
		return style.Of()
	}
	return style.Shadow(list[0], list[1:]...)
}

// flight carries one window's still between the strip and the stage.
type flight struct {
	still    *ui.Bitmap
	hwnd     winapi.HWND
	from, to pose
	vel      pose // how fast it goes at its from, a second
	arc      arc  // the bent way it takes, set by newTrip
	// turned is set for a flight taken over in the air from a switch
	// stopped mid-way: it is on the move from trip.turned on.
	turned         bool
	shade, toShade shade
	// How opaque it shows at its from and its to. A flight with no slot of
	// its own to land in fades away; one turned back mid-way starts as
	// faded as it was.
	fromOp, toOp float32
	fadeIn       bool // comes from nowhere: it fades in early on the way
	// It fades where it is, done pace times as fast as the trip.
	fadeOut bool
	pace    float64
	// It starts over its real window, which casts its own shadow until the
	// flight takes off.
	holdsShadow bool
	// It lands as its real window, casting the shadow that window casts:
	// none unless casts, darker while its frame is drawn active, which is
	// only known once its activation comes in. A window that draws its own
	// frame, as Chromium's do, never draws it active.
	lands, casts bool
	border       float64           // how thick the line around its real window is, in pixels
	square       float32           // how square its real window's corners are (squareness)
	app          *appshadow.Shadow // the shadow its app draws, if known
	own          *ownShadow        // that shadow live, if it draws one not known
	// live is the window itself, which takes over from its still on the way,
	// where span says; nil if only the still flies.
	live *liveWindow
	span liveSpan
}

// badge is an app's icon on a card that flights land in, in screen pixels.
type badge struct {
	app  string
	icon *ui.Bitmap
	at   pose
}

// toward is the shadow f casts where it lands, as things stand now, with
// fg in the foreground: only that window may have its frame drawn active.
func (f *flight) toward(fg winapi.HWND) shade {
	if !f.lands {
		return f.toShade
	}
	return ownShade(f.casts, f.app, f.hwnd == fg && looksActive(f.hwnd, fg, f.app), f.square)
}

// opacity is how opaque f shows p of its flight time in, e of the way.
func (f *flight) opacity(p, e float64) float32 {
	switch {
	case f.fadeIn:
		e = float64(fadeEase(float32(min(p*3, 1))))
	case f.fadeOut:
		// Nearly gone half-way through, it does not linger over the window
		// the user went to.
		e = float64(fadeEase(float32(min(p*f.pace, 1))))
	}
	return f.fromOp + (f.toOp-f.fromOp)*float32(e)
}

// tripPhase is where a trip is on its course:
//
//	pending → holding → flying → arrived → landed → done
//	                       └────────┴──→ stopped
//
// A trip that never draws times out (flights.run): it takes off and lands
// from wherever it is, pending included. Every phase is entered once, in
// that order; stopped and done end it.
type tripPhase uint8

const (
	tripPending tripPhase = iota // set off, not yet drawn
	tripHolding                  // drawn at its start, over the real windows, for trip.hold
	tripFlying                   // the real windows left (takeOff), and the flights move
	tripArrived                  // drawn where they land; land is on its way
	tripLanded                   // the real windows and cards under them cast their own shadows
	tripDone                     // the flights are gone
	tripStopped                  // another switch took over mid-way; the flights glide on until it flies them on
)

// tripNext lists the phases each phase may give way to.
var tripNext = [...][]tripPhase{
	tripPending: {tripHolding, tripFlying},
	tripHolding: {tripFlying},
	tripFlying:  {tripArrived, tripLanded, tripStopped},
	tripArrived: {tripLanded, tripStopped},
	tripLanded:  {tripDone},
}

func (p tripPhase) String() string {
	return [...]string{"pending", "holding", "flying", "arrived", "landed", "done", "stopped"}[p]
}

// leadsTo reports whether a trip in phase p may move on to q.
func (p tripPhase) leadsTo(q tripPhase) bool {
	return int(p) < len(tripNext) && slices.Contains(tripNext[p], q)
}

// flown reports whether the real windows have left for the flights.
func (p tripPhase) flown() bool { return p >= tripFlying }

// down reports whether the real windows are home again.
func (p tripPhase) down() bool { return p == tripLanded || p == tripDone }

// trip is the course of one switch's flights: they show at their start,
// take off once they cover the real windows, and land.
type trip struct {
	phase tripPhase
	hold  time.Duration // how long they show at their start
	// start is the frame the flights leave in after take-off, zero until it
	// is drawn. Those already in the air (flight.turned) do not wait for it,
	// nor for the ones that must cover their real windows first: they go on
	// from turned, the moment the switch before gave them up.
	start, turned time.Time
	span          time.Duration // App.flightSpan, or fadeTime with nothing but fades
	// stats measures the frames drawn while flying, for the debug log.
	stats frameStats
	// log follows each of its windows, in debug runs; nil otherwise.
	log *tripLog
	// veiled is set for a trip that swaps its flights and the real windows
	// under a veil. gated holds its take-off until that is on the screen,
	// and late tells that it was due meanwhile; landing is set once it
	// arrived and its other veil is being taken.
	veiled, gated, late, landing bool

	takeOff, land, stop func()
}

// to moves t on to phase q, if its course leads there from where it is.
func (t *trip) to(q tripPhase) bool {
	if !t.phase.leadsTo(q) {
		return false
	}
	t.phase = q
	return true
}

// newTrip is the trip that flies list, whose flights in the air were taken
// over at now, in span.
func newTrip(list []flight, span time.Duration, now time.Time) *trip {
	t := &trip{hold: takeOffDelay, span: span, turned: now}
	if !slices.ContainsFunc(list, func(fl flight) bool { return !fl.fadeOut }) {
		t.span = fadeTime
	}
	turned, covers := false, false
	for i := range list {
		fl := &list[i]
		fl.pace = float64(t.span) / float64(fadeTime)
		fl.route(t.span)
		if fl.fadeOut {
			fl.to = coast(fl.from, fl.vel, t.span)
		} else if !fl.turned {
			fl.vel = launch(fl.from, fl.to, t.span)
			_, v := fl.arc.off(fl.arc.from, fl.arc.vel)
			fl.vel.x += v
		}
		turned = turned || fl.turned
		covers = covers || fl.holdsShadow
	}
	if turned && !covers {
		// No real window has to be covered before it goes.
		t.hold = 0
	}
	return t
}

// route lays out the arc f takes in span. One turned in the air knows the
// arc it was on: how far it grew on it, and the end it is not bound for.
func (f *flight) route(span time.Duration) {
	a := &f.arc
	a.on = !f.fadeOut
	middle := func(p pose) float64 { return p.x + p.w/2 }
	if !f.turned {
		a.card, a.stage, a.from = middle(f.to), middle(f.from), 1
		if f.lands {
			a.card, a.stage, a.from = a.stage, a.card, 0
		}
	}
	switch {
	case f.fadeOut:
		// It fades at the size it has.
		a.to, a.vel = a.from, 0
		return
	case f.lands:
		a.stage, a.to = middle(f.to), 1
	default:
		a.card, a.to = middle(f.to), 0
	}
	if !f.turned {
		a.vel = (a.to - a.from) * glideLaunch * glideRate / span.Seconds()
	}
}

// left is when flight fl set off, zero while it waits to.
func (t *trip) left(fl *flight) time.Time {
	switch {
	case fl.turned:
		return t.turned
	case t.phase.flown():
		return t.start
	}
	return time.Time{}
}

// progress is how far into its flight time flight fl of the trip is at now.
func (t *trip) progress(fl *flight, now time.Time) float64 {
	left := t.left(fl)
	if left.IsZero() {
		return 0
	}
	return min(max(float64(now.Sub(left))/float64(t.span), 0), 1)
}

// aloft is where a flight stopped mid-way shows, how fast it goes, the
// shadow it casts and how opaque it is, and its liveSpan.
type aloft struct {
	at    pose
	span  liveSpan
	vel   pose
	arc   arc // the one it was on, from where it is
	shade shade
	op    float32
}

// at is where f shows as far as g is from its from to its to.
func (f *flight) at(g glide) pose {
	p := g.pose(f.from, f.vel, f.to)
	x, _ := f.arc.bend(g)
	p.x += x
	return p
}

// velocity is how fast f goes there.
func (f *flight) velocity(g glide) pose {
	v := g.velocity(f.from, f.vel, f.to)
	_, x := f.arc.bend(g)
	v.x += x
	return v
}

// layer is a transparent window over a whole display, the strip included,
// that lets every click through. It shows the flights while a switch runs,
// and the windows of a card dragged out of the strip, which the strip's own
// window could not show beyond its edge. A bare window right under it,
// uhwnd, shows the shadows apps draw in windows of their own, and the windows
// themselves while they fly live (liveWindow).
type layer struct {
	win     *mygo.Window
	v       *surface
	hwnd    winapi.HWND
	uhwnd   winapi.HWND // a bare window (winapi.NewPane): only DWM draws in it
	rect    winapi.Rect
	scale   float64
	shown   bool
	veil    *veil // over the place real windows come and go in
	isCut   bool  // it shows nothing around the real windows (cut)
	idle    *idleWindow
	low     bool     // under a window rather than above all
	list    []flight // flying, from their from to their to
	badges  []badge  // the icons of the cards they land in, over them
	trip    *trip
	drag    []flight // held where their from is, under the pointer
	dragGen int
	// framed runs after each frame the layer draws, for the strips below
	// it to draw theirs (App.paintStrips).
	framed func()
	// hole is the window the flights stay clear of, rather than show
	// over, while the layer is above all.
	hole winapi.HWND
	// name is its display's, and frames measures the frames of a card
	// dragged on it, for the debug log.
	name   string
	frames frameStats
}

// flights runs the flights of switches, on a layer per display.
type flights struct {
	a      *App
	layers map[string]*layer
	early  map[string]*early // by display (foresee)
}

func newFlights(a *App) *flights {
	return &flights{a: a, layers: map[string]*layer{}, early: map[string]*early{}}
}

func (f *flights) layer(d *display) *layer {
	l := f.layers[d.mon.Device]
	if l != nil {
		return l
	}
	l = &layer{framed: f.a.paintStrips, name: d.mon.Device, v: newSurface()}
	l.win = mygo.NewFlyout(mygo.FlyoutOptions{Tray: f.a.tray, Hidden: true, Width: 400, Height: 400, Content: ui.View(l.view)})
	l.hwnd = winapi.HWND(l.win.NativeHandle())
	l.win.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
		}
	})
	winapi.SetLayered(l.hwnd)
	winapi.SetExStyleBits(l.hwnd, winapi.WsExTransparent, 0)
	winapi.SetTransitionsDisabled(l.hwnd, true)
	l.uhwnd = winapi.NewPane()
	winapi.SetTransitionsDisabled(l.uhwnd, true)
	l.idle = &idleWindow{name: "flight layer " + l.name, win: l.win, hwnd: l.hwnd, v: l.v,
		hidden: func() bool { return !l.shown && !f.a.quitting }}
	f.layers[d.mon.Device] = l
	return l
}

// raise puts the layer above every other window, the strip included, and
// its under window right beneath it.
func (l *layer) raise() {
	const flags = winapi.SwpNoActivate | winapi.SwpNoMove | winapi.SwpNoSize
	winapi.SetWindowPos(l.hwnd, winapi.HwndTopmost, 0, 0, 0, 0, flags)
	winapi.SetWindowPos(l.uhwnd, l.hwnd, 0, 0, 0, 0, flags)
	l.low = false
}

// lower puts the layer right under window h, and its under window beneath
// it. Ordered after a window that is not topmost, it is no longer topmost
// either, until raised.
func (l *layer) lower(h winapi.HWND) {
	const flags = winapi.SwpNoActivate | winapi.SwpNoMove | winapi.SwpNoSize
	winapi.SetWindowPos(l.hwnd, h, 0, 0, 0, 0, flags)
	winapi.SetWindowPos(l.uhwnd, l.hwnd, 0, 0, 0, 0, flags)
	l.low = true
}

// cutReach is how far around a window its shadow may show, in DIPs.
const cutReach = 110

// cut has the layer show nothing around the real windows some of the flights
// are over: over says which, and where. There the real ones show their own
// shadow and line, and the flights theirs once uncut. As a real window
// comes or goes, this changes hands in the same frame of the desktop: what
// the layer draws would be a frame early or late, and the shadows of both,
// or of neither, would flash up. The others, over their cards, stay whole.
func (l *layer) cut(list []flight, over func(fl *flight) (pose, bool)) {
	var rings []winapi.Ring
	var keep []winapi.Rect
	for i := range list {
		fl := &list[i]
		at, real := over(fl)
		if !real {
			if at.w > 0 {
				// A card, turned and lifted, reaches a little past its place,
				// and its far edge as far again as it leans.
				r := rectOf(at).Inset(-int32(at.h / 12))
				w, h := float32(at.w/l.scale), float32(at.h/l.scale)
				_, top := turnedPoint(w, 0, w, l.eye(at), at.tilt, l.sight(), false)
				_, bottom := turnedPoint(w, h, w, l.eye(at), at.tilt, l.sight(), false)
				r.Top += int32(min(float64(top)*l.scale, 0))
				r.Bottom += int32(max(float64(bottom-h)*l.scale, 0))
				keep = append(keep, r)
			}
			continue
		}
		rings = append(rings, ringOf(at, fl.border, fl.casts, fl.square, l.scale))
	}
	l.isCut = len(rings) > 0
	if !l.isCut {
		winapi.Uncut(l.hwnd)
		return
	}
	winapi.CutRings(l.hwnd, l.rect, rings, keep)
}

// uncut has the layer show all it draws again.
func (l *layer) uncut() {
	if l.isCut {
		l.isCut = false
		winapi.Uncut(l.hwnd)
	}
}

func rectOf(p pose) winapi.Rect {
	px := func(v float64) int32 { return int32(math.Round(v)) }
	return winapi.Rect{Left: px(p.x), Top: px(p.y), Right: px(p.x + p.w), Bottom: px(p.y + p.h)}
}

// ringOf is what shows around a real window at at, on a display of scale:
// its shadow and, if DWM casts that, the line border pixels thick around it.
func ringOf(at pose, border float64, casts bool, square float32, scale float64) winapi.Ring {
	r := rectOf(at)
	if !casts {
		border = 0
	}
	radius := max(float64(stillRadius(float32(at.h/scale))*(1-square))*scale-border, 0)
	return winapi.Ring{Inner: r.Inset(int32(border)), Outer: r.Inset(-int32(cutReach * scale)), Radius: int32(math.Round(radius))}
}

// release lets go of what the flights show of their windows live: the
// shadows their apps draw, and the windows themselves.
func (l *layer) release() {
	for _, fl := range l.list {
		if fl.own != nil {
			fl.own.release()
		}
		fl.live.release()
	}
}

// ownShadow is the shadow an app draws around one of its windows in a
// window of its own (catalog.ShadowWindow), which only that window's own
// picture matches: it may be darker below than on the sides and change as
// the window is activated. DWM shows it on the layer's under window as it
// is, one thumbnail per side outside the frame, so it never covers a flight.
type ownShadow struct {
	frame  winapi.Rect // the window's frame as the flight begins
	insets winapi.Rect // how far the shadow reaches past each edge
	w, h   int32       // the size of the shadow's window
	sides  [4]winapi.Thumbnail
}

func newOwnShadow(under, h winapi.HWND) *ownShadow {
	src, insets, ok := catalog.ShadowWindow(h)
	if !ok {
		return nil
	}
	r := winapi.WindowRect(src)
	o := &ownShadow{frame: winapi.FrameBounds(h), insets: insets, w: r.W(), h: r.H()}
	for i := range o.sides {
		t, ok := winapi.RegisterThumbnail(under, src)
		if !ok {
			o.release()
			return nil
		}
		o.sides[i] = t
	}
	return o
}

// show draws the shadow around a flight at at, scaled as the flight is
// from the window's frame. Coordinates are relative to origin, where the
// under window is.
func (o *ownShadow) show(origin winapi.Rect, at pose, opacity float64) {
	if opacity <= 0 || o.frame.Empty() {
		o.hide()
		return
	}
	kx, ky := at.w/float64(o.frame.W()), at.h/float64(o.frame.H())
	x, y := at.x-float64(origin.Left), at.y-float64(origin.Top)
	px := func(v float64) int32 { return int32(math.Round(v)) }
	in := o.insets
	left, top, right, bottom := px(x), px(y), px(x+at.w), px(y+at.h)
	outL, outT := px(x-float64(in.Left)*kx), px(y-float64(in.Top)*ky)
	outR, outB := px(x+at.w+float64(in.Right)*kx), px(y+at.h+float64(in.Bottom)*ky)
	// The top and bottom take the corners along.
	o.sides[0].Show(winapi.Rect{Left: outL, Top: outT, Right: outR, Bottom: top},
		winapi.Rect{Right: o.w, Bottom: in.Top}, opacity)
	o.sides[1].Show(winapi.Rect{Left: outL, Top: bottom, Right: outR, Bottom: outB},
		winapi.Rect{Top: o.h - in.Bottom, Right: o.w, Bottom: o.h}, opacity)
	o.sides[2].Show(winapi.Rect{Left: outL, Top: top, Right: left, Bottom: bottom},
		winapi.Rect{Top: in.Top, Right: in.Left, Bottom: o.h - in.Bottom}, opacity)
	o.sides[3].Show(winapi.Rect{Left: right, Top: top, Right: outR, Bottom: bottom},
		winapi.Rect{Left: o.w - in.Right, Top: in.Top, Right: o.w, Bottom: o.h - in.Bottom}, opacity)
}

func (o *ownShadow) hide() {
	for _, t := range o.sides {
		if t != 0 {
			t.Hide()
		}
	}
}

func (o *ownShadow) release() {
	for i, t := range o.sides {
		if t != 0 {
			t.Unregister()
			o.sides[i] = 0
		}
	}
}

// cardPoses returns where the given windows show in a display's strip, as
// it is laid out now. Live poses are the cards as last drawn, turned and
// lifted by the pointer over them; otherwise the cards at rest.
func (f *flights) cardPoses(d *display, ws []catalog.Window, live bool) map[winapi.HWND]pose {
	s := d.strip
	out := map[winapi.HWND]pose{}
	if s == nil || !s.visible || d.viewW == 0 {
		return out
	}
	want := map[winapi.HWND]bool{}
	for _, w := range ws {
		// A card dropped on the stage flies on from where it was let go.
		if p, ok := d.dropPoses[w.HWND]; ok {
			out[w.HWND] = p
			continue
		}
		want[w.HWND] = true
	}
	right := s.right()
	l, _ := s.restingLayout()
	rest, _ := cardTilts(f.a.settings.Tilt)
	for i, set := range d.sets {
		tilt, lift := rest, float32(1)
		if st := d.cards[set.key]; live && st != nil && st.an != nil {
			tilt, lift = st.an.tilt.Peek(), st.an.lift.Peek()
		}
		card := l.cards[i]
		for j, r := range set.stack(card, right) {
			if h := set.windows[j].HWND; want[h] {
				x, y, w, ht := s.toScreen(s.seated(card, r, lift, tilt))
				out[h] = pose{x: x, y: y, w: w, h: ht, tilt: tilt * turnSign(right)}
			}
		}
	}
	return out
}

// landingIcons returns the icons of the cards windows are flying into,
// where the strip shows them at rest, the first app's last so it is on top.
func (f *flights) landingIcons(d *display) []badge {
	s := d.strip
	if s == nil || !s.visible || d.viewW == 0 {
		return nil
	}
	right := s.right()
	l, _ := s.restingLayout()
	var out []badge
	for i, set := range d.sets {
		if !d.landingOf(set) {
			continue
		}
		card := l.cards[i]
		row := iconRow(set.stack(card, right)[0], card, len(set.apps), float32(f.a.settings.IconScale), right)
		for j := len(row) - 1; j >= 0; j-- {
			g := set.apps[j]
			if icon := f.a.media.icon(g.front()); icon != nil {
				x, y, w, h := s.toScreen(row[j])
				out = append(out, badge{app: g.app, icon: icon, at: pose{x: x, y: y, w: w, h: h}})
			}
		}
	}
	return out
}

// run plays a switch: the departing windows fly into their cards, the
// arriving ones out of theirs (from) and home. takeOff runs once the flights
// cover the real windows, land as they are drawn where they land, which runs
// sent as soon as it sent the real windows home, and done
// once they are gone. Should another switch take over mid-way, stop runs
// instead of land and done and its flights carry on from where they are.
// With fade, the departing windows fade where they are instead of flying
// into their cards; with below, the layer shows right under that window
// rather than above all. With hole, the layer stays above all and the
// flights show nowhere over that window, as if they flew under it. With
// nothing to fly, or with reduced motion, it all runs at once.
func (f *flights) run(d *display, departing, arriving []catalog.Window, from map[winapi.HWND]pose, fade bool, below, hole winapi.HWND, takeOff func(), land func(sent func()), stop, done func()) {
	scale := d.mon.Scale()
	cardShadeAt := func(p pose) shade { return cardShade(float32(p.h / scale)) }
	now := time.Now()
	air := f.airborne(d, now)
	// A window with no slot of its own in its card, as the fourth of an
	// app, shrinks into the card's front window and fades on the way.
	front := map[string]winapi.HWND{}
	want := slices.Clone(departing)
	for _, set := range d.sets {
		for _, g := range set.apps {
			front[g.app] = set.front().HWND
		}
		want = append(want, set.front())
	}
	to := f.cardPoses(d, want, false)
	// The flights are drawn in turn, the last on top: the windows, given
	// front first, go in from the back so that they overlap as on the
	// desktop and in the cards.
	var list []flight
	fg := winapi.Foreground()
	for _, w := range slices.Backward(departing) {
		st := f.a.media.still(w.HWND)
		if st == nil {
			continue
		}
		casts, app := castsShadow(w.HWND), appShadow(w)
		fl := flight{still: st.fly, hwnd: w.HWND, from: poseOf(w.Frame), shade: ownShade(casts, app, looksActive(w.HWND, fg, app), squareness(w.HWND)), casts: casts, app: app, border: float64(winapi.FrameBorder(w.HWND)), holdsShadow: true, fromOp: 1, toOp: 1}
		if target, ok := to[w.HWND]; ok {
			fl.to = target
		} else if p, ok := to[front[w.App]]; ok {
			fl.to, fl.toOp = p, 0
		} else {
			fl.to, fl.toOp = f.collapse(d, fl.from), 0
		}
		fl.toShade = cardShadeAt(fl.to)
		fl.span = f.liveSpan(fl.to.h, float64(w.Frame.H()))
		if a, ok := air[w.HWND]; ok {
			// Turned back on its way home: its real window is long gone.
			fl.span = a.span
			fl.from, fl.vel, fl.shade, fl.fromOp, fl.holdsShadow, fl.turned = a.at, a.vel, a.shade, a.op, false, true
			fl.arc = a.arc
		}
		if fade {
			// Its shadow goes with it. One already in the air comes to a
			// halt as it fades (coast, below).
			fl.to, fl.toOp, fl.toShade, fl.fadeOut = fl.from, 0, fl.shade, true
		}
		list = append(list, fl)
	}
	// The arriving windows are added last so that they fly above.
	for _, w := range slices.Backward(arriving) {
		st := f.a.media.still(w.HWND)
		home := poseOf(f.a.home(w))
		start, ok := from[w.HWND]
		var pic *ui.Bitmap
		if st != nil {
			pic = st.fly
		} else if icon := f.a.media.icon(w); icon != nil {
			// Its picture never came (a capture was asked for already, as
			// one a pointer resting on its card starts, and is not back
			// yet): its icon flies in the picture's place, rather than the
			// window appear from nowhere once the flight is done.
			pic = icon
			small := float64(iconFly)
			if start, ok := from[w.HWND]; ok {
				small = min(small, start.w, start.h)
			}
			start = pose{x: home.x + (home.w-small)/2, y: home.y + (home.h-small)/2, w: small, h: small}
			ok = true
		}
		if pic == nil {
			continue
		}
		fl := flight{still: pic, hwnd: w.HWND, from: start, to: home, shade: cardShadeAt(start), lands: true, casts: castsShadow(w.HWND), app: appShadow(w), border: float64(winapi.FrameBorder(w.HWND)), square: squareness(w.HWND), fromOp: 1, toOp: 1, span: f.liveSpan(start.h, home.h)}
		if a, aloft := air[w.HWND]; aloft {
			// Turned back on its way into its card.
			fl.span = a.span
			fl.from, fl.vel, fl.shade, fl.fromOp, fl.turned = a.at, a.vel, a.shade, a.op, true
			fl.arc = a.arc
		} else if !ok {
			// Not in a card: it grows in place.
			fl.from = pose{x: home.x + home.w*0.03, y: home.y + home.h*0.03, w: home.w * 0.94, h: home.h * 0.94}
			fl.shade, fl.fromOp, fl.fadeIn = fl.toward(fg), 0, true
			fl.span = f.liveSpan(f.collapse(d, home).h, home.h)
		}
		list = append(list, fl)
	}
	if len(list) == 0 || mygo.Theme.Preferences().ReduceMotion {
		d.dropPoses = nil
		f.endDrag(d, 0)
		f.ground(d)
		takeOff()
		land(func() {})
		done()
		return
	}
	sw := newStopwatch()
	l := f.show(d)
	sw.lap("show layer")
	l.hole = hole
	if below != 0 && winapi.IsWindow(below) {
		l.lower(below)
	} else {
		// Above the strip, which a floating strip that just came out may be.
		l.raise()
	}
	// The windows a switch before left in the air show until the new ones
	// are in their place.
	gone := l.takeLive()
	l.release()
	sw.lap("order layer")
	// Live not with a hole, which cannot clip what DWM draws.
	l.enliven(list, f.a.settings.LiveFlights && hole == 0, func(h winapi.HWND) bool { return f.a.media.still(h) != nil })
	for _, w := range gone {
		w.release()
	}
	sw.lap("app shadows, live windows")
	defer sw.report("flights: setting off")
	t := newTrip(list, f.a.flightSpan(), now)
	if debugOn {
		t.log = newTripLog(t, list, slices.Concat(departing, arriving))
	}
	finish := func() {
		if !t.to(tripDone) {
			return
		}
		if l.trip == t {
			l.release()
			l.trip, l.list, l.badges = nil, nil, nil
			l.uncut()
			l.v.redraw()
			f.hideLater(l)
		}
		done()
	}
	t.takeOff = func() {
		if !t.phase.leadsTo(tripFlying) {
			return
		}
		// A trip the layer no longer holds (drop, take-over) never takes
		// off: its displays' own shadows are unregistered and its
		// windows home, and a take-over hands its flights to the one
		// asked for meanwhile.
		if l.trip != t {
			return
		}
		if t.gated {
			t.late = true
			return
		}
		// Right before the windows go, as parking them also takes a write
		// to the disk (parking's journal).
		l.uncut()
		takeOff()
		t.log.takeOff(time.Now())
		// The windows that left took the shadows their apps draw along, so
		// the flights show them from where the windows were.
		for _, fl := range list {
			if fl.own != nil && fl.holdsShadow {
				fl.own.show(l.rect, fl.from, 1)
			}
		}
		t.to(tripFlying)
		l.lift(l.veil)
		l.v.redraw()
		// A switch asked for meanwhile takes over now that every window
		// is on the layer.
		if f.a.queued[d] != nil {
			t.stop()
		}
	}
	t.stop = func() {
		// Before take-off the real windows are still where they were, and
		// once landed they are home again: the switch after picks up as
		// this one takes off or is done (tripNext).
		if !t.to(tripStopped) {
			return
		}
		t.log.end("taken over", time.Now())
		l.badges = nil
		if t.landing {
			l.veil = nil // it was for the landing that is off
		}
		l.v.redraw()
		stop()
		f.handedOver(d)
	}
	touchDown := func() {
		// The cards cast their own shadows from the frame they arrive in, so
		// the flights into them drop theirs in that same frame.
		if !t.to(tripLanded) {
			return
		}
		for _, fl := range list {
			if fl.own != nil {
				fl.own.hide()
			}
		}
		// The real windows show their own as they come home (cut).
		land(func() {
			if l.trip != t {
				return
			}
			if t.landing && l.veil != nil {
				l.liftOnceHome(l.veil, list)
			} else {
				// Not once they are there: a cut takes as long to show as
				// most apps take to move their window.
				l.cut(list, func(fl *flight) (pose, bool) { return fl.to, fl.lands })
			}
		})
		t.log.end("landed", time.Now())
		l.v.redraw()
		after(landingDelay, finish)
	}
	t.land = func() {
		if t.landing || !t.phase.leadsTo(tripLanded) {
			return
		}
		var at []winapi.Ring
		for i := range list {
			// The line around the window stays in the veil, as the flight
			// leaves it to the real one to show.
			if fl := &list[i]; fl.lands {
				at = append(at, ringOf(fl.to, fl.border, fl.casts, fl.square, l.scale))
			}
		}
		if !t.veiled || len(at) == 0 {
			touchDown()
			return
		}
		t.landing = true
		var cards winapi.Rect
		if d.strip != nil && d.strip.visible {
			cards = d.cardColumn()
		}
		takeVeil(l.rect, at, cards, l.scale, veilIn, func(v *veil) {
			if l.trip != t || t.phase != tripArrived {
				return
			}
			if v == nil {
				touchDown()
				return
			}
			l.veil = v
			l.v.redraw()
			after(veilShown, touchDown)
		})
	}
	// Under a window that moves, or beneath another, a picture of the screen
	// would show what is no longer there.
	t.veiled = below == 0 && hole == 0
	l.list, l.trip, l.veil = list, t, nil
	var leaves []winapi.Ring
	for i := range list {
		if fl := &list[i]; fl.holdsShadow {
			leaves = append(leaves, leavingRing(fl.from, fl.shade.square, l.scale))
		}
	}
	switch {
	case len(leaves) == 0:
		l.uncut()
	case t.veiled:
		l.uncut()
		t.gated = true
		f.leavingVeil(d, leaves, func(v *veil) {
			if l.trip != t || !t.gated {
				return
			}
			open := func() {
				t.gated = false
				if t.late {
					t.takeOff()
				}
			}
			if v == nil {
				open()
				return
			}
			l.veil = v
			l.v.redraw()
			after(veilShown, open)
		})
	default:
		l.cut(list, func(fl *flight) (pose, bool) { return fl.from, fl.holdsShadow })
	}
	l.badges = f.landingIcons(d)
	l.drag = nil // a dropped card's windows fly on from where they are
	d.dropPoses = nil
	l.v.redraw()
	// Should the layer not draw, the windows still change places.
	after(takeOffDelay+t.span+flightTimeout, func() {
		// A trip the layer no longer holds (drop, take-over) is over: its
		// windows went home with its display and its handover stood down.
		if l.trip != t {
			return
		}
		if t.phase != tripDone && t.phase != tripStopped {
			debugf("flights: timed out %v", t.phase)
			t.gated = false
			t.takeOff()
			touchDown()
		}
	})
}

// liveSpan is the span of a window card pixels tall in its card and stage
// pixels on the stage, none with the setting off.
func (f *flights) liveSpan(card, stage float64) liveSpan {
	if !f.a.settings.LiveFlights {
		return liveSpan{}
	}
	return liveSpanOf(card, stage)
}

// handedOver ends the stopped switch of display d, unless another is there to
// fly its flights on. That one may wait for its stills first (media.depart):
// until it sets off they stay in the air, as they would vanish otherwise, and
// it would find their windows off the desktop to start from.
func (f *flights) handedOver(d *display) {
	if !f.a.switching(d) {
		f.ground(d)
	}
}

// ground takes the flights of display d's stopped switch away, should they
// still be there: nothing flies them on.
func (f *flights) ground(d *display) {
	l := f.layers[d.mon.Device]
	if l == nil || l.trip == nil || l.trip.phase != tripStopped {
		return
	}
	l.release()
	l.trip, l.list = nil, nil
	l.v.redraw()
	f.hideLater(l)
}

// drop destroys the layer of a display that is gone. Its windows would
// otherwise stay for the rest of the run, two whole-display windows more
// with every replug that names the display anew. A trip still on it ends
// at once: its windows are brought back in the display's going (App.
// release) and its handover acts on no display that is gone (App.live),
// so nothing it was to do is left to do, and the callbacks its timers
// still hold find no trip of the layer and change nothing.
func (f *flights) drop(device string) {
	l := f.layers[device]
	if l == nil {
		return
	}
	delete(f.layers, device)
	l.release()
	l.trip, l.list, l.badges, l.drag = nil, nil, nil, nil
	l.shown = false
	l.idle.stop()
	l.win.Destroy()
	winapi.DestroyPane(l.uhwnd)
}

// interrupt stops the switch in flight on a display, for the one asked for
// meanwhile (App.queued) to fly its windows on from where they are. One on
// another display runs its course.
func (f *flights) interrupt(d *display) {
	if l := f.layers[d.mon.Device]; l != nil && l.trip != nil {
		l.trip.stop()
	}
}

// airborne returns where the flights of a display's stopped switch are at
// now, and how fast they go.
func (f *flights) airborne(d *display, now time.Time) map[winapi.HWND]aloft {
	out := map[winapi.HWND]aloft{}
	l := f.layers[d.mon.Device]
	if l == nil || l.trip == nil || l.trip.phase != tripStopped {
		return out
	}
	fg := winapi.Foreground()
	for i := range l.list {
		fl := &l.list[i]
		p := l.trip.progress(fl, now)
		g := glideAt(p, l.trip.span)
		e := g.eased(!fl.turned)
		way := fl.arc
		way.from, way.vel = fl.arc.grown(g)
		out[fl.hwnd] = aloft{at: fl.at(g), span: fl.span, vel: fl.velocity(g), arc: way, shade: lerpShade(fl.shade, fl.toward(fg), float32(e)), op: fl.opacity(p, e)}
	}
	return out
}

// collapse is where a window with no card to land in goes: a small copy of
// it at the middle of the edge of the display its strip keeps to.
func (f *flights) collapse(d *display, p pose) pose {
	work := winapi.MonitorInfo(d.mon.Handle).Work
	w, h := p.w/6, p.h/6
	x := float64(work.Left)
	if f.a.right(d) {
		x = float64(work.Right) - w
	}
	return pose{x: x, y: float64(work.Top) + (float64(work.H())-h)/2, w: w, h: h}
}

// show puts a display's layer over the whole display: the flights go into
// and come out of the strip, which a fixed strip keeps out of the work area.
func (f *flights) show(d *display) *layer {
	l := f.layer(d)
	// The display's own record answers in the common case, when the layer
	// is out as it was placed: asking Windows (MonitorInfo) is a call the
	// card-dragging frame makes on every pointer move, for every display
	// the card is over.
	area := d.mon.Monitor
	if l.shown && l.rect != area {
		area = winapi.MonitorInfo(d.mon.Handle).Monitor
	}
	// One pixel short of the display, so that Windows never takes the
	// layer for an app in full screen.
	area.Bottom--
	// A layer still out from before the display changed its resolution or
	// scale (layerLinger, standBy) is placed again, or the flights would
	// draw at the old size.
	if l.shown && l.rect == area && l.scale == d.mon.Scale() {
		return l
	}
	l.rect, l.scale, l.shown, l.low = area, d.mon.Scale(), true, false
	l.idle.stop()
	l.win.ShowInactive()
	winapi.SetWindowPos(l.hwnd, winapi.HwndTopmost, area.Left, area.Top, area.W(), area.H(), winapi.SwpNoActivate)
	winapi.SetWindowPos(l.uhwnd, l.hwnd, area.Left, area.Top, area.W(), area.H(), winapi.SwpNoActivate|winapi.SwpShowWindow)
	return l
}

// layerLinger is how long a layer stays out, empty, once nothing shows on
// it. Showing one over a whole display holds the main thread up for some
// 10 ms, and hiding it as long: switches one after another, and a card
// dragged to and fro over the edge of two displays, would pay it every
// time, right as their frames begin.
const layerLinger = 2 * time.Second

// hideLater hides a layer once it has been empty for layerLinger, unless
// it shows something again meanwhile. While a card is dragged it waits on:
// the card may come back over its display.
func (f *flights) hideLater(l *layer) {
	after(layerLinger, func() {
		if l.list != nil || l.drag != nil || !l.shown {
			return
		}
		if f.a.cardDrag != nil {
			f.hideLater(l)
			return
		}
		l.shown, l.veil = false, nil
		l.win.Hide()
		winapi.Hide(l.uhwnd)
		l.idle.hid()
	})
}

// standBy makes a display's layer and shows it, empty, ahead of what will
// show on it; it goes again once it has been left empty for layerLinger.
// Showing a layer holds the main thread up for some 15 ms, and the first
// time some 50 ms on a 5K display, as the GPU sets its buffers up: not in
// the middle of an animation.
func (f *flights) standBy(d *display) {
	if l := f.layer(d); !l.shown {
		f.show(d)
		f.hideLater(l)
	}
}

// standByAll has the layer of every display with a strip out, for a card
// about to be dragged out of one: it may reach any of them.
func (f *flights) standByAll() {
	for _, d := range f.a.displays {
		if d.strip != nil {
			f.standBy(d)
		}
	}
}

// dragged shows the windows of a card being dragged out of display d's
// strip where they are now: on d's layer, and on that of every other
// display they reach, as they are dragged toward its strip.
func (f *flights) dragged(d *display, list []flight) {
	reach := winapi.Rect{Left: math.MaxInt32, Top: math.MaxInt32, Right: math.MinInt32, Bottom: math.MinInt32}
	for _, fl := range list {
		p := fl.from
		reach.Left, reach.Top = min(reach.Left, int32(p.x)), min(reach.Top, int32(p.y))
		reach.Right, reach.Bottom = max(reach.Right, int32(p.x+p.w)), max(reach.Bottom, int32(p.y+p.h))
	}
	for _, o := range f.a.displays {
		if o != d && !o.mon.Monitor.Intersects(reach) {
			f.clearDrag(o, 0)
			continue
		}
		if o != d && f.layers[o.mon.Device] == nil {
			continue
		}
		l := f.show(o)
		if l.low {
			l.raise()
		}
		l.hole = 0
		l.drag = list
		l.dragGen++
		// MyGo paces the layer to the display's refreshes; pointer moves
		// come many more, and the redraws they ask for coalesce into one
		// frame.
		l.v.redraw()
	}
}

// endDrag takes a dragged card's windows away: after delay on the layer
// of display d, the one it was dragged out of, and at once on the others.
// A switch may take them over meanwhile to fly them on, or a new drag
// begin.
func (f *flights) endDrag(d *display, delay time.Duration) {
	if f == nil {
		return
	}
	for _, o := range f.a.displays {
		if o != d {
			f.clearDrag(o, 0)
		}
	}
	f.clearDrag(d, delay)
}

// clearDrag takes the windows of a dragged card off display d's layer
// after delay.
func (f *flights) clearDrag(d *display, delay time.Duration) {
	l := f.layers[d.mon.Device]
	if l == nil || l.drag == nil {
		return
	}
	gen := l.dragGen
	clear := func() {
		if l.dragGen == gen && l.drag != nil {
			l.drag = nil
			l.v.redraw()
			f.hideLater(l)
		}
	}
	if delay <= 0 {
		clear()
		return
	}
	after(delay, clear)
}

func (l *layer) view() {
	if l.v == nil {
		l.v = newSurface()
	}
	c := ui.Current()
	c.Root().Style(style.Background(style.Transparent))
	l.v.drawing(l.paint)
}

func (l *layer) paint() {
	if l.framed != nil {
		// Posted, it runs once this frame is done.
		post(l.framed)
	}
	now := l.v.now
	if debugOn {
		t0 := time.Now()
		if t := l.trip; t != nil && t.phase.flown() {
			defer func() { t.stats.built(time.Since(t0)) }()
		}
		if len(l.drag) > 0 {
			// A card dragged out of a strip shows here, frame by frame.
			l.frames.frame(now, "card dragged")
			l.frames.burst("flight layer " + l.name)
			defer func() { l.frames.built(time.Since(t0)) }()
		}
	}
	for _, f := range l.drag {
		l.draw(f.still, f.from, 1, cardShade(float32(f.from.h/l.scale)), 0, 0, false, 0, 0)
	}
	l.fadeVeil(now)
	if len(l.list) == 0 || l.trip == nil {
		l.drawVeil(now, nil)
		return
	}
	t := l.trip
	if t.phase.flown() && t.phase != tripStopped && t.start.IsZero() {
		// The clock starts with the first frame that moves, so a late
		// frame cannot eat into the flight and make it jump.
		t.start = now
	}
	// p is how far the last of the flights is, and moving tells that one
	// is on its way still, before take-off and once stopped too.
	p, moving := 1.0, false
	for i := range l.list {
		q := t.progress(&l.list[i], now)
		p = min(p, q)
		moving = moving || q < 1 && !t.left(&l.list[i]).IsZero()
	}
	if moving {
		l.v.redraw()
	}
	switch t.phase {
	case tripPending:
		// The flights show where they start; once they surely cover
		// the real windows, those may go.
		t.to(tripHolding)
		after(t.hold, t.takeOff)
	case tripFlying, tripArrived, tripLanded:
		if debugOn {
			t.stats.frame(now, progress(p))
		}
		if p >= 1 && t.to(tripArrived) {
			if debugOn {
				l.reportTrip(t)
			}
			post(t.land)
		}
	}
	fg := winapi.Foreground()
	hole, cut := l.holeRect()
	type still struct {
		at     pose
		op     float32
		sh     shade
		square float32
		edge   float32
		line   bool
		pic    float32 // how opaque its still is, of op
		live   float32 // how much of it DWM draws (flight.shown)
	}
	stills := make([]still, len(l.list))
	// Where the live windows are, for what is behind them to stay out of.
	lives := make([]cover, len(l.list))
	for i := range l.list {
		f := &l.list[i]
		q := t.progress(f, now)
		g := glideAt(q, t.span)
		e := g.eased(!f.turned)
		at := f.at(g)
		t.log.drew(i, at, q, now)
		op := f.opacity(q, e)
		var sh shade
		// Under a veil the real window's shadow shows until it left, and what
		// the flight cast stays in the veil it lands under.
		casting := !t.phase.down() && (t.phase.flown() || !f.holdsShadow || l.isCut) && !(f.lands && t.landing && l.veil != nil)
		look := lerpShade(f.shade, f.toward(fg), float32(e))
		if casting {
			sh = look
			if f.holdsShadow {
				// It comes as the veil with the real one goes.
				sh = sh.faint(1 - l.veil.opacity(now))
			}
		}
		// Over its real window, a flight leaves the line around it to show;
		// on its way it draws one, thinner the nearer it is to its card.
		edge := look.line * float32(f.border/l.scale)
		if f.own != nil {
			// The app's own shadow shows the more, the nearer the flight
			// is to the window's size and place. Its window is under the
			// layer, above the hole's: none shows while there is one.
			near := 0.0
			switch {
			case !casting || cut:
			case f.lands:
				near = e
			default:
				near = 1 - e
			}
			f.own.show(l.rect, at, near*float64(op))
		}
		at, pic, under, live := f.shown(at, op)
		// A cut keeps the layer out of the line around a real window, but
		// not DWM.
		f.live.show(l.rect, at, under, !t.phase.down() && (t.phase.flown() || !f.holdsShadow))
		if live > 0 {
			lives[i] = cover{rectOf(at), op}
		}
		stills[i] = still{at, op, sh, look.square, edge, casting, pic, live}
	}
	// The veil a window leaves under is behind it too. The one it lands under
	// goes around it, over the line around the window.
	if t.phase.flown() && !t.landing {
		l.drawVeil(now, lives)
	} else {
		l.drawVeil(now, nil)
	}
	// one draws the i-th flight, op of it, in an element at ox and oy.
	one := func(i int, op, ox, oy float32) {
		s, pic := stills[i], l.list[i].still
		s.op, s.pic = s.op*op, s.pic*op
		if s.live == 0 {
			l.draw(pic, s.at, s.op, s.sh, s.square, s.edge, s.line, ox, oy)
			return
		}
		// Its shadow does not fade with its still, and the line around it is
		// in the live picture.
		l.draw(nil, s.at, s.op, s.sh, s.square, s.edge, false, ox, oy)
		if s.pic > 0 {
			l.draw(pic, s.at, s.pic, shade{}, s.square, s.edge, false, ox, oy)
		}
	}
	if !cut {
		for i, s := range stills {
			pieces := l.uncovered(s.at, lives[i+1:])
			if pieces == nil {
				one(i, 1, 0, 0)
				continue
			}
			for _, p := range pieces {
				ui.Box().Style(posRect(p.at), style.Overflow(style.Clip)).Children(func() { one(i, p.op, p.at.X, p.at.Y) })
			}
		}
	} else {
		// The flights show in the bands around the hole, each clipping
		// them to itself.
		for _, r := range around(ui.Rect{W: float32(float64(l.rect.W()) / l.scale), H: float32(float64(l.rect.H()) / l.scale)}, hole) {
			ui.Box().Style(posRect(r), style.Overflow(style.Clip)).Children(func() {
				for i, s := range stills {
					l.draw(l.list[i].still, s.at, s.op, s.sh, s.square, s.edge, s.line, r.X, r.Y)
				}
			})
		}
	}
	// The icons fade in part of the way and hold until the strip draws its own.
	iconOp := fadeEase(float32(min(max((p-iconRevealPoint)*float64(t.span)/float64(iconFade), 0), 1)))
	if iconOp > 0 {
		for _, b := range l.badges {
			x := float32((b.at.x - float64(l.rect.Left)) / l.scale)
			y := float32((b.at.y - float64(l.rect.Top)) / l.scale)
			ui.Image(b.icon).Style(pos(x, y, float32(b.at.w/l.scale), float32(b.at.h/l.scale)), style.Opacity(iconOp))
		}
	}
}

// holeRect is where the hole's window shows on the layer, in its DIPs, and
// whether the flights must stay clear of it now. It follows the window as
// it is dragged, frame by frame.
func (l *layer) holeRect() (ui.Rect, bool) {
	if l.hole == 0 || !winapi.IsWindow(l.hole) {
		return ui.Rect{}, false
	}
	r := winapi.FrameBounds(l.hole)
	if r.Empty() || !r.Intersects(l.rect) {
		return ui.Rect{}, false
	}
	k := float32(l.scale)
	return ui.Rect{
		X: float32(r.Left-l.rect.Left) / k, Y: float32(r.Top-l.rect.Top) / k,
		W: float32(r.W()) / k, H: float32(r.H()) / k,
	}, true
}

// around splits area less hole into the bands above and below the hole,
// full width, and those left and right of it; empty ones are left out.
func around(area, hole ui.Rect) []ui.Rect {
	x0, y0 := max(hole.X, area.X), max(hole.Y, area.Y)
	x1, y1 := min(hole.X+hole.W, area.X+area.W), min(hole.Y+hole.H, area.Y+area.H)
	bands := []ui.Rect{
		{X: area.X, Y: area.Y, W: area.W, H: y0 - area.Y},
		{X: area.X, Y: y1, W: area.W, H: area.Y + area.H - y1},
		{X: area.X, Y: y0, W: x0 - area.X, H: y1 - y0},
		{X: x1, Y: y0, W: area.X + area.W - x1, H: y1 - y0},
	}
	return slices.DeleteFunc(bands, func(r ui.Rect) bool { return r.W <= 0 || r.H <= 0 })
}

// reportTrip logs how evenly the flights of trip t drew, and what they
// drew: the size of the stills, and of the layer.
func (l *layer) reportTrip(t *trip) {
	px := 0
	for _, fl := range l.list {
		if fl.still != nil {
			w, h := fl.still.Size()
			px += w * h
		}
	}
	t.stats.report(fmt.Sprintf("flights: %d windows, %.1f MP of stills, layer %dx%d, low=%v hole=%v",
		len(l.list), float64(px)/1e6, l.rect.W(), l.rect.H(), l.low, l.hole != 0))
}

// eye is how far below the top of a window at at, in DIPs, the eye is that
// sees it turned (lean): level with the middle of the display, as for the
// strip's cards.
func (l *layer) eye(at pose) float32 {
	return float32((float64(l.rect.Top+l.rect.Bottom)/2 - at.y) / l.scale)
}

// sight is how far that eye is from the display, in DIPs.
func (l *layer) sight() float32 { return sight(l.rect, l.scale) }

// draw shows a window's still at a pose given in screen pixels, casting
// sh; the zero shade casts none. Its outermost edge DIPs are left out, for
// the line around the window: drawn here with line, else the real one shows
// through. Its corners are square less rounded than a card's. ox and oy are where the element it is
// drawn in sits on the layer.
func (l *layer) draw(still *ui.Bitmap, at pose, op float32, sh shade, square, edge float32, line bool, ox, oy float32) {
	x := float32((at.x-float64(l.rect.Left))/l.scale) - ox
	y := float32((at.y-float64(l.rect.Top))/l.scale) - oy
	w, h := float32(at.w/l.scale), float32(at.h/l.scale)
	// Cards turn about their outer edge: a negative tilt is a card of a
	// strip on the right, turned about its right edge.
	originX := float32(0)
	if at.tilt < 0 {
		originX = 1
	}
	turned := style.Of(style.Origin(originX, 0.5), style.Skew(0, lean(l.eye(at)-h/2, at.tilt, l.sight())), style.RotateY(at.tilt), style.Perspective(l.sight()), style.Opacity(op))
	drawStill(still, ui.Rect{X: x, Y: y, W: w, H: h}, stillRadius(h)*(1-square), sh, edge, line, turned)
}

// drawStill shows a window's still where its frame is at r, casting sh. The
// still is what is within the line around the window (winapi.Capture), so it
// goes edge DIPs within r, as thick as that line is there: every pixel is
// then where the real window has it, and nothing shrinks or grows as the one
// gives way to the other. With line, the line is drawn too; else the real
// one shows through.
//
// Without a still, only the shadow is drawn: DWM shows the window there, the
// line around it included.
func drawStill(still *ui.Bitmap, r ui.Rect, radius float32, sh shade, edge float32, line bool, turned style.Attr) {
	if still == nil {
		ui.Box().Style(posRect(r), style.Radius(radius), sh.shadow(), turned)
		return
	}
	if edge <= 0 {
		ui.Image(still).Fit(ui.FillBox).Style(posRect(r), style.Radius(radius), sh.shadow(), turned)
		return
	}
	ui.Box().Style(posRect(r), turned).Children(func() {
		ui.Image(still).Fit(ui.FillBox).Style(pos(edge, edge, r.W-2*edge, r.H-2*edge), style.Radius(max(radius-edge, 0)), sh.grown(edge).shadow())
		if line {
			ui.Box().Style(pos(0, 0, r.W, r.H), style.Radius(radius), style.BorderWidth(edge), style.BorderColor(frameLine))
		}
	})
}
