package app

import (
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/stage"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

func TestMinimizeTargetOnlyTakesStagedGroup(t *testing.T) {
	var first, other stage.Display
	first.Init("editor", time.Now())
	first.Switch([]string{"editor", "terminal"}, time.Now())
	other.Init("browser", time.Now())
	a := &App{displays: []*display{{model: first}, {model: other}}}
	// Resolve from the cached window's app and display, before the catalog
	// removes the iconic HWND. A window on another stage is not this target.
	d := a.displays[0]
	if got := minimizeNext(d, "editor"); got == nil || len(got) != 0 {
		t.Fatalf("group should leave stage = %v", got)
	}
	if got := minimizeNext(d, "absent"); got != nil {
		t.Fatalf("unstaged app changed stage: %v", got)
	}
	if got := minimizeNext(a.displays[1], "browser"); len(got) != 0 || got == nil {
		t.Fatalf("last app should clear stage: %v", got)
	}
}

func TestMinimizeBringsBackThePreviousStage(t *testing.T) {
	var m stage.Display
	m.Init("old", time.Now())
	m.Switch([]string{"editor"}, time.Now())
	d := &display{model: m}
	if got := minimizeNext(d, "editor"); len(got) != 1 || got[0] != "old" {
		t.Fatalf("minimize should bring back the previous stage, got %v", got)
	}
}

func TestMinimizeLeftToWindowsKeepsItsAnimation(t *testing.T) {
	var m stage.Display
	m.Init("editor", time.Now())
	a := &App{displays: []*display{{mon: winapi.Monitor{Device: "on"}, model: m}}}
	a.settings.HideInactive = true
	if a.calmWanted(catalog.Window{App: "editor"}) {
		t.Fatal("with the window going to the taskbar, its minimize animation plays")
	}
}

func TestClearStagesSkipsEmptyAndDisabledAndDoesNotToggle(t *testing.T) {
	var filled, empty, disabled stage.Display
	filled.Init("editor", time.Now())
	disabled.Init("other", time.Now())
	a := &App{displays: []*display{{mon: winapi.Monitor{Device: "on"}, model: filled}, {mon: winapi.Monitor{Device: "empty"}, model: empty}, {mon: winapi.Monitor{Device: "off"}, model: disabled}}}
	a.settings.Displays = map[string]bool{"off": false}
	got := a.stagesToClear()
	if len(got) != 1 || got[0] != a.displays[0] {
		t.Fatalf("stages to clear = %v", got)
	}
	a.displays[0].model.Switch(nil, time.Now())
	if got = a.stagesToClear(); len(got) != 0 {
		t.Fatalf("second clear should remain empty: %v", got)
	}
}

func TestMinimizeWaitsForNativeIconicTransition(t *testing.T) {
	target := &minimizeTarget{}
	if restore, done := target.observe(false); restore || done {
		t.Fatal("do not switch before native minimize has happened")
	}
	if restore, done := target.observe(true); !restore || done {
		t.Fatal("iconic window must be restored before parking")
	}
	if restore, done := target.observe(false); restore || !done {
		t.Fatal("switch only after the asynchronous restore has completed")
	}
}

func TestClearStagesHonorsStageInFlight(t *testing.T) {
	var model stage.Display
	model.Init("old", time.Now())
	d := &display{mon: winapi.Monitor{Device: "on"}, model: model}
	a := &App{displays: []*display{d}, queued: map[*display]*switchRequest{}}
	a.running = &switchRequest{d: d, next: []string{"new"}}
	if got := a.stagesToClear(); len(got) != 1 || got[0] != d {
		t.Fatalf("incoming stage must be cleared: %v", got)
	}
	a.queued[d] = &switchRequest{d: d, next: nil}
	if got := a.stagesToClear(); len(got) != 0 {
		t.Fatalf("clear already queued must not toggle: %v", got)
	}
}

func TestDesktopShortcutsOnlyTakenWhenStagesCanBeHidden(t *testing.T) {
	a := &App{displays: []*display{{mon: winapi.Monitor{Device: "enabled"}}}}
	if a.wantsWinDesktop() {
		t.Fatal("native shortcuts must work when hideInactive is off")
	}
	a.settings.HideInactive = true
	if !a.wantsWinDesktop() {
		t.Fatal("managed stage should take shortcuts")
	}
	a.settings.Displays = map[string]bool{"enabled": false}
	if a.wantsWinDesktop() {
		t.Fatal("native shortcuts must work with no managed displays")
	}
	a.settings.Displays = nil
	a.quitting = true
	if a.wantsWinDesktop() {
		t.Fatal("native shortcuts must work after shutdown")
	}
}

// The shortcut for exceptions adds the app in front, takes out one that is
// listed, by name or by path, and leaves other windows alone.
func TestExceptionToggled(t *testing.T) {
	a := &App{settings: settings.Default()}
	a.settings.Companions = []string{"game", `d:\tools\paint.exe`}
	a.sortOut([]catalog.Window{{HWND: 1, Exe: `C:\Games\Game.exe`}, {HWND: 2, Exe: `C:\Apps\Notes.exe`}, {HWND: 3}, {HWND: 4, Exe: `D:\Tools\Paint.exe`}})
	for _, c := range []struct {
		name   string
		h      winapi.HWND
		on, ok bool
		want   []string
	}{
		{"managed", 2, true, true, []string{"game", `d:\tools\paint.exe`, "notes"}},
		{"listed by name", 1, false, true, []string{`d:\tools\paint.exe`}},
		{"listed by path", 4, false, true, []string{"game"}},
		{"program unknown", 3, false, false, nil},
		{"not a listed window", 9, false, false, nil},
	} {
		s, on, ok := a.exceptionToggled(c.h)
		if on != c.on || ok != c.ok || !slices.Equal(s.Companions, c.want) {
			t.Errorf("%s: %q on=%v ok=%v, want %q on=%v ok=%v", c.name, s.Companions, on, ok, c.want, c.on, c.ok)
		}
	}
	if len(a.settings.Companions) != 2 {
		t.Errorf("the settings in use changed: %q", a.settings.Companions)
	}
}

// The shortcut for exceptions is the settings' while there is a managed
// display, and nobody's while it is removed, recorded or the app quits.
func TestWantedExceptionKey(t *testing.T) {
	a := &App{settings: settings.Default(), displays: []*display{{mon: winapi.Monitor{Device: "on"}}}}
	if k := a.wantedExceptionKey(); k != settings.DefaultExceptionKey {
		t.Fatalf("by default %q", k)
	}
	a.settings.ExceptionKey = "Ctrl+Alt+E"
	if k := a.wantedExceptionKey(); k != "Ctrl+Alt+E" {
		t.Fatalf("changed, %q", k)
	}
	a.recordingKey = true
	if k := a.wantedExceptionKey(); k != "" {
		t.Fatalf("recording another, %q", k)
	}
	a.recordingKey = false
	a.settings.ExceptionKey = ""
	if k := a.wantedExceptionKey(); k != "" {
		t.Fatalf("removed, %q", k)
	}
	a.settings = settings.Default()
	a.settings.Displays = map[string]bool{"on": false}
	if k := a.wantedExceptionKey(); k != "" {
		t.Fatalf("with no managed display, %q", k)
	}
	a.settings.Displays, a.quitting = nil, true
	if k := a.wantedExceptionKey(); k != "" {
		t.Fatalf("quitting, %q", k)
	}
}

// inFront has h in the foreground for the test, and counts how often the
// desktop is given it.
func inFront(t *testing.T, h *winapi.HWND) *int {
	t.Helper()
	fg, give, n := foregroundWindow, giveForeground, 0
	t.Cleanup(func() { foregroundWindow, giveForeground = fg, give })
	foregroundWindow = func() winapi.HWND { return *h }
	giveForeground = func(to winapi.HWND) bool {
		if to != winapi.ShellWindow() {
			t.Errorf("the foreground goes to %x, not the desktop", to)
		}
		n++
		return true
	}
	return &n
}

// hiddenPane is a hidden window of this process on the primary display, that
// can be parked. Call it on a locked thread, and destroy it there.
func hiddenPane(t *testing.T) winapi.HWND {
	t.Helper()
	h := winapi.NewPane()
	if h == 0 {
		t.Fatal("no window")
	}
	winapi.SetWindowPos(h, 0, 100, 100, 200, 100, winapi.SwpNoActivate)
	return h
}

// TestDesktopTakesTheFocus: once a stage emptied, the desktop takes the
// foreground from a window that went with it, or that Windows picked among
// the parked ones, and from none the user went to meanwhile.
func TestDesktopTakesTheFocus(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a, d, _ := overviewApp(t)
	left, strip, seen := hiddenPane(t), hiddenPane(t), hiddenPane(t)
	for _, h := range []winapi.HWND{left, strip, seen} {
		defer winapi.DestroyPane(h)
	}
	a.park.Park(strip)
	fg := left
	given := inFront(t, &fg)
	for _, c := range []struct {
		name     string
		from, fg winapi.HWND // in front as the switch is asked for, and as it takes off
		want     int
	}{
		{"in a window that goes", left, left, 1},
		{"in one that came to the front just before", seen, left, 1},
		{"in a parked one Windows picked", strip, strip, 1},
		{"gone on to an app in the strip", left, strip, 0},
		{"gone on to a window that stays", left, seen, 0},
		{"in none", left, 0, 0},
	} {
		*given, fg = 0, c.from
		r := toDesktop(d)
		if len(r.next) != 0 || r.activate {
			t.Fatalf("%s: a switch to %v, activating", c.name, r.next)
		}
		fg = c.fg
		h := handover{a: a, d: d, departing: []catalog.Window{{HWND: left}}, desk: r.desk, from: r.from}
		h.takeOff()
		if !a.park.IsParked(left) {
			t.Fatal("the window did not go")
		}
		if *given != c.want {
			t.Errorf("%s: the desktop is given the foreground %d times, want %d", c.name, *given, c.want)
		}
	}
	// A switch that is not to the desktop leaves the foreground alone.
	*given, fg = 0, left
	(&handover{a: a, d: d, departing: []catalog.Window{{HWND: left}}}).takeOff()
	if *given != 0 {
		t.Error("any switch gives the desktop the foreground")
	}
}

// TestMinimizeAsksForTheRightSwitch: a minimize brings the stage before back
// and the user into it, or leaves them on the desktop, and says that it is
// one, so that the two do not bring each other back. Win+D leaves the user
// on the desktop too. None follows the window Windows activated meanwhile.
func TestMinimizeAsksForTheRightSwitch(t *testing.T) {
	a, d, _ := overviewApp(t)
	a.queued = map[*display]*switchRequest{}
	fg := hEditor
	inFront(t, &fg)
	a.take(holdOverview, nil) // what is asked for waits, to be looked at
	a.fg.h = hMail
	a.minimizeTo(d, []string{"mail"})
	if r := a.queued[d]; r == nil || !r.minimized || !r.activate || r.desk || !slices.Equal(r.next, []string{"mail"}) {
		t.Errorf("to the stage before: %+v", r)
	}
	if a.fg.h != 0 {
		t.Error("the window Windows activated is still to be followed")
	}
	a.minimizeTo(d, []string{})
	if r := a.queued[d]; r == nil || !r.minimized || r.activate || !r.desk || r.from != hEditor || len(r.next) != 0 {
		t.Errorf("to the desktop: %+v", r)
	}
	delete(a.queued, d)
	a.clearStages()
	if r := a.queued[d]; r == nil || r.minimized || !r.desk || r.from != hEditor || len(r.next) != 0 {
		t.Errorf("Win+D: %+v", r)
	}
}

// TestLastNativeMinimizeLeavesTheDesktop: with a minimize left to Windows and
// no stage to go back to, the keyboard does not stay in a parked window.
func TestLastNativeMinimizeLeavesTheDesktop(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	a, d, _ := overviewApp(t)
	d.model.Init("minimized", time.Now())
	h := hiddenPane(t)
	defer winapi.DestroyPane(h)
	given := inFront(t, &h)
	settle := func() int {
		*given = 0
		a.settleMinimize(hEditor, &minimizeTarget{d: d, root: hEditor, step: minimizeSettling})
		return *given
	}
	if settle() != 0 {
		t.Error("the desktop takes the foreground from a window that shows")
	}
	a.park.Park(h)
	if settle() != 1 {
		t.Error("the keyboard stays in a parked window")
	}
	a.take(holdOverview, nil)
	if settle() != 0 {
		t.Error("the desktop takes the foreground while windows are on their way")
	}
}

// TestMinimizeAllReachesTheDesktop: windows minimized one after another go
// for good, as without Stage Manager, rather than bring each other back. A
// strip that lists the stage too goes by the same rule.
func TestMinimizeAllReachesTheDesktop(t *testing.T) {
	for _, keep := range []bool{false, true} {
		now := time.Now()
		d := &display{}
		d.model.Keep(keep)
		d.model.Init("c", now)
		d.model.Switch([]string{"b"}, now)
		d.model.Switch([]string{"a"}, now)
		for _, want := range []string{"b", "c", ""} {
			next := minimizeNext(d, d.model.Stage()[0])
			(&switchRequest{d: d, next: next, minimized: true}).commit(now)
			if got := strings.Join(d.model.Stage(), " "); got != want {
				t.Fatalf("keep=%v: minimizing brought %q, want %q", keep, got, want)
			}
		}
		// Brought back by hand and left for another, it counts again.
		(&switchRequest{d: d, next: []string{"a"}}).commit(now)
		(&switchRequest{d: d, next: []string{"b"}}).commit(now)
		if got := minimizeNext(d, "b"); !slices.Equal(got, []string{"a"}) {
			t.Fatalf("keep=%v: minimizing brings %v, want the stage left for it", keep, got)
		}
	}
}
