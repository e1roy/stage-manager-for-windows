package app

import (
	"image"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/parking"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

// The windows of overviewApp, none of them real.
const (
	hEditor winapi.HWND = 0x7ff00001 + iota
	hMail
	hGame     // an exception's
	hGameMin  // an exception's, minimized
	hPaintMin // of an app with no other window, minimized
	hMailMin  // of an app in the strip, minimized
	hFloat    // always on top
	hUnknown  // minimized, its program unknown
)

// overviewApp has the editor on the stage, mail in the strip, and windows of
// every kind Stage Manager does not arrange. all lists them front first.
func overviewApp(t *testing.T) (a *App, d *display, all []catalog.Window) {
	r := winapi.Rect{Left: 100, Top: 100, Right: 900, Bottom: 700}
	win := func(h winapi.HWND, app string) catalog.Window {
		return catalog.Window{HWND: h, App: app, Program: app, Title: app, Exe: `C:\Apps\` + app + ".exe", Rect: r, Frame: r}
	}
	iconic := func(w catalog.Window) catalog.Window { w.Iconic = true; return w }
	float := win(hFloat, "player")
	float.Floating = true
	unknown := iconic(win(hUnknown, "frame:PHOTOS"))
	unknown.Exe = ""
	all = []catalog.Window{float, win(hGame, "game"), win(hEditor, "editor"), iconic(win(hGameMin, "game")),
		iconic(win(hPaintMin, "paint")), win(hMail, "mail"), iconic(win(hMailMin, "mail")), unknown}
	for i := range all {
		all[i].Z = i
	}

	a = &App{settings: settings.Default(), park: parking.New(t.TempDir()), media: newMedia(), cat: catalog.New(), ready: true}
	a.settings.Companions = []string{"game"}
	a.settings.HideInactive = true
	a.flights = newFlights(a)
	d = newDisplay(winapi.Monitor{Handle: winapi.MonitorFromRect(r), Device: "one", DPI: 96})
	a.displays = []*display{d}
	a.sortOut([]catalog.Window{all[1], all[2], all[5]})
	d.model.Init("editor", time.Now())
	a.arrange(d, a.groupsOf(d), time.Now())
	return a, d, all
}

// The overview shows every window: with those on the stage and of the
// cards, those of the exceptions, always on top, and minimized.
func TestOverviewShowsEveryWindow(t *testing.T) {
	a, d, all := overviewApp(t)
	var got []winapi.HWND
	for _, w := range a.overviewWindows(d, all) {
		got = append(got, w.HWND)
	}
	want := []winapi.HWND{hFloat, hGame, hEditor, hMail, hGameMin, hPaintMin, hMailMin, hUnknown}
	if !slices.Equal(got, want) {
		t.Fatalf("the overview shows %x, want %x", got, want)
	}
	// In a strip that lists every stage, those of the stage show once.
	a.settings.AllStages = true
	a.arrange(d, a.groupsOf(d), time.Now())
	if n := len(a.overviewWindows(d, all)); n != len(want) {
		t.Fatalf("with every stage listed it shows %d windows, want %d", n, len(want))
	}
	// None of another display.
	other := newDisplay(winapi.Monitor{Device: "two"})
	if ws := a.overviewWindows(other, all); len(ws) != 0 {
		t.Fatalf("another display shows %v", ws)
	}
}

// Picked in the overview, a window goes on the stage if Stage Manager
// arranges it, minimized or not, and comes in front of the stage as it is
// if not. The minimized ones not picked stay so.
func TestOverviewPick(t *testing.T) {
	for _, c := range []struct {
		name  string
		pick  winapi.HWND
		stage string
		home  []winapi.HWND // those that close onto the desktop
	}{
		{"nothing", 0, "editor", []winapi.HWND{hFloat, hGame, hEditor}},
		{"on the stage", hEditor, "editor", []winapi.HWND{hFloat, hGame, hEditor}},
		{"a card", hMail, "mail", []winapi.HWND{hFloat, hGame, hMail}},
		{"an exception", hGame, "editor", []winapi.HWND{hFloat, hGame, hEditor}},
		{"an exception minimized", hGameMin, "editor", []winapi.HWND{hFloat, hGame, hEditor, hGameMin}},
		{"always on top", hFloat, "editor", []winapi.HWND{hFloat, hGame, hEditor}},
		{"minimized", hPaintMin, "paint", []winapi.HWND{hFloat, hGame, hPaintMin}},
		{"minimized, of an app in the strip", hMailMin, "mail", []winapi.HWND{hFloat, hGame, hMail, hMailMin}},
		{"minimized, of an unknown app", hUnknown, "editor", []winapi.HWND{hFloat, hGame, hEditor, hUnknown}},
	} {
		for _, every := range []bool{false, true} {
			a, d, all := overviewApp(t)
			a.settings.AllStages = every
			a.arrange(d, a.groupsOf(d), time.Now())
			o := &overview{a: a, d: d, v: newSurface(), scale: 1, phase: ovOpen, groups: a.groupsOf(d)}
			d.ov = o
			var pick *ovTile
			for _, w := range a.overviewWindows(d, all) {
				p := poseOf(w.Frame)
				o.tiles = append(o.tiles, ovTile{w: w, ov: o, free: a.leftAlone(w), slot: p, from: p, to: p, toOp: 1})
			}
			for i := range o.tiles {
				if o.tiles[i].w.HWND == c.pick {
					pick = &o.tiles[i]
				}
			}
			o.close(pick)
			if got := d.model.Stage(); !slices.Equal(got, []string{c.stage}) {
				t.Errorf("%s: the stage is %v, want %s", c.name, got, c.stage)
			}
			var home []winapi.HWND
			for _, tl := range o.tiles {
				if tl.home {
					home = append(home, tl.w.HWND)
				}
				if tl.w.Iconic && !tl.home && tl.toOp != 0 {
					t.Errorf("%s: %x, still minimized, does not fade", c.name, tl.w.HWND)
				}
			}
			if !slices.Equal(home, c.home) {
				t.Errorf("%s: %x go to the desktop, want %x", c.name, home, c.home)
			}
			if c.pick != 0 && o.focus != c.pick {
				t.Errorf("%s: %x is activated", c.name, o.focus)
			}
		}
	}
}

// spreadApp is the overview of overviewApp, spread out.
func spreadApp(t *testing.T) (*App, *overview) {
	a, d, all := overviewApp(t)
	d.strip = &strip{a: a, d: d, scale: 1, shown: true}
	o := &overview{a: a, d: d, v: newSurface(), scale: 1, phase: ovOpen, spreadFrom: 1, spreadTo: 1, groups: a.groupsOf(d), prev: hEditor}
	d.ov = o
	for i, w := range a.overviewWindows(d, all) {
		p := pose{x: float64(1000 + 100*i), y: 50, w: 80, h: 60}
		o.tiles = append(o.tiles, ovTile{w: w, ov: o, free: a.leftAlone(w), slot: p, from: p, to: p, fromOp: 1, toOp: 1})
	}
	return a, o
}

func (o *overview) tile(h winapi.HWND) *ovTile {
	return &o.tiles[slices.IndexFunc(o.tiles, func(t ovTile) bool { return t.w.HWND == h })]
}

// Asked for again as it closes, the overview turns where it is: nothing
// jumps, every window goes back to its place, and closed once more the
// window picked before still has the stage.
func TestOverviewTurnsBack(t *testing.T) {
	for _, picked := range []winapi.HWND{hMail, hPaintMin} {
		a, o := spreadApp(t)
		a.closeOverviews(o.tile(picked))
		stage := o.d.model.Stage()
		o.start = time.Now().Add(-overviewTime / 3)
		at := func() (pose, float32) {
			g := o.glide(time.Now())
			p, op, _ := o.tile(picked).at(g, g.eased(!o.turned))
			return p, op
		}
		before, opBefore := at()
		if !a.reopen(a.displays) || o.phase != ovOpening {
			t.Fatalf("asked for again, it is %v", o.phase)
		}
		after, opAfter := at()
		if math.Abs(after.x-before.x) > 40 || math.Abs(after.w-before.w) > 40 || math.Abs(float64(opAfter-opBefore)) > 0.1 {
			t.Errorf("turning, the window jumps from %v (%v) to %v (%v)", before, opBefore, after, opAfter)
		}
		for _, tl := range o.tiles {
			if tl.to != tl.slot || tl.toOp != 1 {
				t.Errorf("%x goes to %v, not to its place %v", tl.w.HWND, tl.to, tl.slot)
			}
		}
		if o.spreadTo != 1 {
			t.Error("the desktop stays bright")
		}
		o.close(nil)
		if got := o.d.model.Stage(); !slices.Equal(got, stage) || !o.tile(picked).home {
			t.Errorf("closed again, the stage is %v, want %v; the window picked comes home: %v", got, stage, o.tile(picked).home)
		}
	}
}

// While its windows change places with the real ones, the overview is asked
// for again only once they did; while it is open, not at all.
func TestOverviewOpensAgainAfterLanding(t *testing.T) {
	for _, p := range []overviewPhase{ovLanding, ovLanded} {
		a, o := spreadApp(t)
		o.phase = p
		if !a.reopen(a.displays) || o.phase != p || !slices.Equal(a.again, a.displays) {
			t.Errorf("%v: it is %v, to open again on %d displays", p, o.phase, len(a.again))
		}
	}
	a, o := spreadApp(t)
	if a.reopen(a.displays) || o.phase != ovOpen || a.again != nil {
		t.Error("open, it was called back")
	}
}

// A window whose app draws it later than the overview waits for shows as a
// plain pane, and takes its picture as it comes, the overview open.
func TestOverviewTakesLateStills(t *testing.T) {
	a, d, all := overviewApp(t)
	early := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 6)))
	o := &overview{a: a, d: d, v: newSurface(), scale: 1, phase: ovOpen}
	o.tiles = []ovTile{{w: all[2], ov: o}, {w: all[5], ov: o, still: early}}
	o.fillStills()
	if o.tiles[0].still != nil || o.v.dirty {
		t.Fatal("a picture of nothing")
	}
	a.media.take([]shot{{h: hEditor, img: image.NewRGBA(image.Rect(0, 0, 80, 60)), card: image.NewRGBA(image.Rect(0, 0, 8, 6))}})
	o.fillStills()
	if o.tiles[0].still == nil || o.tiles[0].still != a.media.still(hEditor).fly || !o.v.dirty {
		t.Fatal("the late picture does not show")
	}
	if o.tiles[1].still != early {
		t.Fatal("a window that had its picture lost it")
	}
}
