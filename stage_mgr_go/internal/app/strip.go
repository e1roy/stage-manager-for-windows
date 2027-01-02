package app

import (
	"math"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	edgeWidth = 2 // pixels at a display's edge that reveal a floating strip
	autoHide  = 700 * time.Millisecond
	// edgeHide is autoHide for a strip that only the screen's edge brings
	// out: it was asked for, lies over the windows, and has to be gone soon
	// after the pointer.
	edgeHide = 500 * time.Millisecond
	// edgeCorner is how far, in DIPs, from the ends of a display's edge the
	// pointer there brings no strip out: it is on its way to what is in the
	// corner, Start or the menu of a maximized window.
	edgeCorner = 80
	// asideFor is how long the strip lets clicks through for the one it
	// hands on to the window below (handOn).
	asideFor = 200 * time.Millisecond
)

// strip is the window of one display's strip: transparent, above other
// windows, never activated, and letting clicks through wherever no card is.
// MyGo draws it; its place on the screen is set in physical pixels here.
type strip struct {
	a    *App
	d    *display
	win  *mygo.Window
	v    *surface
	hwnd winapi.HWND
	bar  winapi.AppBar

	rect    winapi.Rect // where the window is
	placed  bool        // the side rect is on: true on the right
	scale   float64     // the display's scale factor
	visible bool        // the window shows
	shown   bool        // the strip is in (a floating strip slides out)
	// away reports that a floating strip has slid all the way out and
	// stopped, as its last frame drew it: only then does its window hide.
	away bool

	clickThrough bool
	lastInside   time.Time
	holdUntil    time.Time
	handing      bool      // a right click between the cards is to be handed on (handOn)
	asideUntil   time.Time // it lets clicks through till then, for that click
	dragging     bool      // a card is dragged
	holding      bool      // the button went down on a card and is still down
	fullScreen   bool      // a full-screen app is on the display
	lastBar      time.Time
	wasInside    bool
	edgeSince    time.Time // when the pointer came to the strip's edge
	// preview is set while a strip that was away is out for the settings to
	// show what they change (peek), until the pointer comes to it.
	preview bool
	hits         []ui.Rect // the cards, in DIPs of the window, as last drawn
	files        fileDrag  // files dragged over it from another app
	footerHit    ui.Rect   // the band the overview's button shows in, likewise
	lineupHit    ui.Rect   // the list of the stage's windows, likewise
	// reveal is how far it has slid in or out, which the cards and the
	// list slide with; viewSize is its window's size.
	reveal   *ui.Animated
	viewSize func() ui.Size
	// keys are the keys of its cards in the order they are drawn, and
	// boxes their slots, as the layout last laid them out (layoutPass);
	// list and listed are the list of the stage's windows, laid out, and
	// those windows, and empty that no card shows.
	keys   []string
	boxes  map[string]ui.Rect
	list   lineupLayout
	listed []catalog.Window
	empty  bool
	// thumbWant is where the list last wanted DWM's pictures of its
	// windows, for them to slide with the strip.
	thumbWant map[winapi.HWND]thumbAt
	// previous is the first app of the set the stage last left, whose
	// card is marked, as the view last found it; "" for none.
	previous string
	// line is the list of the windows on the stage (lineup.go).
	line lineup
	// near is how far the overview's panel shows as the pointer comes
	// near it, 0 to 1. The poll measures it everywhere on the display,
	// where the strip lets the pointer through and so hears nothing of it.
	near float32
	// joined is whether the corner button below the strip joins its
	// panel into one button (corner.go), and footHover and footPress
	// whether the pointer is over the panel and its button down on it,
	// as the view last found them: the corner lights up with it.
	joined               bool
	footHover, footPress bool
	// glass is the panel's frosted backdrop (glass.go), and frosted
	// whether it was taken for the panel's showing now: a new one is
	// taken each time the panel comes in from out of sight.
	glass   glass
	frosted bool
	// frames measures the strip's frames while its cards move, in debug
	// runs.
	frames frameStats
}

var (
	appBarMessage uint32
	// taskbarCreated is broadcast to top-level windows when Explorer
	// starts again: the shell it brings knows no app bars, so a fixed
	// strip's band would be gone and maximized windows would cover it.
	taskbarCreated uint32
)

func newStrip(a *App, d *display) *strip {
	s := &strip{a: a, d: d, v: newSurface()}
	s.win = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:    a.tray,
		Hidden:  true,
		Width:   int(a.settings.Width),
		Height:  400,
		Content: ui.View(s.view),
	})
	s.hwnd = winapi.HWND(s.win.NativeHandle())
	s.win.OnClose(func(e *mygo.CloseEvent) {
		// Escape closes flyouts; the strip stays.
		if !e.Quitting {
			e.PreventDefault()
		}
	})
	// Layered from the start, so that letting clicks through later only
	// takes WS_EX_TRANSPARENT; the strip slides itself, without DWM's fades.
	winapi.SetLayered(s.hwnd)
	winapi.SetTransitionsDisabled(s.hwnd, true)
	if appBarMessage == 0 {
		appBarMessage = winapi.RegisterWindowMessage("Stage Manager.AppBar")
		taskbarCreated = winapi.RegisterWindowMessage("TaskbarCreated")
	}
	s.bar = winapi.AppBar{Wnd: s.hwnd, Callback: appBarMessage}
	winapi.Subclass(s.hwnd, s.message)
	s.shown = a.settings.Mode == settings.Fixed
	return s
}

// right reports whether the strip keeps to its display's right edge.
func (s *strip) right() bool { return s.a.right(s.d) }

// place puts the window where the mode and the side want it: in a band of
// the work area it reserves, or over that edge of the work area.
func (s *strip) place() {
	right := s.right()
	if s.bar.Registered() && right != s.placed {
		// The band on the other edge goes back first, so that the shell
		// does not keep both out of the work area.
		s.bar.Remove()
	}
	mon := winapi.MonitorInfo(s.d.mon.Handle)
	s.scale = mon.Scale()
	width := int32(math.Round(s.a.settings.Width * s.scale))
	var r winapi.Rect
	if s.a.settings.Mode == settings.Fixed {
		s.lastBar = time.Now()
		r = s.bar.Reserve(mon.Monitor, width, right)
		s.shown = true
	} else {
		if s.bar.Registered() {
			s.bar.Remove()
			mon = winapi.MonitorInfo(s.d.mon.Handle)
		}
		r = winapi.Rect{Left: mon.Work.Left, Top: mon.Work.Top, Right: mon.Work.Left + width, Bottom: mon.Work.Bottom}
		if right {
			r.Left, r.Right = mon.Work.Right-width, mon.Work.Right
		}
	}
	s.rect, s.placed = r, right
	debugf("strip %s placed %+v scale=%.2f shown=%v", s.d.mon.Device, r, s.scale, s.shown)
	if s.shown && !s.visible {
		s.win.ShowInactive()
		s.visible = true
	}
	s.applyBounds()
}

// applyBounds moves the window to s.rect.
func (s *strip) applyBounds() {
	r := s.rect
	z := winapi.HwndTopmost
	if s.fullScreen {
		z = winapi.HwndNoTopmost
	}
	winapi.SetWindowPos(s.hwnd, z, r.Left, r.Top, r.W(), r.H(), winapi.SwpNoActivate)
}

// message handles the shell's app bar notices.
func (s *strip) message(msg uint32, wParam, lParam uintptr) (uintptr, bool) {
	const wmEndSession = 0x0016
	if msg == wmEndSession && wParam != 0 {
		// Signing out or shutting down: windows go back before the
		// session ends, as they would on quitting.
		s.a.shutdown()
		return 0, false
	}
	if msg == taskbarCreated && taskbarCreated != 0 {
		// Explorer restarted. The strip window is unowned, so it hears the
		// broadcast even while a floating strip is hidden.
		debugf("strip %s: Explorer restarted, reserving the band again", s.d.mon.Device)
		s.bar.Forget()
		s.fullScreen = false
		post(func() {
			if !s.a.quitting && s.d.strip == s {
				s.place()
			}
		})
		return 0, false
	}
	if msg != appBarMessage || appBarMessage == 0 {
		return 0, false
	}
	switch wParam {
	case winapi.AbnPosChanged:
		// Only a real change of the taskbar or another bar needs a new
		// reservation; reserving on every notice makes the shell move the
		// taskbar around again.
		if s.a.settings.Mode == settings.Fixed && time.Since(s.lastBar) > 500*time.Millisecond {
			s.lastBar = time.Now()
			post(func() {
				if !s.a.quitting && s.d.strip == s {
					s.place()
				}
			})
		}
	case winapi.AbnFullScreenApp:
		// App bars step behind videos and games in full screen.
		s.fullScreen = lParam != 0
		post(s.applyBounds)
	}
	return 0, true
}

// poll follows the pointer: a floating strip comes out at its display's
// edge and goes once the pointer has left it, and clicks go through
// wherever no card is. While the overview shows the display's windows, the
// strip under it takes nothing.
func (s *strip) poll(cur winapi.Point, now time.Time) {
	// Out for the settings, it may lie over their window: the pointer there
	// is at a slider, not at the cards, which would take the next click and
	// keep the strip out.
	aside := s.preview && s.a.settings.Mode == settings.Floating && s.a.overSettings(cur)
	inside := s.visible && !s.d.inOverview && !aside && s.rect.Contains(cur) && s.over(cur)
	// The list of the stage's windows takes the pointer as the cards do,
	// but brings no switch: its windows are on the stage already, and are
	// left undisturbed by captures.
	onList := s.visible && !s.d.inOverview && !aside && s.rect.Contains(cur) && s.overLineup(cur)
	if inside || onList {
		s.preview = false
	}
	if inside && !s.wasInside && s.a.cardDrag == nil && !s.a.busy() {
		// The pointer reached the cards: a switch may follow, so the
		// windows on the stage get fresh stills to fly with now. Not while
		// a card is dragged over them: no switch follows that. Nor while
		// windows fly: capturing a window at full size has DWM draw it
		// whole, which holds up the frames of the flights; the switch that
		// follows takes what it lacks.
		s.a.freshenStage(s.d)
	}
	s.wasInside = inside
	s.followFiles(cur, now)
	s.handOn(cur, now)
	if s.a.settings.Mode == settings.Floating {
		m := s.d.mon.Monitor
		x0 := m.Left
		if s.placed {
			x0 = m.Right - edgeWidth
		}
		if cur.X >= x0 && cur.X < x0+edgeWidth && edgeWakes(cur.Y, m, s.scale, s.shown) {
			// Where another display lies beyond the edge, the pointer
			// crosses it on its way there: it has to rest a moment.
			if s.edgeSince.IsZero() {
				s.edgeSince = now
				debugf("strip %s: pointer at the edge, hard=%v", s.d.mon.Device, s.hardEdge(cur))
			}
			if s.hardEdge(cur) || now.Sub(s.edgeSince) > 250*time.Millisecond {
				s.lastInside = now
			}
		} else {
			s.edgeSince = time.Time{}
			// Between two cards the pointer is still at them, which
			// matters to a strip as quick to leave as an edge-only one.
			// A window dragged over a strip that is out keeps it out,
			// for the window to be dropped in.
			between := s.shown && !aside && s.edgeOnly() && s.cardBand().Contains(cur)
			if inside || onList || between || s.shown && s.a.drag != nil && s.rect.Contains(cur) {
				s.lastInside = now
			}
		}
		// A card dragged over it from another display's strip brings it
		// out, edge or not.
		if c := s.a.cardDrag; c != nil && c.aim == aimMove && c.to == s.d {
			s.lastInside = now
		}
		want := now.Sub(s.lastInside) < s.lingers() || now.Before(s.holdUntil) || s.dragging || s.restsOut()
		s.setShown(want)
		// The window hides only once the slide has stopped. Hidden while
		// it still moves, the window keeps the frame it asked for waiting
		// for the display till it shows again, and draws that frame first,
		// at the time it was asked for: the slide in starts then, seconds
		// ago, and the next frame finds it over, the strip in at once
		// whatever its speed.
		if !s.shown && s.visible && s.away {
			s.win.Hide()
			s.visible, s.preview = false, false
		}
	}
	// A press that began on a card keeps the window taking the pointer
	// until it goes up, wherever the pointer goes meanwhile: otherwise the
	// moves of a drag would go to the windows below.
	if !winapi.LeftButtonDown() {
		s.holding = false
	} else if inside || onList {
		s.holding = true
	}
	// While it shows, the window takes the pointer over its whole band, not
	// only over a card: this poll runs every 16 ms, and a press that comes
	// in the tick the pointer reaches the strip would otherwise go to the
	// window below, leaving the card unpressed and so impossible to drag.
	// While the overview shows, it takes nothing, as the cards it shows do
	// not: the overview's window is what the pointer is on.
	band := s.visible && s.shown && !s.d.inOverview && !aside && s.rect.Contains(cur)
	s.setClickThrough(!(band || inside || onList || s.dragging || s.holding) || now.Before(s.asideUntil))
	s.setJoined(s.a.joinable(s.d, now))
	s.approach(cur)
}

// edgeWakes reports whether the pointer at height y of the edge of display
// m keeps a floating strip out, or brings it out if it is not shown: then
// not near the corners.
func edgeWakes(y int32, m winapi.Rect, scale float64, shown bool) bool {
	corner := int32(0)
	if !shown {
		corner = int32(math.Round(edgeCorner * scale))
	}
	return y >= m.Top+corner && y < m.Bottom-corner
}

// approach brings the overview's panel in as the pointer nears it, from
// the stage or the cards, before it reaches the band that takes clicks.
// The taskbar is left out: the pointer passes the strip's bottom corner on
// its way to Start. A fixed strip has reserved its band out of the work
// area, so its own rectangle counts besides.
func (s *strip) approach(cur winapi.Point) {
	d := s.d
	near := float32(0)
	// Joined to the corner button, the panel reaches down over the
	// taskbar, where the pointer comes to it too.
	on := d.mon.Work.Contains(cur) || s.rect.Contains(cur) || s.joined && d.mon.Monitor.Contains(cur)
	if s.visible && s.shown && s.a.ready && !d.inOverview && d.viewW > 0 && on {
		x, y := s.toLocal(cur)
		r := footerButton(d.viewW, d.viewH, s.a.panel(), s.right())
		if s.joined {
			r = jointButton(d.viewW, d.viewH, s.a.panel())
			r.H += s.cornerHeight()
		}
		near = panelNearness(rectDist(r, x, y))
	}
	if settledNear(near, s.near) {
		return
	}
	s.near = near
	s.redrawFront()
}

// setShown slides the strip in or out. A floating one stays hidden while its
// display's app is full screen or an exception over it (autohide.go).
func (s *strip) setShown(v bool) {
	if v && s.d.autoHidden {
		return
	}
	if v == s.shown {
		return
	}
	s.shown = v
	debugf("strip %s shown=%v groups=%d covered=%v", s.d.mon.Device, v, len(s.d.sets), s.d.covered)
	if v && !s.visible {
		s.win.ShowInactive()
		s.visible = true
		s.applyBounds()
	}
	s.away = false
	// The cards slide with the strip as it is: no card draws anew.
	s.v.relayoutSoon()
	s.redrawFront()
}

// redrawFront draws the strip's overview panel and list of the stage's
// windows again, which change apart from the cards.
func (s *strip) redrawFront() { s.v.redrawRegion(stripFront) }

// redrawFronts draws the panel and the list of every strip again.
func (a *App) redrawFronts() {
	for _, d := range a.displays {
		if d.strip != nil {
			d.strip.redrawFront()
		}
	}
}

// edgeOnly reports whether only the pointer at the screen's edge brings the
// strip out.
func (s *strip) edgeOnly() bool {
	return s.a.settings.Mode == settings.Floating && s.a.settings.EdgeOnly
}

// lingers is how long the strip stays out once the pointer has left it.
func (s *strip) lingers() time.Duration {
	if s.edgeOnly() {
		return edgeHide
	}
	return autoHide
}

// restsOut reports whether a floating strip shows with no pointer on it:
// while it has cards, and no window covers them.
func (s *strip) restsOut() bool {
	return !s.edgeOnly() && !s.d.covered && s.d.waiting() > 0 && s.a.ready
}

// holdOpen has the strip out for d, for windows to be seen landing in it. One
// that only the screen's edge brings out stays hidden if it is: a switch made
// elsewhere, with Alt+Tab say, would bring it out unasked. The windows shrink
// away to the middle of its edge then, as where there is no strip
// (flights.collapse). One still on its way out turns back: the windows fly
// into its cards for as long as its window shows (flights.cardPoses), and
// would vanish as they land in it gone.
func (s *strip) holdOpen(d time.Duration) {
	if s.edgeOnly() && !s.shown && !s.visible {
		return
	}
	now := time.Now()
	s.holdUntil = now.Add(d)
	s.lastInside = now
	s.setShown(true)
}

// peek has a floating strip out for d, for the settings to show what they
// change: one that only the screen's edge brings out too, as this is asked
// for. The poll puts it away after.
func (s *strip) peek(d time.Duration) {
	if s.a.settings.Mode != settings.Floating {
		return
	}
	if until := time.Now().Add(d); until.After(s.holdUntil) {
		s.holdUntil = until
	}
	s.preview = s.preview || !s.shown
	s.setShown(true)
	// Before it draws: the panel's glass is taken in the first frame, for
	// the button the panel makes with the corner's.
	s.setJoined(s.a.joinable(s.d, time.Now()))
}

func (s *strip) setClickThrough(v bool) {
	if v == s.clickThrough {
		return
	}
	s.clickThrough = v
	debugf("strip %s clickThrough=%v hits=%v", s.d.mon.Device, v, s.hits)
	if v {
		winapi.SetExStyleBits(s.hwnd, winapi.WsExTransparent, 0)
	} else {
		winapi.SetExStyleBits(s.hwnd, 0, winapi.WsExTransparent)
	}
}

// handOn gives a right click between the cards to the window below, the
// desktop most often, whose menu the user expects there: the strip takes the
// pointer over its whole band (poll), but shows nothing there to click. It
// waits for the button to go up, and the strip's window to let go of the
// pointer with it, or the click made anew would come back here.
func (s *strip) handOn(cur winapi.Point, now time.Time) {
	if !s.handing || winapi.RightButtonDown() || winapi.Capturing() {
		return
	}
	s.handing = false
	if !s.rect.Contains(cur) || s.v.keyAt(s.v.at) != nil {
		return
	}
	s.asideUntil = now.Add(asideFor)
	s.setClickThrough(true)
	// Were the strip in the way still, the click would be handed on forever.
	if under := winapi.Root(winapi.WindowFromPoint(cur)); under != 0 && under != s.hwnd {
		debugf("strip %s: right click handed on to %x %q", s.d.mon.Device, under, winapi.ClassName(under))
		winapi.RightClick()
	}
}

// setDragging keeps the strip out and taking the pointer while a card is
// dragged.
func (s *strip) setDragging(v bool) { s.dragging = v }

// hardEdge reports whether no display lies beyond the strip's edge next
// to the point, so the pointer stops there.
func (s *strip) hardEdge(p winapi.Point) bool {
	x := p.X - 2
	if s.placed {
		x = p.X + 2
	}
	return !winapi.OnAnyMonitor(winapi.Rect{Left: x, Top: p.Y, Right: x + 1, Bottom: p.Y + 1})
}

// over reports whether a screen point is over a card, or the band of the
// overview's button: the strip takes the pointer there.
func (s *strip) over(p winapi.Point) bool {
	x, y := s.toLocal(p)
	// The hits are where the cards rest; the strip slides them.
	x -= s.revealAt()
	const slop = 6
	for _, r := range s.hits {
		if inside(r, x, y, slop) {
			return true
		}
	}
	if inside(s.footerHit, x, y, 0) {
		return true
	}
	// The lifted close button can extend beyond the resting card and its
	// slop. Use its live target in the same unshifted coordinates as the cards.
	overClose := false
	if s.shown && s.v != nil {
		s.v.visit(func(h *hit) bool {
			part, ok := h.key.(cardPart)
			overClose = ok && part.part == "close" && h.rect().Contains(ui.Point{X: x, Y: y})
			return overClose
		})
	}
	return overClose
}

// cardBand is the band of the screen the cards take, in pixels: a window
// over it covers the strip, one lower on the screen does not.
func (s *strip) cardBand() winapi.Rect {
	cards := s.d.layout.cards
	if len(cards) == 0 {
		return winapi.Rect{}
	}
	top := cards[0].Y
	bottom := cards[len(cards)-1].Y + cards[len(cards)-1].H
	b := s.toPixels(ui.Rect{Y: top, H: bottom - top})
	b.Left, b.Right = s.rect.Left, s.rect.Right
	return b
}

// under reports whether a window with this frame is over the cards, or over
// the strip at all while it has none.
func (s *strip) under(frame winapi.Rect) bool {
	band := s.cardBand()
	if band.Empty() {
		band = s.rect
	}
	return frame.Intersects(band)
}

// cardColumn is the column of the screen the cards of the display's strip
// take, in pixels, as far as one reaches toward the stage at rest or lifted,
// with its shadow; empty without a strip. A floating strip that is hidden has
// its where it comes out.
func (d *display) cardColumn() winapi.Rect {
	s := d.strip
	if s == nil || s.rect.Empty() || s.scale <= 0 {
		return winapi.Rect{}
	}
	const shadow = 8
	all := s.rectToLocal(s.rect)
	rest, _ := cardTilts(s.a.settings.Tilt)
	reach, _ := turnedCard(max(all.W-stripPadLeft-stripPadRight, 40)*cardHoverLift, 0, rest, s.sight())
	r := ui.Rect{W: min(stripPadLeft+reach+shadow, all.W), H: all.H}
	if s.placed {
		r = mirror(r, all)
	}
	return s.toPixels(r)
}

// toScreen converts a rectangle in DIPs of the strip window to pixels on
// the screen. With toLocal and toPixels it is where the strip's DIPs and
// the screen's pixels meet (AGENTS.md, 坐标): nothing else scales by hand.
func (s *strip) toScreen(r ui.Rect) (x, y, w, h float64) {
	return float64(s.rect.Left) + float64(r.X)*s.scale, float64(s.rect.Top) + float64(r.Y)*s.scale,
		float64(r.W) * s.scale, float64(r.H) * s.scale
}

// eye is the height, in DIPs of the strip window, of the eye that sees the
// cards turned (lean): the middle of the display, as for the flight layer
// and the overview, whose windows the cards become.
func (s *strip) eye() float32 {
	return float32((s.d.eye() - float64(s.rect.Top)) / s.scale)
}

// sight is how far the cards are seen from, in DIPs.
func (s *strip) sight() float32 { return sight(s.d.mon.Monitor, s.scale) }

// eye is the height of the middle of the display on the screen, in pixels.
func (d *display) eye() float64 {
	return float64(d.mon.Monitor.Top+d.mon.Monitor.Bottom) / 2
}

// toLocal converts a point on the screen, in pixels, to DIPs of the strip
// window: toScreen the other way.
func (s *strip) toLocal(p winapi.Point) (x, y float32) {
	return float32(float64(p.X-s.rect.Left) / s.scale), float32(float64(p.Y-s.rect.Top) / s.scale)
}

// rectToLocal converts a rectangle on the screen, in pixels, to DIPs of
// the strip window.
func (s *strip) rectToLocal(r winapi.Rect) ui.Rect {
	x, y := s.toLocal(winapi.Point{X: r.Left, Y: r.Top})
	return ui.Rect{X: x, Y: y, W: float32(float64(r.W()) / s.scale), H: float32(float64(r.H()) / s.scale)}
}

// toPixels is toScreen rounded to whole pixels outward, so that the pixels
// cover all of r however its edges fall between them.
func (s *strip) toPixels(r ui.Rect) winapi.Rect {
	x, y, w, h := s.toScreen(r)
	return winapi.Rect{Left: int32(math.Floor(x)), Top: int32(math.Floor(y)), Right: int32(math.Ceil(x + w)), Bottom: int32(math.Ceil(y + h))}
}

func (s *strip) close() {
	s.dropThumbs()
	s.bar.Remove()
	winapi.Unsubclass(s.hwnd)
	s.win.Destroy()
}
