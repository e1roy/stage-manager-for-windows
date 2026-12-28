package app

import (
	"math"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

var (
	glideFrom = pose{x: 20, y: 60, w: 180, h: 112, tilt: 12}
	glideTo   = pose{x: 1900, y: 220, w: 1280, h: 800}
)

func TestGlideStartsAndLandsExactly(t *testing.T) {
	if p := glideAt(0, flightTime).pose(glideFrom, pose{}, glideTo); p != glideFrom {
		t.Fatalf("sets off from %v, want %v", p, glideFrom)
	}
	if p := glideAt(1, flightTime).pose(glideFrom, pose{x: 900}, glideTo); p != glideTo {
		t.Fatalf("lands at %v, want %v", p, glideTo)
	}
	// The last step, onto the real window, is too small to see.
	if p := glideAt(0.9999, flightTime).pose(glideFrom, pose{}, glideTo); math.Abs(p.x-glideTo.x) > 1.5 {
		t.Fatalf("jumps %v px as it lands", glideTo.x-p.x)
	}
}

func TestGlideNeverSwingsPast(t *testing.T) {
	last := glideFrom.x
	for i := 1; i <= 200; i++ {
		x := glideAt(float64(i)/200, flightTime).pose(glideFrom, pose{}, glideTo).x
		if x < last || x > glideTo.x {
			t.Fatalf("step %d: at %v after %v, bound for %v", i, x, last, glideTo.x)
		}
		last = x
	}
}

// TestGlideTurnsWithoutAJump: a flight turned back mid-way goes on from
// where it is, as fast as it went, before it turns.
func TestGlideTurnsWithoutAJump(t *testing.T) {
	mid := glideAt(0.15, flightTime)
	at, vel := mid.pose(glideFrom, pose{}, glideTo), mid.velocity(glideFrom, pose{}, glideTo)
	if vel.x <= 0 {
		t.Fatalf("mid-way it goes at %v", vel.x)
	}
	const dt = 1e-4
	p := dt / flightTime.Seconds()
	before := (at.x - glideAt(0.15-p, flightTime).pose(glideFrom, pose{}, glideTo).x) / dt
	after := (glideAt(p, flightTime).pose(at, vel, glideFrom).x - at.x) / dt
	if math.Abs(before-vel.x) > 0.02*vel.x || math.Abs(after-vel.x) > 0.02*vel.x {
		t.Fatalf("went at %v before the turn and %v after, want %v", before, after, vel.x)
	}
}

func TestCoastOnlySlowsDown(t *testing.T) {
	at, vel := pose{x: 100, w: 400, h: 300}, pose{x: 1500}
	to := coast(at, vel, fadeTime)
	last := at.x
	for i := 1; i <= 50; i++ {
		x := glideAt(float64(i)/50, fadeTime).pose(at, vel, to).x
		if x < last || x > to.x {
			t.Fatalf("at %v after %v, coming to a halt at %v", x, last, to.x)
		}
		last = x
	}
}

// TestStoppedTripGlidesOn: waiting for the switch that took over, the
// flights go on rather than freeze in the air.
func TestStoppedTripGlidesOn(t *testing.T) {
	t0 := time.Now()
	tr := &trip{phase: tripStopped, span: flightTime, start: t0}
	a, b := tr.progress(&flight{}, t0.Add(100*time.Millisecond)), tr.progress(&flight{}, t0.Add(150*time.Millisecond))
	if a <= 0 || b <= a {
		t.Fatalf("stopped, it went from %v to %v", a, b)
	}
}

// TestTakeOverWithWindowsOnTheGround: a switch takes over with one window in
// the air and another still on the desktop, which its flight must cover
// before it goes. The one in the air turns at once, as fast as it went,
// instead of waiting for the other; so does everything as yet another switch
// takes over from that one, the second window barely off the ground.
func TestTakeOverWithWindowsOnTheGround(t *testing.T) {
	const air, ground = winapi.HWND(1), winapi.HWND(2)
	still := ui.NewBitmap(fakeWindow(320, 200, perfHues[0], 0))
	desk := pose{x: 500, y: 300, w: 900, h: 700}
	slot := pose{x: 20, y: 400, w: 180, h: 112, tilt: 12}
	a, d := perfApp(2)
	l := &layer{rect: d.mon.Work, scale: 1}
	f := &flights{a: a, layers: map[string]*layer{d.mon.Device: l}}
	tt := ui.NewTester(l.view, 1920, 1080)
	idle := func() {}

	// The first switch, stopped 80 ms into its flight.
	l.list = []flight{{hwnd: air, still: still, from: glideFrom, to: glideTo, fromOp: 1, toOp: 1}}
	l.trip = &trip{phase: tripStopped, span: flightTime, start: tt.Now().Add(-80 * time.Millisecond)}

	// goesOn checks that w keeps its place and its speed at now, from was on
	// to the flight that took it over.
	goesOn := func(was aloft, w winapi.HWND, now time.Time) {
		t.Helper()
		is := flightOf(t, l, w)
		at := func(now time.Time) (pose, pose) {
			g := glideAt(l.trip.progress(is, now), l.trip.span)
			return is.at(g), g.velocity(is.from, is.vel, is.to)
		}
		p, v := at(now)
		if math.Abs(p.x-was.at.x) > 1e-6 || math.Abs(v.x-was.vel.x) > 1e-6*math.Abs(was.vel.x)+1e-6 {
			t.Fatalf("window %d at %v going %v is taken over at %v going %v", w, was.at.x, was.vel.x, p.x, v.x)
		}
		// The speed it shows at, just after, is that one.
		const dt = 100 * time.Microsecond
		q, _ := at(now.Add(dt))
		if got := (q.x - p.x) / dt.Seconds(); math.Abs(got-was.vel.x) > 0.02*math.Abs(was.vel.x) {
			t.Fatalf("window %d goes on at %v, want %v", w, got, was.vel.x)
		}
	}

	now := tt.Now()
	was := f.airborne(d, now)
	list := []flight{
		{hwnd: ground, still: still, from: desk, to: slot, holdsShadow: true, fromOp: 1, toOp: 1},
		{hwnd: air, still: still, from: was[air].at, vel: was[air].vel, to: glideFrom, turned: true, fromOp: 1, toOp: 1},
	}
	tr := newTrip(list, flightTime, now, false)
	if tr.hold != takeOffDelay {
		t.Fatalf("holds %v: the window on the desktop must be covered before it goes", tr.hold)
	}
	tr.takeOff, tr.land, tr.stop = idle, idle, idle
	l.list, l.trip = list, tr
	goesOn(was[air], air, now)

	// Until take-off, every frame moves the one and holds the other.
	x := func(w winapi.HWND) float64 {
		fl := flightOf(t, l, w)
		return fl.at(glideAt(l.trip.progress(fl, tt.Now()), l.trip.span)).x
	}
	l.v.redraw()
	for last := x(air); tt.Now().Sub(now) < takeOffDelay; last = x(air) {
		tt.Frame()
		if tr.phase != tripHolding {
			t.Fatalf("%v, want holding", tr.phase)
		}
		if x(air) == last {
			t.Fatalf("stands still in the air %v after the take-over", tt.Now().Sub(now))
		}
		if x(ground) != desk.x {
			t.Fatal("left before its window did")
		}
		if !tt.FrameRequested() {
			t.Fatal("asks for no next frame while a window is in the air")
		}
	}

	// Taking off neither stops nor hurries the one in the air.
	before := x(air)
	tr.to(tripFlying)
	if x(air) != before {
		t.Fatalf("jumps from %v to %v at take-off", before, x(air))
	}
	tt.Frame()
	tt.Frame()
	if x(ground) >= desk.x {
		t.Fatal("does not leave after take-off")
	}

	// Another switch takes over from both, each on a clock of its own.
	now = tt.Now()
	tr.to(tripStopped)
	was = f.airborne(d, now)
	next := []flight{
		{hwnd: ground, still: still, from: was[ground].at, vel: was[ground].vel, to: desk, turned: true, fromOp: 1, toOp: 1},
		{hwnd: air, still: still, from: was[air].at, vel: was[air].vel, to: glideTo, turned: true, fromOp: 1, toOp: 1},
	}
	tr = newTrip(next, flightTime, now, false)
	if tr.hold != 0 {
		t.Fatalf("holds %v with every window in the air", tr.hold)
	}
	l.list, l.trip = next, tr
	goesOn(was[ground], ground, now)
	goesOn(was[air], air, now)
}

func flightOf(t *testing.T, l *layer, w winapi.HWND) *flight {
	t.Helper()
	for i := range l.list {
		if l.list[i].hwnd == w {
			return &l.list[i]
		}
	}
	t.Fatalf("no flight of window %d", w)
	return nil
}

// TestTripLog: the debug log tells a window taken over in the air, which
// moves while the trip holds, from one on the ground, which waits.
func TestTripLog(t *testing.T) {
	still := ui.NewBitmap(fakeWindow(320, 200, perfHues[0], 0))
	l := &layer{rect: winapi.Rect{Right: 1920, Bottom: 1080}, scale: 1}
	tt := ui.NewTester(l.view, 1920, 1080)
	l.list = []flight{
		{hwnd: 1, still: still, from: glideFrom, to: glideTo, turned: true, fromOp: 1, toOp: 1},
		{hwnd: 2, still: still, from: glideTo, to: glideFrom, holdsShadow: true, fromOp: 1, toOp: 1},
	}
	tr := newTrip(l.list, flightTime, tt.Now(), false)
	if tr.log != nil {
		t.Fatal("logs without being asked to")
	}
	tr.land = func() {}
	tr.log = newTripLog(tr, l.list, nil)
	tr.phase, l.trip = tripHolding, tr
	l.v.redraw()
	for tt.Now().Sub(tr.turned) < takeOffDelay {
		tt.Frame()
	}
	tr.log.takeOff(tt.Now())
	tr.to(tripFlying)
	l.v.redraw()
	for i := 0; i < 60; i++ {
		tt.Frame()
	}
	air, ground := tr.log.windows[0], tr.log.windows[1]
	if air.held == 0 || air.heldMoved != air.held || air.heldPx <= 0 || air.pause > 20*time.Millisecond {
		t.Errorf("in the air: %s", tr.log.line(0))
	}
	if ground.held == 0 || ground.heldMoved != 0 || ground.heldPx != 0 || ground.left.Before(tr.log.off) {
		t.Errorf("on the ground: %s", tr.log.line(1))
	}
	if air.arrived.IsZero() || !air.arrived.Before(ground.arrived) {
		t.Errorf("arrivals: %s; %s", tr.log.line(0), tr.log.line(1))
	}
	t.Log(tr.log.line(0))
	t.Log(tr.log.line(1))
}

// TestGlideSetsOffBriskly: a window at rest leaves at once, on the curve
// flights always had. Started from a standstill, the switch felt late.
func TestGlideSetsOffBriskly(t *testing.T) {
	was := func(p float64) float64 {
		s := func(x float64) float64 { return 1 - (1+0.4*x)*math.Exp(-x) }
		return s(7.5*p) / s(7.5)
	}
	vel := launch(glideFrom, glideTo, flightTime)
	for i := 0; i <= 100; i++ {
		p := float64(i) / 100
		g := glideAt(p, flightTime)
		got := (g.pose(glideFrom, vel, glideTo).x - glideFrom.x) / (glideTo.x - glideFrom.x)
		if math.Abs(got-was(p)) > 0.003 || math.Abs(g.eased(true)-got) > 1e-9 {
			t.Fatalf("%v of the time: %v of the way (eased %v), want %v", p, got, g.eased(true), was(p))
		}
	}
}

// TestArcBendsAndLands: a window sent off in an arc leaves the straight way,
// and lands where it would have, without swinging past.
func TestArcBendsAndLands(t *testing.T) {
	to := pose{x: 1900, y: 900, w: 1280, h: 800}
	vel := arched(launch(glideFrom, to, flightTime))
	bend, last := 0.0, glideFrom
	for i := 1; i <= 100; i++ {
		at := glideAt(float64(i)/100, flightTime).pose(glideFrom, vel, to)
		if at.x < last.x || at.x > to.x || at.y < last.y || at.y > to.y {
			t.Fatalf("at %v after %v, bound for %v", at, last, to)
		}
		straight := glideFrom.y + (to.y-glideFrom.y)*(at.x-glideFrom.x)/(to.x-glideFrom.x)
		bend, last = max(bend, straight-at.y), at
	}
	if last != to {
		t.Fatalf("lands at %v, want %v", last, to)
	}
	if way := to.y - glideFrom.y; bend < 0.1*way || bend > 0.35*way {
		t.Fatalf("bends %.0f px on a way %.0f px down", bend, way)
	}
}

// TestFadeEase: fades do most of their way at once and end softly.
func TestFadeEase(t *testing.T) {
	if fadeEase(0) != 0 || fadeEase(1) != 1 {
		t.Fatalf("goes from %v to %v", fadeEase(0), fadeEase(1))
	}
	if v := fadeEase(0.25); v < 0.7 || v > 0.9 {
		t.Fatalf("a quarter in, it is at %v", v)
	}
}
