package app

import (
	"fmt"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/i18n"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/update"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

// settingsTester opens the settings window on pane tab, in English, over
// an App that takes what the window applies as it is: applySettings would
// place the strips, refresh the real windows and write the file.
func settingsTester(t *testing.T, tab int) (*settingsWindow, *ui.Tester) {
	t.Helper()
	a := &App{settings: settings.Default(), media: newMedia(), ready: true}
	a.act = func(action, *display, *set) {}
	a.settings.Language = i18n.English
	sw := newSettingsWindow(a)
	sw.save = func(s settings.Settings) { a.settings = s.Normalize().Clone() }
	sw.recordKey = func(on bool) { a.recordingKey = on }
	sw.keyFree = func(string) bool { return true }
	sw.tab.Set(tab)
	tt := ui.NewTester(sw.view, 760, 1000)
	t.Cleanup(func() {
		if u := tt.Untracked(); len(u) > 0 {
			t.Errorf("signals read once, never followed: %v", u)
		}
	})
	return sw, tt
}

// made returns how many elements fn made: the whole pane made anew is
// hundreds.
func made(tt *ui.Tester, fn func()) int {
	before := tt.Stats().Made
	fn()
	tt.Frame()
	return tt.Stats().Made - before
}

// A switch turned from the keyboard keeps the focus, as the pane is not
// made anew under it, and the rows that need it follow it at once: the
// regression of the pane remade on every change.
func TestSettingsSwitchKeepsFocus(t *testing.T) {
	sw, tt := settingsTester(t, 2)
	tr := sw.a.tr()
	// Tab comes to the switch, as one who uses the keyboard gets there: its
	// row's title shows the same words and takes no focus.
	for i := 0; i < 40 && !tt.Focused(tr.HideInactive); i++ {
		tt.Key(0, ui.KeyTab)
	}
	if !tt.Focused(tr.HideInactive) {
		t.Fatal("Tab does not come to the switch")
	}
	child := func() ui.AccessInfo {
		info, ok := tt.AccessByRole(ui.RoleSwitch, tr.ClickDesktop)
		if !ok {
			t.Fatalf("no switch %q", tr.ClickDesktop)
		}
		return info
	}
	if child().Disabled {
		t.Fatal("a row under a switch that is on is disabled")
	}
	for _, on := range []bool{false, true} {
		n := made(tt, func() { tt.Key(0, ui.KeySpace) })
		if sw.a.settings.HideInactive != on {
			t.Fatalf("HideInactive is %v, not %v", sw.a.settings.HideInactive, on)
		}
		if !tt.Focused(tr.HideInactive) {
			t.Fatalf("the switch lost the focus as it turned %v", on)
		}
		if child().Disabled == on {
			t.Fatalf("the row under the switch turned %v is disabled: %v", on, !on)
		}
		if n > 20 {
			t.Fatalf("turning a switch made %d elements: the pane was made anew", n)
		}
	}
}

// While the switch a row needs is off, its tip says why it does nothing,
// and goes back to what it does as the switch turns on.
func TestSettingsChildTip(t *testing.T) {
	sw, tt := settingsTester(t, 2)
	tr := sw.a.tr()
	// The pointer rests on the info mark after the row's title.
	tip := func() {
		tt.MoveTo(ui.Point{X: 1, Y: 1})
		tt.Advance(time.Second)
		r, ok := tt.Find(tr.ClickDesktop)
		if !ok {
			t.Fatalf("no row %q", tr.ClickDesktop)
		}
		tt.MoveTo(ui.Point{X: r.X + r.W + 6 + 8, Y: r.Y + r.H/2})
		tt.Advance(time.Second)
	}
	tip()
	if !tt.HasText(tr.ClickDesktopDesc) || tt.HasText(tr.ClickDesktopNeedsHide) {
		t.Fatal("the row's tip does not say what it does")
	}
	if err := tt.Click(tr.HideInactive); err != nil {
		t.Fatal(err)
	}
	tip()
	if !tt.HasText(tr.ClickDesktopNeedsHide) || tt.HasText(tr.ClickDesktopDesc) {
		t.Fatal("the row's tip does not say it needs windows hidden")
	}
}

// The strip's ghost rows are disabled until the stage's own card is shown,
// and follow its switch, clicked, without the pane made anew.
func TestSettingsChildSliders(t *testing.T) {
	sw, tt := settingsTester(t, 1)
	tr := sw.a.tr()
	sliders := func() (n, off int) {
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleSlider {
				n++
				if info.Disabled {
					off++
				}
			}
		}
		return n, off
	}
	all, off := sliders()
	if off != 3 {
		t.Fatalf("%d of %d sliders disabled, not the stage card's 3", off, all)
	}
	n := made(tt, func() {
		if err := tt.Click(tr.AllStages); err != nil {
			t.Fatal(err)
		}
	})
	if !sw.a.settings.AllStages {
		t.Fatal("the switch did not turn the setting on")
	}
	if _, off := sliders(); off != 0 {
		t.Fatalf("%d sliders still disabled", off)
	}
	if n > 20 {
		t.Fatalf("turning a switch made %d elements: the pane was made anew", n)
	}
}

// A segmented control moved by the arrow keys keeps the focus, and the
// setting follows.
func TestSettingsSegmentedKeepsFocus(t *testing.T) {
	sw, tt := settingsTester(t, 1)
	tr := sw.a.tr()
	if err := tt.Focus(tr.Fixed); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if sw.a.settings.Mode != settings.Floating {
		t.Fatalf("mode %v, not floating", sw.a.settings.Mode)
	}
	if !tt.Focused(tr.Floating) {
		t.Fatal("the segmented control lost the focus")
	}
}

// The sidebar still changes panes, each made as it shows.
func TestSettingsTabs(t *testing.T) {
	sw, tt := settingsTester(t, 0)
	tr := sw.a.tr()
	if err := tt.Click(paneNames[2](tr)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if sw.tab.Peek() != 2 || !tt.HasText(tr.HideInactive) {
		t.Fatal("the stage pane did not show")
	}
	if err := tt.Click(paneNames[aboutTab](tr)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(tr.HideInactive) || !tt.HasText(tr.CheckUpdates) {
		t.Fatal("the about pane did not take the stage pane's place")
	}
}

// Another language makes the window anew in its words.
func TestSettingsLanguage(t *testing.T) {
	sw, tt := settingsTester(t, 0)
	tr := sw.a.tr()
	if err := tt.Click(tr.Language); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(i18n.SimplifiedChinese.Name()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if sw.a.settings.Language != i18n.SimplifiedChinese {
		t.Fatalf("language %q", sw.a.settings.Language)
	}
	zh := i18n.For(i18n.SimplifiedChinese)
	for _, s := range []string{zh.TabGeneral, zh.TabAbout, zh.Language, zh.Displays} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the new language", s)
		}
	}
	if tt.HasText(tr.TabAbout) {
		t.Error("the sidebar still has the old language's names")
	}
}

// A check for updates coming back shows its release on the about pane,
// and the red dot, which the setting that turns checks off takes away.
func TestSettingsRelease(t *testing.T) {
	sw, tt := settingsTester(t, aboutTab)
	tr := sw.a.tr()
	line := fmt.Sprintf(tr.LatestVersion, "9.9.9")
	if tt.HasText(line) {
		t.Fatal("a release shows before any check")
	}
	sw.a.latest = update.Release{Version: "9.9.9", URL: update.ReleasesURL}
	sw.a.published = sw.a.latest
	sw.redraw()
	tt.Frame()
	if !tt.HasText(line) || !tt.HasText(tr.Download) {
		t.Fatal("the release found does not show")
	}
	if err := tt.Click(tr.CheckUpdates); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if sw.a.settings.CheckUpdates || tt.HasText(line) {
		t.Fatal("the release still shows with checks off")
	}
	if !tt.Focused(tr.CheckUpdates) && !tt.HasText(tr.CheckUpdates) {
		t.Fatal("the switch went")
	}
}

// Removing an app from a list remakes the list's rows alone, and the app
// is gone from the settings.
func TestSettingsListRemove(t *testing.T) {
	sw, tt := settingsTester(t, 0)
	sw.a.settings.Companions = []string{"notepad", "mspaint"}
	sw.load()
	sw.tab.Set(4)
	tt.Frame()
	if !tt.HasText("notepad") || !tt.HasText("mspaint") {
		t.Fatal("the companions do not show")
	}
	if err := tt.Click(sw.a.tr().Remove); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(sw.a.settings.Companions, []string{"mspaint"}) {
		t.Fatalf("companions %v", sw.a.settings.Companions)
	}
	if tt.HasText("notepad") || !tt.HasText("mspaint") {
		t.Fatal("the list does not show what is left")
	}
}

// The shortcut for exceptions is recorded by pressing it, with the one in use
// let go meanwhile, taken away by its button, and put back to the default by
// the other.
func TestSettingsExceptionKey(t *testing.T) {
	sw, tt := settingsTester(t, shortcutsTab)
	tr := sw.a.tr()
	key := func() string { return sw.a.settings.ExceptionKey }
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !tt.HasText(settings.DefaultExceptionKey) {
		t.Fatalf("the default does not show: %q", tt.Texts())
	}
	click(settings.DefaultExceptionKey)
	if !sw.a.recordingKey {
		t.Fatal("the shortcut in use is not let go while another is recorded")
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyE)
	tt.Frame()
	if key() != "Ctrl+Alt+E" || sw.a.recordingKey || !tt.HasText("Ctrl+Alt+E") {
		t.Fatalf("recorded %q, still recording %v: %q", key(), sw.a.recordingKey, tt.Texts())
	}
	// One every app uses, or another program has, is refused, and the field
	// goes on recording.
	click("Ctrl+Alt+E")
	tt.Key(ui.Ctrl, ui.KeyC)
	tt.Frame()
	if key() != "Ctrl+Alt+E" || !tt.HasText(tr.ShortcutEveryday) {
		t.Fatalf("Ctrl+C: %q, %q", key(), tt.Texts())
	}
	sw.keyFree = func(k string) bool { return k != "Ctrl+Alt+T" }
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyT)
	tt.Frame()
	if key() != "Ctrl+Alt+E" || !tt.HasText(tr.ShortcutTaken) || !sw.a.recordingKey {
		t.Fatalf("one another program has: %q, %q", key(), tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if key() != "Ctrl+Alt+E" || sw.a.recordingKey {
		t.Fatalf("Escape: %q, still recording %v", key(), sw.a.recordingKey)
	}
	click("Ctrl+Alt+E")
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if key() != "" || !tt.HasText(tr.ShortcutNone) {
		t.Fatalf("removed: %q, %q", key(), tt.Texts())
	}
	click(tr.RestoreDefault)
	if key() != settings.DefaultExceptionKey || !tt.HasText(settings.DefaultExceptionKey) {
		t.Fatalf("restored: %q, %q", key(), tt.Texts())
	}
	// Refused as the app started, the pane says so.
	sw.a.exceptionKeyTaken = true
	sw.redraw()
	tt.Frame()
	if !tt.HasText(tr.ShortcutTaken) {
		t.Fatal("a shortcut another program has first is not told")
	}
}

// The field recording a shortcut asks for it in the language of the
// settings, though its words are MyGo's, also once the language changed.
func TestSettingsRecorderSpeaksTheLanguage(t *testing.T) {
	sw, tt := settingsTester(t, shortcutsTab)
	for _, l := range []i18n.Lang{i18n.SimplifiedChinese, i18n.Japanese, i18n.English} {
		sw.a.settings.Language = l
		sw.a.sayControls()
		sw.load()
		tt.Frame()
		if err := tt.Click(settings.DefaultExceptionKey); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if want := sw.a.tr().PressShortcut; !tt.HasText(want) {
			t.Errorf("%s: recording shows %q, want %q", l, tt.Texts(), want)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
}

// The exceptions' tip names the shortcut as it is, and none once removed.
func TestShortcutOf(t *testing.T) {
	for in, want := range map[string]string{settings.DefaultExceptionKey: "Ctrl+Shift+D", "": "", "nonsense": "", "ctrl+alt+f5": "Ctrl+Alt+F5"} {
		if got := shortcutOf(in).Accelerator(); got != want {
			t.Errorf("%q reads %q, want %q", in, got, want)
		}
	}
}

// Flying the windows themselves is off until asked for.
func TestSettingsLiveFlights(t *testing.T) {
	sw, tt := settingsTester(t, 2)
	for _, want := range []bool{true, false} {
		if err := tt.Click(sw.a.tr().LiveFlights); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if sw.a.settings.LiveFlights != want {
			t.Fatalf("the setting is %v after the click, want %v", !want, want)
		}
	}
}

// The edge-only switch reaches the settings, and is out of reach for a fixed
// strip, which never hides.
func TestSettingsEdgeOnly(t *testing.T) {
	sw, tt := settingsTester(t, 1)
	tr := sw.a.tr()
	_ = tt.Click(tr.EdgeOnly)
	tt.Frame()
	if sw.a.settings.EdgeOnly {
		t.Fatal("the switch works with a fixed strip")
	}
	if err := tt.Click(tr.Floating); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []bool{true, false} {
		if err := tt.Click(tr.EdgeOnly); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if sw.a.settings.EdgeOnly != want {
			t.Fatalf("the setting is %v after the click, want %v", !want, want)
		}
	}
}

// stripBehind gives the settings window's App a strip, with no window of its
// own, so it counts as showing. away puts it out of sight.
func stripBehind(t *testing.T, sw *settingsWindow) (s *strip, away func()) {
	t.Helper()
	s, _, _ = testStrip(t)
	s.a, s.visible = sw.a, true
	sw.a.displays = []*display{s.d}
	return s, func() { s.shown, s.holdUntil = false, time.Time{} }
}

// turnSlider clicks the track of the pane's i-th slider from the top, at a
// part of its length.
func turnSlider(t *testing.T, tt *ui.Tester, i int, at float32) {
	t.Helper()
	var sliders []ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleSlider {
			sliders = append(sliders, info.Bounds)
		}
	}
	if i >= len(sliders) {
		t.Fatalf("no slider %d, only %d", i, len(sliders))
	}
	r := sliders[i]
	tt.ClickAt(ui.Point{X: r.X + r.W*at, Y: r.Y + r.H/2})
	tt.Frame()
}

// Setting how the strip looks brings out one that is away, even one only the
// screen's edge brings out, and leaves a fixed one as it is. The settings of
// when it shows, and of what a click on it does, bring nothing out.
func TestSettingsShowStrips(t *testing.T) {
	sw, tt := settingsTester(t, 1)
	tr := sw.a.tr()
	s, away := stripBehind(t, sw)
	var rested func()
	if sw.later == nil {
		t.Fatal("the window has nothing to wait with")
	}
	var waits []*time.Timer
	sw.later = func(d time.Duration, fn func()) *time.Timer {
		if d < 100*time.Millisecond || d > 300*time.Millisecond {
			t.Errorf("the slider rests %v", d)
		}
		rested = fn
		waits = append(waits, time.NewTimer(time.Hour))
		return waits[len(waits)-1]
	}
	// turn turns a slider, which has to change the setting that value reads.
	turn := func(name string, i int, at float32, value func(settings.Settings) float64) {
		t.Helper()
		old := value(sw.a.settings)
		turnSlider(t, tt, i, at)
		if rested != nil {
			if s.shown {
				t.Fatalf("the %s brought the strip out before it is applied", name)
			}
			rested()
			rested = nil
		}
		if value(sw.a.settings) == old {
			t.Fatalf("slider %d is not the %s, or changed nothing", i, name)
		}
	}
	tilt := func(s settings.Settings) float64 { return float64(s.Tilt) }

	away()
	turn("tilt", 4, 0.2, tilt)
	if s.shown || !s.holdUntil.IsZero() {
		t.Fatal("a fixed strip is held out")
	}
	for _, label := range []string{tr.Floating, tr.AutoHideSidebar, tr.EdgeOnly} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if s.shown {
			t.Fatalf("%q, of when the strip shows, brought it out", label)
		}
	}
	for _, label := range []string{tr.StageList, tr.MarkPrevious, tr.AllStages} {
		away()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !s.shown {
			t.Errorf("%q did not bring the strip out", label)
		}
	}
	// The last three come with the stage's own card, turned on above.
	for i, c := range []struct {
		name  string
		value func(settings.Settings) float64
		shows bool
	}{
		{"width", func(s settings.Settings) float64 { return s.Width }, true},
		{"spacing", func(s settings.Settings) float64 { return s.Spacing }, true},
		{"cards' place", func(s settings.Settings) float64 { return s.CardsAt }, true},
		{"icon size", func(s settings.Settings) float64 { return s.IconScale }, true},
		{"tilt", tilt, true},
		{"opacity of the stage's card", func(s settings.Settings) float64 { return s.StagedOpacity }, true},
		{"gray of the stage's card", func(s settings.Settings) float64 { return s.StagedGray }, true},
		{"time a click goes back", func(s settings.Settings) float64 { return s.StagedBack }, false},
	} {
		away()
		turn(c.name, i, 0.8, c.value)
		if s.shown != c.shows {
			t.Errorf("the %s: the strip is out %v, want %v", c.name, s.shown, c.shows)
		}
	}
	// The width is applied once its slider rests, however often it moved.
	turnSlider(t, tt, 0, 0.3)
	turnSlider(t, tt, 0, 0.5)
	if len(waits) != 3 {
		t.Fatalf("the width was to be applied %d times, want 3", len(waits))
	}
	if waits[1].Stop() || !waits[2].Stop() {
		t.Error("the width is applied while its slider still moves")
	}
}

// TestShowStrips: the settings bring out the strip of every display that has
// one, but where a full-screen app shows, though it is not in front, and
// none before the app is ready or as it quits.
func TestShowStrips(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	at := windowAt
	t.Cleanup(func() { windowAt = at })
	full := winapi.NewPane()
	defer winapi.DestroyPane(full)
	m := winapi.MonitorInfo(winapi.MonitorFromWindow(full)).Monitor
	winapi.SetWindowPos(full, 0, m.Left, m.Top, m.W(), m.H(), winapi.SwpNoActivate)

	s, _, _ := testStrip(t)
	o, _, _ := testStrip(t)
	a := s.a
	a.cat = catalog.New()
	o.a = a
	o.rect = o.rect.Offset(5000, 0)
	a.displays = []*display{s.d, newDisplay(winapi.Monitor{}), o.d}
	a.settings.Mode = settings.Floating
	windowAt = func(p winapi.Point) winapi.HWND {
		if o.rect.Contains(p) {
			return full
		}
		return 0
	}
	show := func() (bool, bool) {
		for _, x := range []*strip{s, o} {
			x.visible, x.shown, x.holdUntil = true, false, time.Time{}
		}
		a.showStrips()
		return s.shown, o.shown
	}
	if one, other := show(); !one || other {
		t.Errorf("out %v, and under the full-screen app %v", one, other)
	}
	a.settings.AutoHideSidebar = false
	if one, other := show(); !one || !other {
		t.Errorf("with auto-hide off, out %v and %v", one, other)
	}
	a.quitting = true
	if one, other := show(); one || other {
		t.Error("out as the app quits")
	}
	a.quitting, a.ready = false, false
	if one, other := show(); one || other {
		t.Error("out before the app is ready")
	}
}

// Sizing the overview's panel brings out the strip it is at the bottom of;
// sizing the button over the corner, which has a window of its own, does not.
func TestPanelSettingsShowStrips(t *testing.T) {
	sw, tt := settingsTester(t, 3)
	s, away := stripBehind(t, sw)
	sw.a.settings.Mode = settings.Floating
	sw.load()
	tt.Frame()
	for i, name := range []string{"width", "height", "opacity", "blur", "corner"} {
		away()
		old := sw.a.settings.Clone()
		turnSlider(t, tt, i, 0.3)
		if sw.a.settings.Equal(old) {
			t.Fatalf("the %s changed nothing", name)
		}
		if want := name != "corner"; s.shown != want {
			t.Errorf("the %s: the strip is out %v, want %v", name, s.shown, want)
		}
		// The corner button joined to the panel shows its part along with it.
		now := time.Now()
		if want := b2f(name != "corner"); i == 0 && s.panelNear(now) != want {
			t.Errorf("the %s: the panel shows %v, want %v", name, s.panelNear(now), want)
		}
		if s.panelNear(now.Add(2*panelPeek)) != 0 {
			t.Errorf("the %s: the panel stays", name)
		}
	}
}
