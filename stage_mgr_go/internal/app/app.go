// Package app is Stage Manager: the stage of each display, the strip beside it,
// and the hand-over of apps between the two. Everything here runs on
// MyGo's main thread; captures and timers come back to it through post.
package app

import (
	"log"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/i18n"
	"github.com/e1roy/stage_manager_for_windows/internal/parking"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/stage"
	"github.com/e1roy/stage_manager_for_windows/internal/update"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo"
)

// post runs fn on the main thread without waiting for it.
func post(fn func()) { go mygo.RunOnMain(timed(fn)) }

// after runs fn on the main thread once d has passed.
func after(d time.Duration, fn func()) *time.Timer {
	fn = timed(fn)
	return time.AfterFunc(d, func() { mygo.RunOnMain(fn) })
}

// group is the windows one app has on one display, front-most first, or
// one window alone when its app's windows are split.
type group struct {
	app     string
	name    string // the app's name
	windows []catalog.Window
	z       int // where its front window is among the display's apps, 0 in front
}

func (g *group) front() catalog.Window { return g.windows[0] }

// label is what a card calls the group: its app, or for a window that has
// a card of its own, that window, as the cards of an app's windows would
// otherwise all read the same.
func (g *group) label() string {
	if w := g.front(); w.Split() && w.Program != "" {
		return w.Title
	}
	return g.name
}

// set is a card of the strip: the apps that go on and off the stage
// together, one or more.
type set struct {
	key  string   // the card's identity: its first app
	apps []*group // in the order they came on the stage
	// windows are what the card shows, front first: the front window of
	// each app, so that every app shows, then the others. The ones shown
	// are in z-order.
	windows []catalog.Window
	// staged tells the card is that of the apps on the stage, which a strip
	// that lists every stage (settings.AllStages) keeps in its slot, as a ghost.
	staged bool
}

// newSet makes the card of apps, given in the order they came.
func newSet(apps []*group) *set {
	s := &set{key: apps[0].app, apps: apps}
	byZ := slices.Clone(apps)
	slices.SortStableFunc(byZ, func(x, y *group) int { return x.z - y.z })
	for _, g := range byZ {
		s.windows = append(s.windows, g.windows[0])
	}
	for _, g := range byZ {
		s.windows = append(s.windows, g.windows[1:]...)
	}
	// Those the card shows overlap as they do on the desktop, so that the
	// windows flying out of the card and home keep their order all the way.
	slices.SortStableFunc(s.stacked(), frontFirst)
	return s
}

// frontFirst orders windows by their place in the z-order.
func frontFirst(x, y catalog.Window) int { return x.Z - y.Z }

func (s *set) front() catalog.Window { return s.windows[0] }

// stacked are the windows the card shows, front first.
func (s *set) stacked() []catalog.Window { return s.windows[:min(len(s.windows), maxStacked)] }

// names are the apps of a set, as it goes on the stage.
func (s *set) names() []string {
	out := make([]string, len(s.apps))
	for i, g := range s.apps {
		out[i] = g.app
	}
	return out
}

// title is what a card's label says.
func (s *set) title() string {
	out := make([]string, len(s.apps))
	for i, g := range s.apps {
		out[i] = g.label()
	}
	return strings.Join(out, " + ")
}

// waiting counts the cards of apps off the stage: those a click brings on
// it, as the strip may list the stage's own card too.
func (d *display) waiting() int {
	n := 0
	for _, s := range d.sets {
		if !s.staged {
			n++
		}
	}
	return n
}

// display is one monitor, its stage and its strip.
type display struct {
	mon     winapi.Monitor
	model   stage.Display
	strip   *strip
	sets    []*set // the strip's cards, top first
	onStage []*group
	covered bool // a window on the stage covers the cards (floating mode)
	// autoHidden is whether the foreground is a full-screen app on this
	// display or an exception over its cards, which hides its strip
	// (autohide.go).
	autoHidden bool
	// refill is set when the apps on the stage closed and left it empty,
	// for the apps there before them to come back.
	refill bool

	cards  map[string]*cardState // per set key, what a card remembers between frames
	scroll float32
	layout stripLayout // as the view last laid the cards out
	viewW  float32
	viewH  float32
	// landing lists the apps whose windows are still flying into their
	// cards.
	landing map[string]bool
	// dropPoses is where the windows of a card dropped on the stage were
	// let go, for their flight home.
	dropPoses map[winapi.HWND]pose
	// inOverview is set while the overview shows the display's windows:
	// the strip's cards are out there, and show nothing in the strip.
	inOverview bool
	// ov spreads out this display's windows (overview.go), made the first
	// time it opens here. Win+Tab opens one per display at once.
	ov *overview
	// flashAt is when the overview's button was last clicked: the strip's
	// panel and the corner button joined to it flash together.
	flashAt time.Time
	// pickedAt is when a click on a card last brought picked, its apps, to
	// the stage, or zero when a switch since came some other way: while they
	// are still the stage, within settings.StagedBack of it, a click on that
	// card, now the stage's, brings back the stage before (backTo).
	pickedAt time.Time
	picked   []string
}

// App is Stage Manager.
type App struct {
	settings settings.Settings
	store    settings.Store
	cat      *catalog.Catalog
	park     *parking.Service
	media    *media

	// grouping is the settings the catalog tells the windows of an app
	// apart by. It catches up with settings only as the stages are renamed
	// to match, between switches: see regroup.
	grouping settings.Settings
	// restage lists the displays whose stage regroup changed, for their
	// windows to come and go as it now says, one switch at a time.
	restage []*display

	displays []*display // primary first
	windows  []catalog.Window
	// free are the windows of the exceptions, which no stage or strip knows
	// of (listWindows).
	free []catalog.Window
	seen map[winapi.HWND]time.Time // when a window was first listed
	lost map[winapi.HWND]time.Time // when a window was first seen off every display, unparked

	ready bool // the first stage is set
	// hold is what has the stages to itself (switch.go): a switch, the
	// overviews, or nothing; running is the switch's request while it is a
	// switch, and nil otherwise.
	hold     hold
	running  *switchRequest
	quitting bool
	// queued is, per display, a switch asked for while one runs, to take
	// over from it.
	queued map[*display]*switchRequest

	refreshTimer *time.Timer
	coverTimer   *time.Timer
	fg           struct {
		h     winapi.HWND
		tries int
		timer *time.Timer
		prev  winapi.HWND
	}
	// closed is the window that last closed or hid on a stage, and when.
	closed struct {
		h  winapi.HWND
		d  *display
		at time.Time
	}
	unhook   func()
	stopPoll chan struct{}
	// A native minimize is asynchronous: hold its stage identity until the
	// window has returned from iconic state and can be parked.
	minimizing map[winapi.HWND]*minimizeTarget
	// calm is the windows on a stage whose minimize and restore
	// animations are off, for as long as they stay there (syncCalm).
	calm map[winapi.HWND]bool
	// calmShared is calm for the minimize-button hook, which runs on a
	// thread of its own: a copy, replaced whole, never changed.
	calmShared atomic.Pointer[map[winapi.HWND]bool]
	// unhookMinButton gives the minimize button back to Windows (events.go).
	unhookMinButton  func()
	unhookWinDesktop func()
	// unhookWinTab gives Win+Tab back to Task View, while the overview
	// has it (events.go).
	unhookWinTab func()
	// exceptionKey is the shortcut for exceptions as registered, or "", and
	// exceptionKeyTaken whether Windows refused it. While the settings record
	// another, recordingKey, it is let go (events.go).
	exceptionKey      string
	exceptionKeyTaken bool
	recordingKey      bool

	// drag is the window the user is moving, if any.
	drag *drag
	// cardDrag is the card dragged out of a strip, if any (carddrag.go).
	cardDrag *cardDrag
	// peek is the shell's window for a peek at a taskbar thumbnail, while
	// it shows one, and taskbar where the pointer was last over a taskbar.
	peek    winapi.HWND
	taskbar taskbarPoint
	// aim is the taskbar whose buttons the minimize-button hook takes
	// clicks on (peek.go).
	aim taskbarAim
	// hint is the window over a hot corner (corner.go); made the first
	// time the pointer nears one.
	hint *cornerHint
	// again is the displays whose overviews open once more as soon as the
	// ones closing are gone (reopen).
	again []*display
	// notice tells what the shortcut for exceptions did (notice.go); made
	// the first time it does something.
	notice *notice
	// cornerFree caches winapi.TaskbarCornerFree for the pointer's poll,
	// as of cornerChecked.
	cornerFree    bool
	cornerChecked time.Time

	// act, when set, receives what the cards ask for instead of App.
	act func(action, *display, *set)

	tray       *mygo.Tray
	trayIcon   []byte
	sysLang    i18n.Lang // the language of Windows, for settings that follow it
	settingsUI *settingsWindow
	flights    *flights
	// latest is a release newer than the one running, found by
	// checkUpdate (update.go), and published the newest release it has
	// found at all, newer or not, for the about pane to show; checking is
	// set while a check is on its way, and checkFailed after the last one
	// could not reach GitHub; dotted and dotIcon are the red dot on the
	// tray icon and in its menu.
	latest      update.Release
	published   update.Release
	checking    bool
	checkFailed bool
	dotted      []byte
	dotIcon     *mygo.MenuIcon
	// panelUntil is when the strips stop showing the overview's panel
	// after the settings sized it.
	panelUntil time.Time
}

// Options configure Start.
type Options struct {
	DataDir  string
	TrayIcon []byte // PNG
}

// Start sets Stage Manager up. Call it once the app is ready, on the main thread.
func Start(o Options) *App {
	tameHeap()
	a := &App{
		store:      settings.NewStore(o.DataDir),
		cat:        catalog.New(),
		park:       parking.New(o.DataDir),
		media:      newMedia(),
		seen:       map[winapi.HWND]time.Time{},
		lost:       map[winapi.HWND]time.Time{},
		queued:     map[*display]*switchRequest{},
		minimizing: map[winapi.HWND]*minimizeTarget{},
		calm:       map[winapi.HWND]bool{},
		trayIcon:   o.TrayIcon,
		sysLang:    i18n.FromLANGID(winapi.UILanguage()),
	}
	a.settings = a.store.Load()
	a.sayControls()
	a.media.apply(a.settings)
	a.media.arrived = func() {
		for _, o := range a.overviews() {
			o.fillStills()
		}
	}
	a.grouping = a.settings.Clone()
	a.cat.Splits = func(exe string) bool { return a.grouping.Splits(exe) }
	// Windows a crashed run left off the desktop come back first.
	logToFile(o.DataDir)
	a.park.Logf = debugf
	a.park.Recover()
	watchMainThread(o.DataDir)
	a.setUpTray()
	a.startUpdateChecks()
	a.flights = newFlights(a)
	a.syncDisplays()
	a.hookEvents()
	a.startPolling()
	mygo.Screen.OnDisplaysChanged(func() { after(300*time.Millisecond, a.displaysChanged) })
	// Quitting closes every window, which the strips only allow once
	// shutdown has begun; it puts every window back first.
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.shutdown() })
	mygo.App.OnQuit(a.shutdown)
	// Let app bars take their room, and Windows re-maximize windows into
	// what is left, before the first stage is measured.
	after(400*time.Millisecond, a.initStage)
	ticker := time.NewTicker(1500 * time.Millisecond)
	refresh := timed(a.refresh)
	go func() {
		for range ticker.C {
			mygo.RunOnMain(refresh)
		}
	}()
	return a
}

// managed reports whether Stage Manager arranges the windows of a display.
func (a *App) managed(d *display) bool {
	return a.settings.DisplayEnabled(d.mon.Device)
}

// live reports whether work begun for display d, back on the main thread
// after a capture, a timer or a flight, may still act on it: Stage Manager
// is not quitting, d is still one of the displays rather than one unplugged
// meanwhile, and it is managed. Each of those sends d's windows home, so
// work that went on would park them again with nobody to bring them back.
func (a *App) live(d *display) bool {
	return !a.quitting && slices.Contains(a.displays, d) && a.managed(d)
}

// right reports whether a display's strip keeps to its right edge rather
// than the left one, where macOS keeps it.
func (a *App) right(d *display) bool {
	return a.settings.SideOf(d.mon.Device) == settings.Right
}

func (a *App) displayByDevice(dev string) *display {
	for _, d := range a.displays {
		if d.mon.Device == dev {
			return d
		}
	}
	return nil
}

func (a *App) displayByHandle(h winapi.HMONITOR) *display {
	for _, d := range a.displays {
		if d.mon.Handle == h {
			return d
		}
	}
	return nil
}

// home returns where a window shows when it is on the stage.
func (a *App) home(w catalog.Window) winapi.Rect {
	if r, ok := a.park.Home(w.HWND); ok {
		x, y := r.Left+w.Frame.Left-w.Rect.Left, r.Top+w.Frame.Top-w.Rect.Top
		return winapi.Rect{Left: x, Top: y, Right: x + w.Frame.W(), Bottom: y + w.Frame.H()}
	}
	return w.Frame
}

// displayOf returns the display a window belongs to.
func (a *App) displayOf(w catalog.Window) *display {
	return a.displayByHandle(winapi.MonitorFromRect(a.home(w)))
}

// listed is the window of handle h as the catalog last listed it, and
// whether it listed one: one that closed, or was never listed, did not.
// Its owner's root is what a dialog is known by (catalog.RootOwner).
func (a *App) listed(h winapi.HWND) (catalog.Window, bool) {
	i := slices.IndexFunc(a.windows, func(w catalog.Window) bool { return w.HWND == h })
	if i < 0 {
		return catalog.Window{}, false
	}
	return a.windows[i], true
}

// stagedOn is the display whose stage w's app is on, or nil. The one way
// to ask, so that "on the stage" means the same everywhere.
func (a *App) stagedOn(w catalog.Window) *display {
	if d := a.displayOf(w); d != nil && a.managed(d) && d.model.OnStage(w.App) {
		return d
	}
	return nil
}

// hidden reports whether a window is off the desktop: parked. Minimized
// windows are not among those Stage Manager arranges; only the overview
// lists them (catalog.All), and tells them by Iconic.
func (a *App) hidden(w catalog.Window) bool { return a.park.IsParked(w.HWND) }

// exempt reports whether a window is one of an exception (the Exceptions
// tab's companions), listed or not: an always-on-top game never is.
func (a *App) exempt(h winapi.HWND) bool { return a.settings.Companion(a.cat.Exe(h)) }

// listWindows lists the windows again. The one way to, so that those of the
// exceptions stay out of everything Stage Manager does with windows: they
// have no card, are never captured or parked, and stay on the desktop as
// the stages come and go. Only the overview, which shows every window, takes
// a still of them and parks them for as long as it is open.
func (a *App) listWindows() { a.sortOut(a.cat.Windows()) }

// sortOut tells the windows Stage Manager arranges from the exceptions'.
func (a *App) sortOut(ws []catalog.Window) {
	a.windows, a.free = nil, nil
	for _, w := range ws {
		if a.settings.Companion(w.Exe) {
			a.free = append(a.free, w)
		} else {
			a.windows = append(a.windows, w)
		}
	}
}

// letFree brings home the windows of exceptions that are still parked, as
// those of an app made one while it was in the strip.
func (a *App) letFree() {
	var hs []winapi.HWND
	for _, w := range a.free {
		if a.hidden(w) {
			hs = append(hs, w.HWND)
		}
	}
	if len(hs) > 0 {
		a.park.Unpark(hs...)
	}
}

// groupsOf groups the windows of a display by app, in z-order.
func (a *App) groupsOf(d *display) []*group {
	var out []*group
	by := map[string]*group{}
	for _, w := range a.windows {
		if a.displayOf(w) != d {
			continue
		}
		g := by[w.App]
		if g == nil {
			g = &group{app: w.App, name: a.cat.Name(w), z: len(out)}
			by[w.App] = g
			out = append(out, g)
		}
		g.windows = append(g.windows, w)
	}
	return out
}

func showing(a *App, g *group) bool {
	return slices.ContainsFunc(g.windows, func(w catalog.Window) bool { return !a.hidden(w) })
}

// newDisplay is a display for monitor m, its maps made: the one way to make
// one, for syncDisplays and the tests alike.
func newDisplay(m winapi.Monitor) *display {
	return &display{mon: m, cards: map[string]*cardState{}, landing: map[string]bool{}}
}

// syncDisplays matches the displays and their strips to the monitors.
func (a *App) syncDisplays() {
	mons := winapi.Monitors()
	var next []*display
	for _, m := range mons {
		d := a.displayByDevice(m.Device)
		if d == nil {
			d = newDisplay(m)
		}
		d.mon = m
		next = append(next, d)
	}
	for _, d := range a.displays {
		if !slices.Contains(next, d) && d.strip != nil {
			// The display is gone: its windows come back, onto the
			// displays that remain.
			a.release(d)
			d.strip.close()
			d.strip = nil
			// So does its overview: a flyout of a display that no longer
			// exists would stay a window for the rest of the run, and one
			// more with every replug. Destroyed, it takes no timer with
			// it: those it left check the window before they draw on it.
			if o := d.ov; o != nil {
				if o.phase != ovHidden {
					o.abort()
				}
				o.idle.stop()
				o.win.Destroy()
				d.ov = nil
			}
		}
		// And so does its flight layer, strip or not.
		if !slices.Contains(next, d) {
			a.flights.drop(d.mon.Device)
			// A switch still flying on it ends here: its trip was dropped
			// with the layer, and nothing of it is left to let go of the
			// stages, which every switch after would wait on forever.
			// Its windows went home with the display (release), and the
			// requests queued for other displays run next (ended).
			if a.hold == holdSwitch && a.running != nil && a.running.d == d {
				a.letGo(holdSwitch)
				a.ended(d)
			}
		}
	}
	a.displays = next
	for _, d := range a.displays {
		if a.managed(d) {
			if d.strip == nil {
				if a.ready {
					// A display Stage Manager starts arranging while it runs keeps
					// the app in front there on its stage.
					d.model.Init(a.frontApp(d), time.Now())
				}
				d.strip = newStrip(a, d)
				// The flight layer is made, and shown once, now rather
				// than in the middle of a switch.
				a.flights.standBy(d)
			}
			d.strip.place()
		} else if d.strip != nil {
			// Its overview, if it shows, goes first: the windows it covers
			// come back before the strip that shows them is gone.
			if o := d.ov; o != nil && o.phase != ovHidden {
				o.abort()
			}
			a.release(d)
			d.strip.close()
			d.strip = nil
		}
	}
	// App bars change the work areas.
	for _, d := range a.displays {
		d.mon = winapi.MonitorInfo(d.mon.Handle)
	}
	// Which hooks are wanted depends on which displays are managed.
	a.syncHooks()
}

// frontApp returns the front-most app showing on a display, or "".
func (a *App) frontApp(d *display) string {
	a.listWindows()
	for _, g := range a.groupsOf(d) {
		if showing(a, g) {
			return g.app
		}
	}
	return ""
}

// release brings back the parked windows of a display Stage Manager stops
// arranging, and forgets its stage.
func (a *App) release(d *display) {
	// Together, in the order they were in, front first.
	var hs []winapi.HWND
	for _, w := range a.windows {
		if a.park.IsParked(w.HWND) && a.displayOf(w) == d {
			hs = append(hs, w.HWND)
		}
	}
	a.park.Unpark(hs...)
	d.model.Init("", time.Now())
	d.sets, d.onStage = nil, nil
}

// rescueOffscreen brings the windows the displays hardly show back onto the
// nearest one, as an app that placed itself wrong leaves them, and returns
// how many it moved. Parked windows, and their dialogs, are off the desktop
// on purpose and stay.
func (a *App) rescueOffscreen() int {
	n := 0
	for _, h := range a.cat.Movable() {
		if a.park.IsParked(h) || a.park.IsParked(catalog.RootOwner(h)) || winapi.IsZoomed(h) {
			continue
		}
		frame := winapi.FrameBounds(h)
		if !winapi.MostlyOffscreen(frame) {
			continue
		}
		if bringOnScreen(h, frame) {
			n++
		}
	}
	if n > 0 {
		a.refreshSoon()
	}
	return n
}

// lostGrace is how long a window may stay off every display, unparked,
// before it is brought back: longer than a window coming home takes to get
// there, as its app may answer the move late.
const lostGrace = 3 * time.Second

// rescueLost brings back onto the nearest display the windows that stay
// wholly off every display without being parked. No app means to leave a
// window where nobody can reach it: it is one Stage Manager lost track of,
// as one a journal could not bring home after a run that ended
// unexpectedly, or one its app put back where it was parked.
func (a *App) rescueLost(now time.Time) {
	lost := map[winapi.HWND]time.Time{}
	for _, w := range a.windows {
		h := w.HWND
		if a.park.IsParked(h) || a.park.IsParked(catalog.RootOwner(h)) || winapi.IsZoomed(h) || winapi.OnAnyMonitor(w.Frame) {
			continue
		}
		since, ok := a.lost[h]
		if !ok {
			since = now
			debugf("lost %x %q at %v, unparked", h, w.Title, w.Frame)
		}
		if now.Sub(since) < lostGrace {
			lost[h] = since
			continue
		}
		debugf("lost %x %q off every display", h, w.Title)
		bringOnScreen(h, w.Frame)
	}
	a.lost = lost
}

// bringOnScreen moves window h, whose visible frame is frame, as little as
// it takes onto the nearest display. It fits the frame, not the invisible
// borders around it. A window lost off the desktop may well be one whose
// app hangs, so the move is sent off without waiting for it: the next
// refresh sees where it went.
func bringOnScreen(h winapi.HWND, frame winapi.Rect) bool {
	to, r := winapi.FitOnScreen(frame), winapi.WindowRect(h)
	debugf("rescue %x %q from %v to %v", h, winapi.Title(h), frame, to)
	return winapi.MoveAsync(h, r.Left+to.Left-frame.Left, r.Top+to.Top-frame.Top)
}

func (a *App) displaysChanged() {
	if a.quitting {
		return
	}
	// The overviews' windows go back to where they were measured from.
	for _, o := range a.overviews() {
		o.abort()
	}
	a.syncDisplays()
	a.refresh()
}

// initStage puts on each display's stage the app the user is in, or the
// front-most app showing there, and parks the others.
func (a *App) initStage() {
	a.listWindows()
	now := time.Now()
	fg := catalog.RootOwner(winapi.Foreground())
	var leaving []winapi.HWND
	for _, d := range a.displays {
		if !a.managed(d) {
			continue
		}
		groups := a.groupsOf(d)
		pick := ""
		for _, g := range groups {
			if showing(a, g) && slices.ContainsFunc(g.windows, func(w catalog.Window) bool { return w.HWND == fg }) {
				pick = g.app
			}
		}
		if pick == "" {
			for _, g := range groups {
				if showing(a, g) {
					pick = g.app
					break
				}
			}
		}
		d.model.Init(pick, now)
		if a.settings.HideInactive {
			for _, g := range groups {
				if g.app == pick {
					continue
				}
				for _, w := range g.windows {
					if !a.hidden(w) {
						leaving = append(leaving, w.HWND)
					}
				}
			}
		}
	}
	// Every window gets a still before it leaves, and the windows that
	// stay one too, for when they go.
	var rest []winapi.HWND
	for _, w := range a.windows {
		if !slices.Contains(leaving, w.HWND) {
			rest = append(rest, w.HWND)
		}
	}
	a.media.capture(leaving, false, 1500*time.Millisecond, func() {
		for _, h := range leaving {
			a.park.Park(h)
		}
		a.ready = true
		a.refresh()
		a.media.capture(rest, false, 5*time.Second, a.redraw)
	})
}

// refresh lists the windows again and brings strips and stages up to date.
func (a *App) refresh() {
	if a.refreshTimer != nil {
		a.refreshTimer.Stop()
		a.refreshTimer = nil
	}
	if a.peek != 0 && !winapi.IsWindow(a.peek) {
		// The end of the peek went unseen.
		a.peekEnd()
	}
	// Windows sent home are followed until they get there, whatever else
	// goes on.
	if !a.quitting {
		a.park.Chase()
		// For the full-screen changes no event told of.
		a.updateAutoHide()
	}
	// While a peek shows, the parked windows are home on purpose and must
	// not be taken for strays.
	if !a.ready || a.busy() || a.quitting || a.peek != 0 || len(a.minimizing) != 0 {
		return
	}
	if a.regroupDue() {
		a.regroup()
	}
	if len(a.queued) == 0 && a.restageNext() {
		return
	}
	a.reparkEscaped()
	a.listWindows()
	a.letFree()
	if a.followMoved() {
		return
	}
	now := time.Now()
	alive := map[winapi.HWND]bool{}
	for _, w := range a.windows {
		alive[w.HWND] = true
		if _, ok := a.seen[w.HWND]; !ok {
			a.seen[w.HWND] = now
		}
	}
	for h := range a.seen {
		if !alive[h] {
			delete(a.seen, h)
		}
	}
	// The stills the overview took of the exceptions' windows are what it
	// shows of them once they are minimized.
	for _, w := range a.free {
		alive[w.HWND] = true
	}
	a.media.forget(alive)
	a.media.rest(now)
	a.rescueLost(now)
	var want []winapi.HWND
	if a.drag != nil && !winapi.IsWindow(a.drag.h) {
		// Closed mid-drag, with no end of the move to tell.
		a.drag = nil
	}
	dragging := a.drag != nil
	// A game or a video in full screen is not to stutter for the sake of
	// fresher cards, on whichever display they are.
	full := fullScreen(winapi.Foreground())
	for _, d := range a.displays {
		if !a.managed(d) {
			d.sets, d.onStage = nil, nil
			continue
		}
		groups := a.groupsOf(d)
		visible := map[string]bool{}
		for _, g := range groups {
			if showing(a, g) {
				visible[g.app] = true
			}
		}
		// While a window is dragged, the display it left keeps its app:
		// the user may bring it back.
		if !dragging {
			if gone := d.model.Prune(func(app string) bool { return visible[app] }, now); len(gone) > 0 && d.model.Empty() {
				d.refill = true
			}
		}
		a.parkStrays(d, groups, now)
		a.arrange(d, groups, now)
		for _, s := range d.sets {
			for _, w := range s.stacked() {
				// Windows on the desktop change; refresh their stills now and
				// then, but not under an app in full screen.
				// Not those of the stage's own card: the user is in them, and
				// a capture makes some apps flash. It keeps the still they left
				// with, and takes a fresh one as the pointer comes to the strip
				// (freshenStage).
				st := a.media.still(w.HWND)
				stale := st == nil || (!full && !a.hidden(w) && !s.staged && time.Since(st.at) > 5*time.Second)
				if stale && time.Since(a.media.tried[w.HWND]) > 3*time.Second {
					want = append(want, w.HWND)
				}
			}
			for _, g := range s.apps {
				a.media.icon(g.front())
			}
		}
		// The stage's apps, which may never have had a card, show their
		// icons in the stage's list (lineup.go). An icon is keyed by its
		// app, so this loads each at most once.
		for _, g := range d.onStage {
			for _, w := range g.windows {
				a.media.icon(w)
			}
		}
		d.covered = a.covered(d)
		debugf("display %s stage=%v strip=%d covered=%v", d.mon.Device, d.model.Stage(), len(d.sets), d.covered)
	}
	a.syncCalm()
	if len(want) > 0 {
		a.media.capture(want, false, 3*time.Second, a.redraw)
	}
	a.redraw()
	a.refill()
}

// refill brings back the apps a display's stage had before those that
// closed and left it empty, as macOS does. Windows usually does it for us:
// closing a window activates the one activated before it, which the stage
// follows. But a window the user went to from the taskbar, or that opened
// from another app, was activated after the taskbar or that app, and
// closing it hands the foreground back to them, not to the parked window
// it took the place of.
func (a *App) refill() {
	for _, d := range a.displays {
		if !d.refill {
			continue
		}
		if !d.model.Empty() || !a.managed(d) {
			d.refill = false
			continue
		}
		if a.fg.timer != nil {
			// The window Windows activated is yet to be followed; it may
			// fill the stage itself.
			a.refreshSoon()
			return
		}
		prev := d.model.Previous()
		if prev == nil {
			d.refill = false
			continue
		}
		// The apps come back in front only when nothing else is: a window
		// the foreground went to on another display keeps it.
		fg := catalog.RootOwner(winapi.Foreground())
		w, ok := a.listed(fg)
		if ok && a.displayOf(w) == d {
			d.refill = false
			continue
		}
		// Exceptions are not listed, nor are full-screen games on top of all
		// windows. The user is in them all the same: the stage under one waits
		// until it is no longer in front, and one on another display keeps the
		// foreground.
		held := !ok && (a.exempt(fg) || fullScreen(fg))
		if held && winapi.MonitorFromWindow(fg) == d.mon.Handle {
			continue
		}
		d.refill = false
		activate := !ok && !held
		debugf("refill %s with %v, activate=%v", d.mon.Device, prev, activate)
		a.switchStage(d, prev, 0, activate, false)
		return
	}
}

// regroupDue reports whether the settings tell the windows of apps apart
// otherwise than the stages name them, and they can be renamed now: not
// while a switch asked for meanwhile still names the apps as they were.
func (a *App) regroupDue() bool {
	return len(a.queued) == 0 && !sameGrouping(a.grouping, a.settings)
}

// sameGrouping reports whether two settings tell the windows of every app
// apart alike.
func sameGrouping(x, y settings.Settings) bool {
	return x.SplitWindows == y.SplitWindows && (!x.SplitWindows || slices.Equal(x.KeepTogether, y.KeepTogether))
}

// regroup tells the windows of apps apart as the settings now say, a card
// for each window or one for them all, and renames the apps of the stages
// and strips to match, keeping their places. A window that was on a stage
// with others of its app and has a card of its own now leaves it at once,
// as if switched off; one whose app is on a stage it now shares a card
// with comes onto it.
func (a *App) regroup() {
	debugf("regroup: split=%v keep together %q", a.settings.SplitWindows, a.settings.KeepTogether)
	a.grouping = a.settings.Clone()
	a.listWindows()
	now := time.Now()
	for _, d := range a.displays {
		if !a.managed(d) {
			continue
		}
		var ws []catalog.Window
		for _, w := range a.windows {
			if a.displayOf(w) == d {
				ws = append(ws, w)
			}
		}
		// An app was its program, a window of it, or what it is now; it
		// becomes what its windows are now, front first.
		d.model.Rekey(func(app string) []string {
			var out []string
			for _, w := range ws {
				if (w.App == app || w.Program == app || catalog.Unit(w.Program, w.HWND) == app) && !slices.Contains(out, w.App) {
					out = append(out, w.App)
				}
			}
			if len(out) == 0 {
				return []string{app}
			}
			return out
		}, now)
		if !slices.Contains(a.restage, d) {
			a.restage = append(a.restage, d)
		}
	}
}

// restageNext starts the switch that brings the windows of the next
// display regroup changed in line with its stage, if any is left. It
// reports whether it started one.
func (a *App) restageNext() bool {
	for len(a.restage) > 0 {
		d := a.restage[0]
		a.restage = a.restage[1:]
		if a.live(d) {
			a.switchStage(d, d.model.Stage(), 0, false, false)
			return true
		}
	}
	return false
}

// refreshSoon coalesces the refreshes a burst of events asks for.
func (a *App) refreshSoon() {
	if a.refreshTimer == nil {
		a.refreshTimer = after(60*time.Millisecond, a.refresh)
	}
}

// parkStrays parks the windows of apps that are not on the stage but show
// on the desktop, as windows opened in the background do, once they have
// had a moment to take the foreground instead of it.
func (a *App) parkStrays(d *display, groups []*group, now time.Time) {
	if !a.settings.HideInactive || d.model.Settling(now) {
		return
	}
	var strays []winapi.HWND
	for _, g := range groups {
		if d.model.OnStage(g.app) {
			continue
		}
		for _, w := range g.windows {
			if !a.hidden(w) && !w.Foreground && now.Sub(a.seen[w.HWND]) > 1500*time.Millisecond {
				strays = append(strays, w.HWND)
			}
		}
	}
	if len(strays) == 0 {
		return
	}
	a.media.capture(strays, false, time.Second, func() {
		for _, h := range strays {
			if fg := catalog.RootOwner(winapi.Foreground()); fg != h {
				a.park.Park(h)
			}
		}
		a.refreshSoon()
	})
}

// reparkEscaped parks again the windows that came back onto the desktop
// while their app was off the stage.
func (a *App) reparkEscaped() {
	fg := winapi.Foreground()
	for _, h := range a.park.CollectEscaped() {
		i := slices.IndexFunc(a.windows, func(w catalog.Window) bool { return w.HWND == h })
		if i < 0 || h == fg || !a.settings.HideInactive {
			continue
		}
		w := a.windows[i]
		if d := a.displayOf(w); d != nil && a.managed(d) && !d.model.OnStage(w.App) {
			a.park.Park(h)
		}
	}
}

// covered reports whether a window on the stage, or of an exception on the
// display, overlaps a floating strip's cards.
func (a *App) covered(d *display) bool {
	if d.strip == nil || a.settings.Mode != settings.Floating {
		return false
	}
	band := d.strip.cardBand()
	if band.Empty() {
		return false
	}
	over := func(w catalog.Window) bool {
		return !a.hidden(w) && winapi.IsWindow(w.HWND) && !winapi.IsIconic(w.HWND) && winapi.FrameBounds(w.HWND).Intersects(band)
	}
	return slices.ContainsFunc(d.onStage, func(g *group) bool { return slices.ContainsFunc(g.windows, over) }) ||
		slices.ContainsFunc(a.free, over)
}

// redraw asks every strip to draw again.
func (a *App) redraw() {
	for _, d := range a.displays {
		if d.strip != nil {
			d.strip.redraw()
		}
	}
}

// paintStrips has the strips draw the frames they asked for now. A window
// asks for a frame by invalidating itself, and Windows hands WM_PAINT to
// the top-most window waiting for one first: a flight layer animating above
// them always is, and the strips would not draw again until it stops, their
// cards frozen mid-slide and then jumping into place as the flights land.
func (a *App) paintStrips() {
	for _, d := range a.displays {
		if d.strip != nil && d.strip.visible {
			winapi.PaintNow(d.strip.hwnd)
		}
	}
}

// tr returns the words of the language the settings choose.
func (a *App) tr() *i18n.Strings {
	l := a.settings.Language
	if l == i18n.Auto {
		l = a.sysLang
	}
	return i18n.For(l)
}

// applySettings takes new settings from the settings window.
func (a *App) applySettings(s settings.Settings) {
	s = s.Normalize()
	if s.Equal(a.settings) {
		return
	}
	old := a.settings
	a.settings = s.Clone()
	if err := a.store.Save(a.settings); err != nil {
		log.Println("stagebar: saving settings:", err)
	}
	if old.HideInactive && !s.HideInactive {
		a.park.RestoreAll()
	}
	if old.Quality != s.Quality || old.LightFlights != s.LightFlights || old.LiveFlights != s.LiveFlights {
		a.media.apply(s)
	}
	// Turned off, the red dot goes at once; turned on, it comes back if
	// the last check found a release, and a check looks again.
	if old.CheckUpdates != s.CheckUpdates {
		a.showUpdate()
		a.checkUpdate()
	}
	if old.Language != s.Language {
		a.sayControls()
		// The menu, and the tooltip of a new version, say it in the new
		// words.
		a.showUpdate()
		if a.settingsUI != nil {
			a.settingsUI.win.SetTitle(a.tr().SettingsTitle)
		}
	}
	if !slices.Equal(old.Companions, s.Companions) {
		// An app made an exception leaves its stage here rather than as one
		// that closed, which would bring back the stage before (refill).
		a.listWindows()
		for _, w := range a.free {
			for _, d := range a.displays {
				d.model.Leave(w.App)
			}
		}
	}
	// Most settings show in the strips, the panels or the corner button.
	// They are drawn again whatever changed: a list of the settings that
	// show would be one more place to remember with every new one, and it
	// once left out the icons' size. Settings change seldom; a frame more
	// costs nothing.
	a.redraw()
	a.updateAutoHide()
	if a.hint != nil && a.hint.visible {
		a.hint.redraw()
	}
	// The panel's glass blurs what it last caught behind it again.
	if old.PanelBlur != s.PanelBlur {
		for _, d := range a.displays {
			if d.strip != nil {
				d.strip.reblur()
			}
		}
	}
	// The corner button is hidden till the pointer comes near it, so it
	// shows while the settings size it.
	if old.CornerWidth != s.CornerWidth {
		a.showCorner()
	}
	// It places every strip again too, for its mode and width.
	a.syncDisplays()
	// The stage's windows go without their minimize animation only while
	// minimizing sends the stage to the strip.
	a.syncCalm()
	// Hiding again starts the stages with what shows on the displays.
	if !old.HideInactive && s.HideInactive {
		a.ready = false
		after(300*time.Millisecond, a.initStage)
	}
	a.refresh()
}

// quitSettle is how long quitting waits for the windows sent home to get
// there: apps that are working move theirs within a few frames, and the
// session's end gives a process only a few seconds in all.
const quitSettle = 600 * time.Millisecond

// shutdown puts every window back and gives the work area back. It runs
// as the app quits and as the session ends, and only once; MyGo closes
// the strips' windows itself.
func (a *App) shutdown() {
	if a.quitting {
		return
	}
	a.quitting = true
	for h, t := range a.minimizing {
		t.stop()
		delete(a.minimizing, h)
	}
	// The windows go back to Windows with their animations, and the
	// shortcuts and clicks the hooks took go back to it too.
	a.syncCalm()
	a.syncHooks()
	if a.unhook != nil {
		a.unhook()
	}
	if a.stopPoll != nil {
		close(a.stopPoll)
	}
	// Callbacks already queued on the main thread, such as a flight's
	// take-off, may still run before the loop stops: they must not park a
	// window once all went home.
	a.park.Close()
	a.park.RestoreAll()
	// Nothing will follow the windows home after this: wait for them.
	a.park.Settle(quitSettle)
	for _, d := range a.displays {
		if d.strip != nil {
			d.strip.bar.Remove()
		}
	}
}
