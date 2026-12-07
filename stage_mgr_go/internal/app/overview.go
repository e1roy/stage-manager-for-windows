package app

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// The overview opens and closes about as briskly as Mission Control.
	overviewTime = 420 * time.Millisecond
	// How dark the desktop goes behind the windows spread out.
	overviewDim = 0.45
	// The close button in the top right corner of the window under the
	// pointer: at least this tall, and this at most, in DIPs, else in
	// proportion to the window so that it reads on any size of it.
	overviewCloseSize = 40
	overviewCloseMax  = 76
	// The windows spread over the work area this far in from its edges,
	// further at the bottom, for the icons and titles under the last row,
	// and this far apart, in DIPs. The gap between rows has room for the
	// icons and, under the pointer, a window's title.
	overviewMargin = 44
	overviewBottom = 72
	overviewGapX   = 36
	overviewGapY   = 60
	// How long the overview waits for frames it does not get before it
	// carries on: the windows it parked must not stay away.
	overviewTimeout = 1500 * time.Millisecond
	// How long a switch running may hold up the overview asked for meanwhile.
	overviewWait = 2 * time.Second
)

var (
	// overviewShade is the shadow of a window spread out, in DIPs.
	overviewShade = shade{ambient: 0.12, ambientBlur: 14, key: 0.36, keyBlur: 30, keyY: 12, keyInset: 4}
	// ringColor outlines the window under the pointer, as macOS does.
	ringColor = style.RGBA(10, 132, 255, 0.95)
	// closeRed is the red of a Windows title bar's close button, which the
	// overview's takes under the pointer; at rest the block is dark and
	// translucent, so that it does not draw the eye from the windows.
	closeRed  = style.RGB(216, 42, 32)
	closeRest = style.RGBA(28, 28, 30, 0.55)
)

// accent is the color the overview's buttons take under the pointer: the
// user's, or the blue of the ring. outlined reports whether it outlines
// them, which the user may turn off for the borders they had.
func (a *App) accent() (c style.Color, outlined bool) {
	if a.settings.Accent == settings.AccentNone {
		return ringColor, false
	}
	if len(a.settings.Accent) == 7 {
		if n, err := strconv.ParseUint(a.settings.Accent[1:], 16, 32); err == nil {
			return style.RGBA(uint8(n>>16), uint8(n>>8), uint8(n), 1), true
		}
	}
	return ringColor, true
}

// overviewPhase is where an overview is on its course:
//
//	hidden → shooting → showing → holding → opening → open → closing → landing → landed → hidden
//
// Until it opens (shooting, showing, holding) no window has left the
// desktop or the strip, and it ends by simply hiding (overview.abort).
// Once open, it closes the way it came, even when cut short: from opening
// or open it closes, and closing gives way to landing, at the end of its
// move or on a timeout. The phases are in that order, and the code relies
// on it (closing).
type overviewPhase uint8

const (
	ovHidden   overviewPhase = iota
	ovShooting               // the stills of its windows are being taken
	ovShowing                // it shows every window where it is, before its first frame is drawn
	ovHolding                // that frame is drawn: once surely on the screen, the real windows may go
	ovOpening                // the windows it covers are parked; it flies out of the stage and the cards
	ovOpen                   // spread out, waiting for the user
	ovClosing                // flying home, or into the cards
	ovLanding                // arrived: the real windows are due back (overview.land)
	ovLanded                 // they are back, and the cards show; it hides a moment later
)

// overviewNext lists the phases each phase may give way to.
var overviewNext = [...][]overviewPhase{
	ovHidden:   {ovShooting},
	ovShooting: {ovShowing, ovHidden},
	ovShowing:  {ovHolding, ovHidden},
	ovHolding:  {ovOpening, ovHidden},
	ovOpening:  {ovOpen, ovClosing},
	ovOpen:     {ovClosing},
	ovClosing:  {ovLanding},
	ovLanding:  {ovLanded},
	ovLanded:   {ovHidden},
}

func (p overviewPhase) String() string {
	return [...]string{"hidden", "shooting", "showing", "holding", "opening", "open", "closing", "landing", "landed"}[p]
}

// leadsTo reports whether an overview in phase p may move on to q.
func (p overviewPhase) leadsTo(q overviewPhase) bool {
	return int(p) < len(overviewNext) && slices.Contains(overviewNext[p], q)
}

// opened reports whether the windows it covers have left for it: it can
// only close the way it came.
func (p overviewPhase) opened() bool { return p >= ovOpening }

// closing reports whether it is on its way back, or back.
func (p overviewPhase) closing() bool { return p >= ovClosing }

// moving reports whether its windows are on the move.
func (p overviewPhase) moving() bool { return p == ovOpening || p == ovClosing }

// live reports whether it takes the pointer and the keyboard.
func (p overviewPhase) live() bool { return p == ovOpening || p == ovOpen }

// to moves o on to phase q, if its course leads there from where it is.
func (o *overview) to(q overviewPhase) bool {
	if !o.phase.leadsTo(q) {
		debugf("overview: no way from %v to %v", o.phase, q)
		return false
	}
	o.phase = q
	return true
}

// ovTile is a window in the overview and the course it is on, in pixels of
// the screen.
type ovTile struct {
	w     catalog.Window
	ov    *overview // the overview it shows in
	name  string    // its app's
	still *ui.Bitmap
	icon  *ui.Bitmap
	// origin is where the window showed as the overview opened: on the
	// desktop, where the overview parks it for as long as it shows (parks),
	// or in its card.
	origin   pose
	originOp float32
	originSh shade
	parks    bool
	slot     pose // where it shows spread out
	// The move it is on.
	from, to     pose
	fromOp, toOp float32
	fromSh, toSh shade
	home         bool // it closes onto the desktop rather than into a card
	// closing is set once its close button asked the window to close: the
	// tile fades out and takes the pointer no more.
	closing bool
}

// at is where t shows e of the way, eased, how opaque and with what shadow.
func (t *ovTile) at(e float64) (pose, float32, shade) {
	return lerpPose(t.from, t.to, e), t.fromOp + (t.toOp-t.fromOp)*float32(e), lerpShade(t.fromSh, t.toSh, float32(e))
}

// overview spreads out every window of one display at once, side by side
// over the dimmed desktop, as Mission Control does on macOS: the windows on
// the stage and those of the strip's cards fly out to their places. A click
// on one puts its app on the stage, as a click on its card does, and every
// window flies to where that leaves it; a click elsewhere, Escape, or going
// to another window sends them all back. It runs as a switch does, the app
// busy meanwhile, and parks the windows it takes off the desktop, so that
// they come back should it end unexpectedly. A display keeps one
// (display.ov): Win+Tab opens one on every display at once, as Task View
// does, and what closes one closes them all.
type overview struct {
	a      *App
	win    *mygo.Window
	hwnd   winapi.HWND
	d      *display // the display it shows, until it hides
	groups []*group // that display's apps as it opened
	rect   winapi.Rect
	scale  float64
	tiles  []ovTile // front first; drawn the other way round
	phase  overviewPhase
	start  time.Time // when the move began: its first frame, zero until drawn
	// spread is how far it is out, from 0 as it opens to 1 spread out: how
	// dark the desktop is and how much the icons show.
	spreadFrom, spreadTo float32
	badges               []badge     // the icons of the cards windows close into
	prev                 winapi.HWND // the window in front as it opened
	focus                winapi.HWND // the window activated as it closes
	gen                  int         // counts its courses, for timers to tell theirs
	frames               frameStats  // as it opens or closes, for the debug log
	pace                 pacer       // its frames as it opens or closes
}

func newOverview(a *App) *overview {
	o := &overview{a: a}
	// Focusable, it takes the keyboard for Escape, and closes as another
	// window is activated: MyGo dismisses a focusable flyout that loses the
	// activation, as it dismisses a menu, and OnClose takes that for the
	// user going elsewhere.
	o.win = mygo.NewFlyout(mygo.FlyoutOptions{Tray: a.tray, Hidden: true, Focusable: true, Width: 400, Height: 400, Content: ui.View(o.view)})
	o.hwnd = winapi.HWND(o.win.NativeHandle())
	o.win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		e.PreventDefault()
		post(func() {
			// The overview of another display taking the keyboard dismisses
			// this one the same way, and is no reason to close: they show
			// as one, Win+Tab opening each in turn.
			if fg := winapi.Foreground(); fg != o.hwnd && a.overviewWindow(fg) {
				return
			}
			a.closeOverviews(nil)
		})
	})
	winapi.SetTransitionsDisabled(o.hwnd, true)
	return o
}

// overviewWindow reports whether h is the window of an overview: made or
// showing, so that one still opening counts.
func (a *App) overviewWindow(h winapi.HWND) bool {
	if h == 0 {
		return false
	}
	for _, d := range a.displays {
		if o := d.ov; o != nil && o.hwnd == h {
			return true
		}
	}
	return false
}

// overviewOf returns the overview of display d, made the first time it
// opens there.
func (a *App) overviewOf(d *display) *overview {
	if d.ov == nil {
		d.ov = newOverview(a)
	}
	return d.ov
}

// overviews returns the overviews showing, one per display.
func (a *App) overviews() []*overview {
	var out []*overview
	for _, d := range a.displays {
		if o := d.ov; o != nil && o.phase != ovHidden {
			out = append(out, o)
		}
	}
	return out
}

// anyOverview reports whether an overview shows on any display.
func (a *App) anyOverview() bool {
	return slices.ContainsFunc(a.displays, func(d *display) bool {
		return d.ov != nil && d.ov.phase != ovHidden
	})
}

// overviewDone frees the stages once the last overview is gone, and takes up what
// waited for it on display d.
func (a *App) overviewDone(d *display) {
	if a.anyOverview() {
		return
	}
	a.letGo(holdOverview)
	a.ended(d)
}

// closeOverviews sends back the windows of every overview, as Task View
// closes on every display as one. With pick, the app of its window goes on
// the stage of the display showing it, as a click on its card does; the
// others go back as they were.
func (a *App) closeOverviews(pick *ovTile) {
	for _, d := range a.displays {
		o := d.ov
		if o == nil || o.phase == ovHidden {
			continue
		}
		t := pick
		if t != nil && t.ov != o {
			t = nil
		}
		o.close(t)
	}
}

// openOverview spreads out the windows of display d, asked for at asked.
func (a *App) openOverview(d *display, asked time.Time) {
	a.openOverviews([]*display{d}, asked)
}

// openOverviews spreads out the windows of the displays given, an overview
// on each, as Windows' Task View does on every display at once.
func (a *App) openOverviews(ds []*display, asked time.Time) {
	if a.quitting || !a.ready {
		return
	}
	var want []*display
	for _, d := range ds {
		if !a.live(d) || d.strip == nil {
			continue
		}
		if d.ov != nil && d.ov.phase != ovHidden {
			continue
		}
		want = append(want, d)
	}
	if len(want) == 0 {
		return
	}
	if a.busy() {
		// A switch is on its way: the overview waits for it a moment.
		if time.Since(asked) < overviewWait {
			after(100*time.Millisecond, func() { a.openOverviews(want, asked) })
		}
		return
	}
	a.windows = a.cat.Windows()
	debugf("overviews open on %d displays", len(want))
	for _, d := range want {
		a.openOverviewOn(d)
	}
}

// openOverviewOn starts the overview of display d, its windows' stills being
// taken meanwhile.
func (a *App) openOverviewOn(d *display) {
	groups := a.groupsOf(d)
	a.arrange(d, groups, time.Now())
	var stage []catalog.Window
	for _, g := range d.onStage {
		stage = append(stage, g.windows...)
	}
	slices.SortStableFunc(stage, frontFirst)
	ws := stage
	for _, s := range d.sets {
		// The stage's own card, in a strip that lists it, has windows
		// counted above.
		if !s.staged {
			ws = append(ws, s.windows...)
		}
	}
	if len(ws) == 0 {
		debugf("overview %s: no windows", d.mon.Device)
		return
	}
	o := a.overviewOf(d)
	if !o.to(ovShooting) {
		return
	}
	a.take(holdOverview, nil)
	o.gen++
	o.d, o.groups, o.tiles = d, groups, nil
	// The windows on the desktop fly out from where they are: they get
	// fresh stills, at the size they show.
	var shoot []winapi.HWND
	for _, w := range ws {
		a.media.icon(w)
		st := a.media.still(w.HWND)
		if !a.hidden(w) && (st == nil || time.Since(st.at) > time.Second) {
			shoot = append(shoot, w.HWND)
		}
	}
	gen := o.gen
	a.media.capture(shoot, true, 250*time.Millisecond, func() {
		if o.gen == gen && o.d == d {
			o.begin(ws)
		}
	})
}

// begin shows the overview, every window where it is now, for it to take
// off from.
func (o *overview) begin(ws []catalog.Window) {
	a, d := o.a, o.d
	if !a.live(d) || d.strip == nil {
		o.to(ovHidden)
		o.d = nil
		a.overviewDone(d)
		return
	}
	mon := winapi.MonitorInfo(d.mon.Handle)
	o.scale = d.mon.Scale()
	// Over the work area and the strip, which a fixed one keeps out of it;
	// the taskbar stays, as the Dock does.
	area := mon.Work
	if s := d.strip; s.visible {
		area = winapi.Rect{
			Left: min(area.Left, s.rect.Left), Top: min(area.Top, s.rect.Top),
			Right: max(area.Right, s.rect.Right), Bottom: max(area.Bottom, s.rect.Bottom),
		}
	}
	if area == mon.Monitor {
		// One pixel short of the display, so that Windows never takes it
		// for an app in full screen.
		area.Bottom--
	}
	o.rect = area
	fg := winapi.Foreground()
	// An overview opened a moment ago on another display may be in front:
	// the window the user was in is the one it remembers.
	for _, x := range a.displays {
		if s := x.ov; s != nil && s != o && s.hwnd == fg {
			fg = s.prev
		}
	}
	o.prev, o.focus = catalog.RootOwner(fg), 0
	front := map[string]winapi.HWND{}
	for _, s := range d.sets {
		for _, g := range s.apps {
			front[g.app] = s.front().HWND
		}
	}
	cards := a.flights.cardPoses(d, ws, true)
	k := float32(o.scale)
	items := make([]overviewItem, len(ws))
	o.tiles = make([]ovTile, len(ws))
	for i, w := range ws {
		t := ovTile{w: w, ov: o, name: a.cat.Name(w), icon: a.media.cachedIcon(w), originOp: 1}
		if st := a.media.still(w.HWND); st != nil {
			t.still = st.fly
			if t.still == nil {
				t.still = st.card
			}
		}
		if !a.hidden(w) {
			t.origin, t.parks = poseOf(w.Frame), true
			t.originSh = ownShade(castsShadow(w.HWND), w.HWND == fg && winapi.HasActiveFrame(w.HWND))
		} else if p, ok := cards[w.HWND]; ok {
			t.origin, t.originSh = p, cardShade(float32(p.h/o.scale))
		} else {
			// Behind the three a card shows, it comes out of the card's
			// front window, fading in.
			if p, ok := cards[front[w.App]]; ok {
				t.origin = p
			} else {
				t.origin = a.flights.collapse(d, poseOf(a.home(w)))
			}
			t.originOp = 0
		}
		home := a.home(w)
		x, y, pw, ph := o.local(t.origin)
		items[i] = overviewItem{w: float32(home.W()) / k, h: float32(home.H()) / k, cx: x + pw/2, cy: y + ph/2}
		o.tiles[i] = t
	}
	work := mon.Work
	slots := layoutOverview(ui.Rect{
		X: float32(work.Left-o.rect.Left)/k + overviewMargin,
		Y: float32(work.Top-o.rect.Top)/k + overviewMargin,
		W: float32(work.W())/k - 2*overviewMargin,
		H: float32(work.H())/k - overviewMargin - overviewBottom,
	}, items, overviewGapX, overviewGapY)
	for i := range o.tiles {
		t := &o.tiles[i]
		t.slot = o.screen(slots[i])
		t.from, t.fromOp, t.fromSh = t.origin, t.originOp, t.originSh
		t.to, t.toOp, t.toSh = t.slot, 1, overviewShade
	}
	o.to(ovShowing)
	o.start = time.Time{}
	o.spreadFrom, o.spreadTo, o.badges = 0, 1, nil
	debugf("overview %s: %d windows over %v", d.mon.Device, len(o.tiles), area)
	place := func() {
		winapi.SetWindowPos(o.hwnd, winapi.HwndTopmost, area.Left, area.Top, area.W(), area.H(), winapi.SwpNoActivate)
	}
	// Placed again once shown: moving onto a display of another scale,
	// the window is resized for it.
	place()
	o.win.Show()
	place()
	if winapi.Foreground() != o.hwnd {
		winapi.Activate(o.hwnd)
	}
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	o.win.Invalidate()
	gen := o.gen
	after(overviewTimeout, func() {
		// It never drew: rather than leave an invisible window over the
		// desktop, it gives up.
		if o.gen == gen && o.phase == ovShowing {
			debugf("overview: timed out showing")
			o.abort()
		}
	})
}

// takeOff parks the windows the overview covers once it shows them where
// they are, blanks the strip's cards, which it shows too, and sets off.
func (o *overview) takeOff() {
	a, d := o.a, o.d
	if a.quitting || !o.to(ovOpening) {
		return
	}
	for _, t := range o.tiles {
		if t.parks {
			a.park.Park(t.w.HWND)
		}
	}
	d.inOverview = true
	a.redraw()
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	o.win.Invalidate()
}

// eased is how far, eased, the overview is through its move at now.
func (o *overview) eased(now time.Time) float64 {
	switch {
	case o.phase == ovOpen || o.phase == ovLanding || o.phase == ovLanded:
		return 1
	case !o.phase.opened() || o.start.IsZero():
		return 0
	}
	return flightEase(min(float64(now.Sub(o.start))/float64(overviewTime), 1))
}

func (o *overview) spread(e float64) float32 {
	return o.spreadFrom + (o.spreadTo-o.spreadFrom)*float32(e)
}

// close sends the windows back. With pick, its app comes onto the stage
// in place of those there, as a click on its card puts it, and each window
// flies to where that leaves it: onto the desktop, or into its card. With
// none, everything goes back as it was.
func (o *overview) close(pick *ovTile) {
	a, d := o.a, o.d
	if d == nil || o.phase == ovHidden || o.phase.closing() {
		return
	}
	if !o.phase.opened() {
		// Nothing took off yet.
		o.abort()
		return
	}
	now := time.Now()
	e := o.eased(now)
	for i := range o.tiles {
		t := &o.tiles[i]
		t.from, t.fromOp, t.fromSh = t.at(e)
	}
	o.spreadFrom, o.spreadTo = o.spread(e), 0
	o.focus = 0
	var left []string
	if pick != nil {
		o.focus = pick.w.HWND
		if !d.model.OnStage(pick.w.App) {
			left = d.model.Stage()
			d.model.Switch(d.model.SetOf(pick.w.App), now)
			a.arrange(d, o.groups, now)
			// The cards take their new places now, blank, so that those
			// the windows fly into are there as they land, rather than
			// slide in after.
			a.redraw()
		}
	} else if fg := winapi.Foreground(); fg == o.hwnd || fg == 0 {
		// Back to where the user was, unless they went elsewhere meanwhile.
		o.focus = o.prev
	}
	debugf("overview %s closes, pick %v, stage %v", d.mon.Device, pick != nil, d.model.Stage())
	var into []catalog.Window
	for i := range o.tiles {
		t := &o.tiles[i]
		if t.closing && winapi.IsWindow(t.w.HWND) {
			// It did not close, or not yet (it may be asking to save):
			// it goes back as the others do.
			t.closing = false
		}
		if t.closing {
			t.home = false
			continue
		}
		t.home = !a.settings.HideInactive || d.model.OnStage(t.w.App)
		if !t.home {
			into = append(into, t.w)
		}
	}
	if len(into) > 0 && d.strip != nil {
		// A floating strip comes out for the windows to land in.
		// The flights are spread out for about overviewTime and land after
		// landingDelay: hold the strip out while the last of them shows,
		// as a switch does (flightSpan).
		d.strip.holdOpen(overviewTime + landLinger)
	}
	if len(left) > 0 {
		a.reveal(d, left[0])
	}
	cards := a.flights.cardPoses(d, into, false)
	front := map[string]winapi.HWND{}
	for _, s := range d.sets {
		for _, g := range s.apps {
			front[g.app] = s.front().HWND
		}
	}
	for i := range o.tiles {
		t := &o.tiles[i]
		if t.closing {
			// Gone: it stays out of sight where it was.
			t.to, t.toOp, t.toSh = t.from, 0, t.fromSh
			continue
		}
		t.toOp = 1
		if t.home {
			t.to, t.toSh = poseOf(a.home(t.w)), ownShade(castsShadow(t.w.HWND), t.w.HWND == o.focus)
			continue
		}
		p, ok := cards[t.w.HWND]
		if !ok {
			// No slot of its own in its card: it shrinks into the card's
			// front window, fading.
			p, ok = cards[front[t.w.App]]
			t.toOp = 0
		}
		if !ok {
			p = a.flights.collapse(d, t.from)
		}
		t.to, t.toSh = p, cardShade(float32(p.h/o.scale))
	}
	o.badges = a.flights.landingIcons(d)
	o.to(ovClosing)
	o.start = time.Time{}
	o.gen++
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	o.win.Invalidate()
	gen := o.gen
	after(overviewTime+overviewTimeout, func() {
		if o.gen == gen && o.phase == ovClosing {
			debugf("overview: timed out closing")
			o.to(ovLanding)
			o.land()
		}
	})
}

// land brings home the windows that close onto the desktop, under their
// tiles, the one picked in front, and lets the cards show again under
// theirs; the overview hides a moment later, once those are drawn.
func (o *overview) land() {
	a, d := o.a, o.d
	if a.quitting || !o.to(ovLanded) {
		return
	}
	order := slices.Clone(o.tiles)
	slices.SortStableFunc(order, func(x, y ovTile) int {
		switch {
		case x.w.HWND == o.focus:
			return -1
		case y.w.HWND == o.focus:
			return 1
		}
		return frontFirst(x.w, y.w)
	})
	var back []winapi.HWND
	var came []catalog.Window
	for _, t := range order {
		if t.home && a.park.IsParked(t.w.HWND) {
			// The overview showed it arrive; DWM would fade it in again.
			winapi.SetTransitionsDisabled(t.w.HWND, true)
			back = append(back, t.w.HWND)
			came = append(came, t.w)
		}
	}
	a.park.Unpark(back...)
	focus := o.focus
	if focus == 0 && winapi.Foreground() == o.hwnd {
		// The overview must not hide with the keyboard: Windows would hand
		// it to the next window down, which may be a parked one.
		focus = winapi.ShellWindow()
		if len(back) > 0 {
			focus = back[0]
		}
	}
	if focus != 0 && winapi.IsWindow(focus) && !a.park.IsParked(focus) {
		ok := winapi.Activate(focus)
		debugf("overview: activate %x ok=%v", focus, ok)
	}
	d.inOverview = false
	a.redraw()
	a.livenLater(came)
	gen := o.gen
	after(landingDelay, func() {
		if o.gen != gen {
			return
		}
		o.to(ovHidden)
		o.d, o.tiles, o.badges = nil, nil, nil
		// One last, empty frame, so that it never shows these again.
		// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
		o.win.Invalidate()
		after(50*time.Millisecond, func() {
			if o.phase == ovHidden {
				o.win.Hide()
			}
		})
		a.overviewDone(d)
	})
}

// abort sends everything back at once, as the display it shows changes or
// it never draws.
func (o *overview) abort() {
	a, d := o.a, o.d
	switch {
	case o.phase == ovHidden || o.phase == ovLanding || o.phase == ovLanded:
		return
	case !o.phase.opened():
		// Nothing left the desktop yet, nor the strip: it only goes, and
		// the keyboard back where it was.
		o.gen++
		o.to(ovHidden)
		o.d, o.tiles = nil, nil
		if winapi.Foreground() == o.hwnd && o.prev != 0 && winapi.IsWindow(o.prev) {
			winapi.Activate(o.prev)
		}
		o.win.Hide()
		a.overviewDone(d)
		return
	}
	o.close(nil)
	o.to(ovLanding)
	o.land()
}

// local converts a pose in pixels of the screen to DIPs of the window.
func (o *overview) local(p pose) (x, y, w, h float32) {
	k := o.scale
	return float32((p.x - float64(o.rect.Left)) / k), float32((p.y - float64(o.rect.Top)) / k), float32(p.w / k), float32(p.h / k)
}

// screen converts a rectangle in DIPs of the window to a pose on the screen.
func (o *overview) screen(r ui.Rect) pose {
	k := o.scale
	return pose{x: float64(o.rect.Left) + float64(r.X)*k, y: float64(o.rect.Top) + float64(r.Y)*k, w: float64(r.W) * k, h: float64(r.H) * k}
}

func (o *overview) view() {
	c := ui.Current()
	c.Root().Style(style.Background(style.Transparent))
	if o.d == nil || len(o.tiles) == 0 {
		return
	}
	now := c.Now()
	if debugOn && o.phase.moving() {
		t0 := time.Now()
		p := 0.0
		if !o.start.IsZero() {
			p = min(float64(now.Sub(o.start))/float64(overviewTime), 1)
		}
		o.frames.frame(now, progress(p))
		defer func() { o.frames.built(time.Since(t0)) }()
	}
	if o.phase == ovShowing {
		// The windows show where they are; once that is surely on the
		// screen, the real ones may go.
		o.to(ovHolding)
		gen := o.gen
		after(takeOffDelay, func() {
			if o.gen == gen {
				o.takeOff()
			}
		})
	}
	if o.phase.moving() {
		// The strips under it draw too, as under the flight layer
		// (App.paintStrips): the cards take their new places meanwhile.
		post(o.a.paintStrips)
		// The clock starts with the first frame that moves, so a late
		// frame cannot eat into the move and make it jump.
		if o.start.IsZero() {
			o.start = now
		}
		if now.Sub(o.start) < overviewTime {
			o.pace.frame(o.win)
		} else if o.phase == ovOpening {
			o.frames.report(fmt.Sprintf("overview %s opens, %d windows", o.d.mon.Device, len(o.tiles)))
			o.to(ovOpen)
			for i := range o.tiles {
				t := &o.tiles[i]
				t.from, t.fromOp, t.fromSh = t.to, t.toOp, t.toSh
			}
			o.spreadFrom = o.spreadTo
		} else {
			o.frames.report(fmt.Sprintf("overview %s closes, %d windows", o.d.mon.Device, len(o.tiles)))
			o.to(ovLanding)
			post(o.land)
		}
	}
	e := o.eased(now)
	spread := o.spread(e)
	live := o.phase.live()
	// TODO(mygo 1.0): c.Shortcut is gone: use ui.Shortcut(mods, key, func() { … })
	if live && c.Shortcut(0, ui.KeyEscape) {
		post(func() { o.a.closeOverviews(nil) })
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, h := c.Size()
	// TODO(mygo 1.0): .Background(style.RGBA(0, 0, 0, overviewDim*spread)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	bg := ui.Box().Key("dim").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Background(style.RGBA(0, 0, 0, overviewDim*spread))).Size(w, h)
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if live && bg.Clicked() {
		post(func() { o.a.closeOverviews(nil) })
	}
	// Front first, drawn the other way round; the window picked flies
	// home above the others.
	picked := -1
	for i := len(o.tiles) - 1; i >= 0; i-- {
		if o.phase.closing() && o.tiles[i].w.HWND == o.focus {
			picked = i
			continue
		}
		o.drawTile(&o.tiles[i], e, spread, live)
	}
	if picked >= 0 {
		o.drawTile(&o.tiles[picked], e, spread, live)
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if o.phase.closing() {
		// The cards' icons come in over the second half, to be in place as
		// the cards show.
		op := float32(min(max(e*2-1, 0), 1))
		for _, b := range o.badges {
			x, y, bw, bh := o.local(b.at)
			// TODO(mygo 1.0): .Left(x) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Top(y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Opacity(op) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Image(b.icon).Key("badge:"+b.app).Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.Opacity(op)).Size(bw, bh)
		}
	}
}

// drawTile draws a window of the overview e of the way through its move,
// spread out as far as spread says; live, it takes the pointer.
func (o *overview) drawTile(t *ovTile, e float64, spread float32, live bool) {
	at, op, sh := t.at(e)
	x, y, w, h := o.local(at)
	// TODO(mygo 1.0): .Left(x) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	el := ui.Box().Key(t.w.HWND).Style(style.Position(style.Absolute), style.Left(x), style.Top(y)).Size(w, h)
	live = live && !t.closing
	hovered := false
	if live {
		// TODO(mygo 1.0): .Cursor is an attribute now: put s.Cursor(…) in the element's Style, given a signal or a function of the state
		el = el.Cursor(style.CursorPointer)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		hovered = el.Hovered()
		el.OnClick(func() {
			post(func() { o.a.closeOverviews(t) })
		})
	}
	ring, lift := float32(0), float32(1)
	if hovered {
		ring, lift = 1, 1.025
	}
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	ring = el.AnimateTo("ring", ring, fadeQuick)
	lift = el.AnimateTo("lift", lift, ui.Snappy)
	// A window asked to close shrinks a little as it fades away.
	gone := el.AnimateTo("gone", b2f(t.closing), fadeQuick)
	op *= 1 - gone
	lift *= 1 - 0.08*gone
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	// TODO(mygo 1.0): a transform's origin is an attribute in 1.0 (s.Origin(x, y), fractions of the box, its center when not set)
	el.TransformOrigin(0.5, 0.5).Scale(lift, lift)
	closer := el.AnimateTo("closer", b2f(hovered), fadeQuick)
	// Cards turn about their outer edge: a negative tilt is a card of a
	// strip on the right, turned about its right edge.
	originX := float32(0)
	if at.tilt < 0 {
		originX = 1
	}
	radius := tileRadius(h)
	iconSize := min(max(h*0.2, 26), 48)
	el.Children(func() {
		var pane ui.Element
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t.still != nil {
			// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			pane = ui.Image(t.still).Fit(ui.FillBox).Key("still").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Radius(radius)).Size(w, h)
		} else {
			// No still: a frosted pane with the app's icon, as its card shows it.
			// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			pane = frosted(ui.Column().Key("pane").Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Radius(radius)).Size(w, h)).Style(style.Align(style.Center), style.Justify(style.Center))
			pane.Children(func() {
				if t.icon != nil {
					sz := min(h*0.32, 72)
					ui.Image(t.icon).Size(sz, sz).Style(style.Opacity(0.9))
				}
			})
		}
		// TODO(mygo 1.0): .Opacity(op) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): 3D transforms are attributes in 1.0 (s.Perspective)
		// TODO(mygo 1.0): 3D transforms are attributes in 1.0 (s.RotateY), with s.Perspective
		sh.cast(pane).TransformOrigin(originX, 0.5).RotateY(at.tilt).Perspective(cardPerspective).Style(style.Opacity(op))
		if ring > 0.01 {
			// TODO(mygo 1.0): .Radius(radius + 3) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Opacity(ring * op) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Key("ring").Style(style.Position(style.Absolute), style.Left(-3), style.Top(-3), style.Radius(radius+3), style.BorderWidth(3), style.BorderColor(ringColor), style.Opacity(ring*op)).Size(w+6, h+6)

		}
		if live && closer > 0.01 {
			o.closeButton(t, w, h, closer*op)
		}
		// The app's icon sits on the bottom edge of its windows spread out,
		// and its title shows under the one the pointer is on.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if t.icon != nil && t.still != nil {
			// TODO(mygo 1.0): .Left((w - iconSize) / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Top(h - iconSize*0.6) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Opacity(spread * op) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Image(t.icon).Key("icon").Style(style.Position(style.Absolute), style.Left((w-iconSize)/2), style.Top(h-iconSize*0.6), style.Opacity(spread*op)).Size(iconSize, iconSize)
		}
		if ring > 0.01 {
			title := t.w.Title
			if title == "" {
				title = t.name
			}
			// TODO(mygo 1.0): .Top(h + iconSize*0.4 + 6) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Key("title").Style(style.Position(style.Absolute), style.Left(-80), style.Top(h+iconSize*0.4+6), style.Align(style.Center), style.Justify(style.Center), style.Opacity(ring*spread)).Size(w+160, 26).
				Children(func() {
					// TODO(mygo 1.0): .MaxWidth(w + 160) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(title).Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(white), style.MaxLines(1), style.MaxWidth(w+160), style.Background(pillColor), style.Padding(4, 10), style.Radius(12))
				})
		}
	})
}

// tileRadius rounds the corners of a window h DIPs tall spread out in the
// overview, as Windows rounds a window's; its close button keeps within
// them.
func tileRadius(h float32) float32 { return max(min(h*0.03, 10), 3) }

// closeButton draws the button in the top right corner of tile t, w by h
// DIPs, that closes its window: the block of a title bar's close button,
// as wide as the bar is tall, dark and translucent until the pointer sets
// it on it, when it turns the red Windows turns it. It shows only on the
// window under the pointer, so that the windows spread out stay as
// uncluttered as Mission Control's.
func (o *overview) closeButton(t *ovTile, w, h, op float32) {
	height := min(max(min(h, w)*0.2, overviewCloseSize), overviewCloseMax)
	width := min(height*1.3, w*0.4)
	// Flush with the corner, rounded as the window it covers is at its
	// top right, so that it never shows outside it.
	corner := tileRadius(h)
	// TODO(mygo 1.0): .Left(w - width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	btn := ui.Box().Key("close").Style(style.Position(style.Absolute), style.Left(w-width), style.Top(0), style.Cursor(style.CursorPointer)).Size(width, height).
		Label(o.a.tr().CloseWindow)
	btn.OnClick(func() {
		gen := o.gen
		post(func() {
			if o.gen == gen {
				o.closeWindow(t)
			}
		})
	})
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hot := btn.AnimateTo("hot", b2f(btn.Hovered()), fadeQuick)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	press := btn.AnimateTo("press", 1-0.12*b2f(btn.Pressed()), ui.Snappy)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	bg := closeRest.Mix(closeRed, hot).Mix(style.RGB(0, 0, 0), 0.12*b2f(btn.Pressed()))
	// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	// TODO(mygo 1.0): a transform's origin is an attribute in 1.0 (s.Origin(x, y), fractions of the box, its center when not set)
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	btn.Radius(0, corner, 0, 3).Background(bg).TransformOrigin(0.5, 0.5).Scale(press, press).Style(ui.LiveOpacity(op))
	// An X of two bars crossed at the middle. Children are placed in the
	// padding box, inside any border, so they center in what it leaves.
	bar, thick := min(height, width)*0.55, max(height*0.1, 2)
	btn.Children(func() {
		for i, deg := range []float32{45, -45} {
			// TODO(mygo 1.0): .Left((width - bar) / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Top((height - thick) / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Radius(thick / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Key(i).Style(style.Position(style.Absolute), style.Left((width-bar)/2), style.Top((height-thick)/2), style.Radius(thick/2), style.Background(white)).Size(bar, thick).
				TransformOrigin(0.5, 0.5).Rotate(deg)
		}
	})
}

// closeWindow asks the window of tile t to close, as its close button
// does, and fades the tile out. The overview stays open; should the window
// not close (it may ask to save first), it goes back with the others as
// the overview closes.
func (o *overview) closeWindow(t *ovTile) {
	if !o.phase.live() || t.closing {
		return
	}
	debugf("overview: close %x %q", t.w.HWND, t.w.Title)
	t.closing = true
	winapi.Close(t.w.HWND)
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	o.win.Invalidate()
}
