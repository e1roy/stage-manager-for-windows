package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

// hold is what has the stages to itself. A switch and the overviews each
// move windows on and off the desktop over many frames, and neither may
// begin while the other runs: a switch asked for meanwhile waits in
// App.queued, an overview asked for waits a moment (openOverviews). Only
// the one holding lets go.
type hold uint8

const (
	holdNone     hold = iota
	holdSwitch        // a switch runs; App.running is its request
	holdOverview      // overviews show, on one display or more
)

func (h hold) String() string {
	switch h {
	case holdSwitch:
		return "switch"
	case holdOverview:
		return "overview"
	}
	return "none"
}

// busy reports whether a switch or the overviews have the stages.
func (a *App) busy() bool { return a.hold != holdNone }

// take gives the stages to h, and running to the switch r it starts, if
// any.
func (a *App) take(h hold, r *switchRequest) {
	a.hold, a.running = h, r
}

// switching reports whether a switch of display d runs.
func (a *App) switching(d *display) bool {
	return a.hold == holdSwitch && a.running != nil && a.running.d == d
}

// letGo frees the stages once what held them, h, is over. One that never
// held them lets go of nothing.
func (a *App) letGo(h hold) {
	if a.hold != h {
		debugf("hold: %v lets go, but %v holds", h, a.hold)
		return
	}
	a.hold, a.running = holdNone, nil
}

// switchStage makes next the apps on a display's stage. The windows
// leaving shrink into their cards while the arriving ones grow out of
// theirs; then the real windows take over. A switch that follows the user
// elsewhere (followed), as the taskbar, Alt+Tab or a new app take them,
// has the system already showing the window they went to, often with an
// animation of its own: the leaving windows fade where they are, under
// it, rather than fly over it, and their cards slide into the strip.
func (a *App) switchStage(d *display, next []string, focus winapi.HWND, activate, followed bool) {
	a.start(&switchRequest{d: d, next: next, focus: focus, activate: activate, followed: followed})
}

// start carries out a switch request, or, while another switch runs, has it
// take over from that one.
func (a *App) start(r *switchRequest) {
	d, next, focus, activate, followed := r.d, r.next, r.focus, r.activate, r.followed
	// Not one gone since the request was queued (live, as the capture
	// callback asks): a switch on a display no longer of ours, as one
	// unplugged or given up in the settings, would act on its stale
	// stage and take the focus of a window nobody manages.
	if !a.live(d) {
		return
	}
	if a.busy() {
		// A click does not wait for the switch running to end: it takes
		// over, and the windows in the air turn where they are, as on macOS.
		// The windows that switch was to send home where a drag began
		// may still leave with this one.
		r.inherit(a.queued[d])
		if a.running != nil && a.running.d == d {
			r.inherit(a.running)
		}
		a.queued[d] = r
		a.flights.interrupt(d)
		return
	}
	sw := newStopwatch()
	a.listWindows()
	sw.lap("list windows")
	groups := a.groupsOf(d)
	// The windows of a switch that was taken over are parked, and show on
	// the flight layer on their way.
	air := a.flights.airborne(d, time.Now())
	var leaving []string
	var departing, arriving []catalog.Window
	for _, g := range groups {
		in := slices.Contains(next, g.app)
		stays := in || !a.settings.HideInactive
		for _, w := range g.windows {
			_, aloft := air[w.HWND]
			switch {
			case a.hidden(w) && (in || aloft && stays):
				arriving = append(arriving, w)
			case !stays && (aloft || !a.hidden(w)):
				departing = append(departing, w)
				if !slices.Contains(leaving, g.app) {
					leaving = append(leaving, g.app)
				}
			}
		}
	}
	if activate && focus == 0 {
		// The front-most window of the apps coming in.
		for _, g := range groups {
			if slices.Contains(next, g.app) {
				focus = g.front().HWND
				break
			}
		}
	}
	// The windows fly and land overlapping as they did on the desktop, and
	// the one activated comes in front of the others, as it does on landing.
	slices.SortStableFunc(departing, frontFirst)
	slices.SortStableFunc(arriving, func(x, y catalog.Window) int {
		switch {
		case x.HWND == y.HWND:
			return 0
		case activate && x.HWND == focus:
			return -1
		case activate && y.HWND == focus:
			return 1
		}
		return frontFirst(x, y)
	})
	if len(departing)+len(arriving) == 0 {
		r.commit(time.Now())
		if activate && focus != 0 {
			winapi.Activate(focus)
		}
		if r.desk {
			a.deskTakes(r.from, nil)
		}
		a.refresh()
		return
	}
	debugf("switch %s to %v: departing %v arriving %v focus %x activate=%v followed=%v",
		d.mon.Device, next, hwnds(departing), hwnds(arriving), focus, activate, followed)
	r.focus = focus
	a.take(holdSwitch, r)
	// The windows in the air have their stills; those on the desktop make do
	// with what they have rather than hold the flights still (media.depart).
	// Stills put away since are unpacked meanwhile.
	var grounded []winapi.HWND
	wake := hwndsOf(arriving)
	for _, w := range departing {
		if _, aloft := air[w.HWND]; aloft {
			wake = append(wake, w.HWND)
		} else {
			grounded = append(grounded, w.HWND)
		}
	}
	if !followed && (activate || focus == 0 || a.park.IsParked(focus)) {
		// Those on the desktop leave under a veil (flights.run).
		a.flights.foresee(d, slices.DeleteFunc(slices.Clone(departing), func(w catalog.Window) bool {
			_, aloft := air[w.HWND]
			return aloft
		}))
	}
	sw.lap("sort")
	sw.report("switch: starting")
	renewed := func() {
		// The end of a switch draws the strips by itself.
		if !a.busy() {
			a.redraw()
		}
	}
	a.media.depart(grounded, wake, len(air) == 0, renewed, func() {
		if !a.live(d) {
			// The display went, or Stage Manager is quitting, while the
			// stills were taken: its windows went home with it, and this
			// switch would park them again.
			debugf("switch: %s gone while capturing", d.mon.Device)
			a.flights.ground(d)
			a.letGo(holdSwitch)
			a.ended(d)
			return
		}
		sw := newStopwatch()
		defer sw.report("switch: setting the flights off")
		// The arriving windows grow out of the cards as they show now,
		// still lifted by the pointer over them.
		from := a.flights.cardPoses(d, arriving, true)
		sw.lap("card poses")
		r.commit(time.Now())
		// Fading where they are, the windows land in no card: theirs
		// come in as new cards do.
		for _, app := range leaving {
			d.landing[app] = !followed
		}
		a.arrange(d, groups, time.Now())
		if len(leaving) > 0 {
			a.reveal(d, leaving[0])
		}
		if d.strip != nil && len(departing) > 0 {
			// Hold a floating strip open so the windows visibly land, and
			// a moment longer.
			d.strip.holdOpen(a.flightSpan() + landLinger)
		}
		a.redraw()
		sw.lap("arrange")
		// The windows fade under the one the user went to, unless that
		// one has yet to come in from its card itself. They fly as if
		// under one the user holds in a drag: the layer stays above all,
		// as one under a window being dragged gets few frames, and they
		// show nowhere over it.
		var below, hole winapi.HWND
		if focus != 0 && !a.park.IsParked(focus) {
			switch {
			case followed:
				below = focus
			case !activate:
				hole = focus
			}
		}
		front := below
		if hole != 0 {
			front = hole
		}
		h := handover{a: a, d: d, departing: departing, arriving: arriving, focus: focus, activate: activate, front: front, homes: r.homes, desk: r.desk, from: r.from}
		a.flights.run(d, departing, arriving, from, followed, below, hole, h.takeOff, h.land, h.stop, h.done)
		sw.lap("flights")
	})
}

func hwndsOf(ws []catalog.Window) []winapi.HWND {
	out := make([]winapi.HWND, len(ws))
	for i, w := range ws {
		out[i] = w.HWND
	}
	return out
}

func hwnds(ws []catalog.Window) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = fmt.Sprintf("%x", w.HWND)
	}
	return out
}

// handover swaps the real windows in under the flights.
type handover struct {
	a                   *App
	d                   *display
	departing, arriving []catalog.Window
	focus               winapi.HWND
	activate            bool
	early               bool
	front               winapi.HWND // the window the others stay under
	// homes is the request's (switchRequest.homes); those taken off go.
	homes map[winapi.HWND]winapi.Rect
	// desk and from are the request's (switchRequest.desk).
	desk bool
	from winapi.HWND
}

// takeOff runs once the flights cover the windows: the leaving windows go,
// and, as Windows does, the arriving window is activated before it flies
// rather than after it lands, so its title bar does not change color on
// arrival.
func (h *handover) takeOff() {
	// Not on a display gone or no longer managed since the flights left,
	// nor once quitting: those windows went home already.
	if !h.a.live(h.d) {
		return
	}
	for _, w := range h.departing {
		h.a.park.Park(w.HWND)
		// A window dragged into the strip comes back where the drag began.
		if r, ok := h.homes[w.HWND]; ok {
			h.a.park.Rehome(w.HWND, r)
			delete(h.homes, w.HWND)
		}
	}
	if h.desk {
		h.a.deskTakes(h.from, h.departing)
	}
	if h.activate && h.focus != 0 && !winapi.IsIconic(h.focus) {
		h.early = true
		ok := winapi.Activate(h.focus)
		debugf("activate early %x ok=%v fg=%x", h.focus, ok, winapi.Foreground())
	}
}

// land brings the arriving windows home under the flights, and shows the
// cards the departing ones flew into under theirs. It runs sent as soon as
// the windows were sent off.
func (h *handover) land(sent func()) {
	clear(h.d.landing)
	// Not on a display gone or no longer managed while the flights were
	// out: its windows went home with it (App.release), and this would
	// take the animations and the focus of windows Stage Manager no
	// longer has a say over.
	if h.a.live(h.d) {
		h.a.redraw()
		var parked []winapi.HWND
		for _, w := range h.arriving {
			// Coming back from outside the desktop, a window is faded in by
			// DWM; the flight already showed it arrive.
			winapi.SetTransitionsDisabled(w.HWND, true)
			switch {
			case h.a.park.IsParked(w.HWND):
				parked = append(parked, w.HWND)
			case winapi.IsIconic(w.HWND) && !(h.activate && !h.early && w.HWND == h.focus):
				winapi.ShowNoActivate(w.HWND)
			}
		}
		// Together, so that they come home in the order they flew in, under
		// the window they stay under: they come home on top, and it goes back
		// above them in the same raise, not in one of its own that would race
		// with theirs.
		h.a.park.UnparkThen(h.front, sent, parked...)
		if h.activate && !h.early && h.focus != 0 {
			ok := winapi.Activate(h.focus)
			debugf("activate late %x ok=%v fg=%x", h.focus, ok, winapi.Foreground())
		}
		h.a.livenLater(h.arriving)
		return
	}
	sent()
}

// stop hands the switch over to the one asked for meanwhile, mid-flight:
// the windows stay parked, for it to fly on.
func (h *handover) stop() {
	clear(h.d.landing)
	h.a.letGo(holdSwitch)
	h.a.runQueued(h.d)
}

// done ends the switch once the flights are gone.
func (h *handover) done() {
	clear(h.d.landing)
	h.a.letGo(holdSwitch)
	h.a.ended(h.d)
}

// ended takes up, once a switch or the overview on display d is over, what
// waited for it: a switch asked for meanwhile, else a foreground change
// that came in.
func (a *App) ended(d *display) {
	a.refresh()
	if a.runQueued(d) {
		return
	}
	if a.fg.h != 0 && a.fg.timer == nil {
		a.fg.timer = after(10*time.Millisecond, a.settleForeground)
	}
}

// switchRequest is a switch asked for while another ran, one per display.
type switchRequest struct {
	d        *display
	next     []string
	focus    winapi.HWND
	activate bool
	followed bool
	// split is the app whose set breaks into sets of one app each as the
	// stage changes (App.split), or "".
	split string
	// homes is where windows dragged into the strip go back to, where the
	// drag began, should this switch send them off the stage. It is the
	// request's, as split is: kept on the App, one left by a switch taken
	// over by another that kept the window on the stage would send it to
	// that old place the next time it left.
	homes map[winapi.HWND]winapi.Rect
	// minimized is set for a switch that takes the stage away because a
	// window on it was minimized (minimizeTo). Such a stage is none to go
	// back to: two windows minimized in turn would bring each other back
	// for good, and never show the desktop.
	minimized bool
	// desk is set for a switch that leaves the user on the desktop, and from
	// is the window in the foreground as it was asked for (deskTakes).
	desk bool
	from winapi.HWND
	// picked is set for a switch asked for by a click on a card (pick):
	// once it commits, a click on that card takes the user back (backTo).
	picked bool
}

// inherit takes the homes of from, a request this one takes over from,
// for the windows of those it has none for.
func (r *switchRequest) inherit(from *switchRequest) {
	if from == nil || len(from.homes) == 0 {
		return
	}
	if r.homes == nil {
		r.homes = map[winapi.HWND]winapi.Rect{}
	}
	for h, home := range from.homes {
		if _, ok := r.homes[h]; !ok {
			r.homes[h] = home
		}
	}
}

// commit makes the model of the request's display what the switch asks for.
// A set of the stage breaks up only now, together with the switch that takes
// some of its apps off, so that no switch dropped or taken over leaves the
// stage in pieces, each a card of the stage.
func (r *switchRequest) commit(now time.Time) {
	if r.split != "" {
		r.d.model.Split(r.split)
	}
	left := slices.DeleteFunc(r.d.model.Stage(), func(app string) bool { return slices.Contains(r.next, app) })
	r.d.model.Switch(r.next, now)
	if r.minimized {
		r.d.model.Forget(left...)
	}
	// Any other way to the stage, the taskbar, Alt+Tab or the wallpaper,
	// ends the time a click on its card goes back: the user went on, not
	// back, and the card, clicked, shakes.
	r.d.pickedAt, r.d.picked = time.Time{}, nil
	if r.picked {
		r.d.pickedAt, r.d.picked = now, r.d.model.Stage()
	}
}

// runQueued starts a switch asked for while one ran, if any: first that of
// display first, whose windows may hold in the air for it.
func (a *App) runQueued(first *display) bool {
	q := a.queued[first]
	for i := 0; q == nil && i < len(a.displays); i++ {
		q = a.queued[a.displays[i]]
	}
	if q == nil {
		// Those of displays since gone.
		clear(a.queued)
		return false
	}
	delete(a.queued, q.d)
	a.start(q)
	return true
}

// heading is the stage a display is on its way to: that of the switch
// asked for meanwhile, else that of the switch running, which may not
// have changed the model yet.
func (a *App) heading(d *display) []string {
	for _, r := range []*switchRequest{a.queued[d], a.running} {
		if r != nil && r.d == d {
			return slices.Clone(r.next)
		}
	}
	return d.model.Stage()
}

// freshenStage takes new stills of the windows on a display's stage.
func (a *App) freshenStage(d *display) {
	var hs []winapi.HWND
	for _, g := range d.onStage {
		for _, w := range g.windows {
			if a.hidden(w) {
				continue
			}
			if st := a.media.still(w.HWND); st == nil || time.Since(st.at) > time.Second {
				hs = append(hs, w.HWND)
			}
		}
	}
	// The strip that lists the stage's own card shows the new stills in it.
	var shown func()
	if a.settings.AllStages {
		shown = a.redraw
	}
	a.media.capture(hs, false, time.Second, shown)
}

// What a card asks for.
type action int

const (
	actPick action = iota
	actJoin
	actSplit
	actClose
	actOverview // asked for by the strip's button rather than a card
	actMove     // the card was dropped in the strip of another display
	actReorder  // the card was dragged up or down its strip
	actMerge    // the card was dropped into another of its strip
	// A window of the list of the stage's windows (lineup.go), as a set
	// of its own, asks for these.
	actFront   // to come in front of the others on the stage
	actUnstage // for its app to leave the stage for the strip

	// A card's menu asks for this, to keep the windows of its app
	// together, or no longer.
	actKeepTogether
	// actCount marks the end, for the test that walks them all.
	actCount
)

// request carries out what a card asks for once the frame is built. Tests
// set App.act to see the requests instead.
func (a *App) request(act action, d *display, s *set) {
	debugf("card request %d for %q", act, s.title())
	if a.act != nil {
		a.act(act, d, s)
		return
	}
	post(func() {
		switch act {
		case actPick:
			a.pick(d, s)
		case actJoin:
			a.join(d, s)
		case actSplit:
			a.split(d, s)
		case actClose:
			a.closeApps(s)
		case actFront:
			a.bringForward(s.front())
		case actUnstage:
			a.unstage(d, s)
		case actKeepTogether:
			a.toggleKeepTogether(s)
		default:
			// One with an entry of its own (requestOverview,
			// requestMove, requestReorder, requestMerge): no card asks for it here, and
			// doing nothing rather than landing in the log hides nothing.
			debugf("card request %d has its own entry point", act)
		}
	})
}

// pick puts the apps of a card on the stage, in place of those there.
func (a *App) pick(d *display, s *set) {
	a.start(&switchRequest{d: d, next: s.names(), focus: s.front().HWND, activate: true, picked: true})
}

// backWithin is how long after a switch from a card a click on that card
// brings back the stage before (settings.StagedBack), or 0 when it never
// does: only a strip that lists the stage's card has it to click.
func (a *App) backWithin() time.Duration {
	if !a.settings.AllStages {
		return 0
	}
	return time.Duration(a.settings.StagedBack * float64(time.Second))
}

// backTo is the card a click on the stage's card brings back, the stage
// left for it, while that click goes back rather than shakes the card, or
// nil.
func (a *App) backTo(d *display, now time.Time) *set {
	back := a.backWithin()
	// The stage the click brought, still: not one the overview, a window
	// dragged off the display or apps closing made since.
	if back <= 0 || d.pickedAt.IsZero() || now.Sub(d.pickedAt) >= back || !slices.Equal(d.model.Stage(), d.picked) {
		return nil
	}
	prev := d.model.LastLeft()
	if len(prev) == 0 {
		return nil
	}
	for _, s := range d.sets {
		if !s.staged && slices.Contains(s.names(), prev[0]) {
			return s
		}
	}
	return nil
}

// requestOverview opens the overview of a display once the frame is
// built. Tests set App.act to see the request instead, with no set.
func (a *App) requestOverview(d *display) {
	if a.act != nil {
		a.act(actOverview, d, nil)
		return
	}
	post(func() { a.openOverview(d, time.Now()) })
}

// join adds the apps of a card to the stage, as dragging it there or
// Shift-clicking it does, to the stage as it will be once the switch
// running is done.
func (a *App) join(d *display, s *set) {
	next := append(a.heading(d), s.names()...)
	a.switchStage(d, next, s.front().HWND, true, false)
}

// closeApps asks every window of a card's apps to close.
func (a *App) closeApps(s *set) {
	for _, w := range s.windows {
		winapi.Close(w.HWND)
	}
	a.refreshSoon()
}

// split breaks a card into cards of one app each. The stage's own card, in a
// strip that lists every stage (settings.AllStages), keeps its front app on
// the stage, and the others leave it for cards of their own: they leave the
// stage as it will be once the switch running is done, as join and unstage
// see it, so that an app joining it meanwhile still does, and the set breaks
// up as they go (switchRequest.commit).
func (a *App) split(d *display, s *set) {
	if !s.staged {
		d.model.Split(s.key)
		a.refresh()
		return
	}
	front := slices.MinFunc(s.apps, func(x, y *group) int { return x.z - y.z })
	next := slices.DeleteFunc(a.heading(d), func(app string) bool {
		return app != front.app && slices.ContainsFunc(s.apps, func(g *group) bool { return g.app == app })
	})
	a.start(&switchRequest{d: d, next: next, activate: len(next) > 0, split: s.key})
}

// reveal scrolls the strip of display d, should its cards run past it, to
// show the card of app. A strip that lists every stage (settings.AllStages)
// sends the windows leaving the stage back to their own slots rather than to
// the one the card coming in leaves, and that may be out of sight: the strip
// scrolls to it as it does by hand, for the windows to fly into.
func (a *App) reveal(d *display, app string) {
	s := d.strip
	if s == nil || d.viewW == 0 || !a.settings.AllStages {
		return
	}
	i := slices.IndexFunc(d.sets, func(g *set) bool {
		return slices.ContainsFunc(g.apps, func(x *group) bool { return x.app == app })
	})
	if i < 0 {
		return
	}
	l, head := s.restingLayout()
	d.scroll = l.scrollTo(i, d.scroll, d.viewH, a.panel(), head)
}

// toggleKeepTogether keeps the windows of the app of a card together, or
// no longer.
func (a *App) toggleKeepTogether(s *set) {
	exe := s.front().Exe
	a.applySettings(a.settings.WithKeepTogether(exe, !a.settings.KeptTogether(exe)))
	if sw := a.settingsUI; sw != nil {
		sw.win.Update(sw.load)
	}
}

// arrange brings a display's strip and stage lists up to date with the
// model, for windows already listed.
func (a *App) arrange(d *display, groups []*group, now time.Time) {
	var present []string
	by := map[string]*group{}
	for _, g := range groups {
		present = append(present, g.app)
		by[g.app] = g
	}
	d.model.Keep(a.settings.AllStages)
	d.sets = d.sets[:0]
	for _, names := range d.model.Strip(present) {
		apps := make([]*group, len(names))
		for i, app := range names {
			apps[i] = by[app]
		}
		s := newSet(apps)
		// A strip that lists every stage has the stage's own set in it.
		s.staged = d.model.OnStage(names[0])
		d.sets = append(d.sets, s)
	}
	d.onStage = d.onStage[:0]
	for _, app := range d.model.Stage() {
		if g := by[app]; g != nil {
			d.onStage = append(d.onStage, g)
		}
	}
}
