package app

import (
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

// The ring goes around a window with room for its glow, and over the edge
// of one that reaches the edge of the display, where it would not be seen
// outside. Its window never covers the whole display.
func TestRingBounds(t *testing.T) {
	mon := winapi.Rect{Left: 1920, Right: 1920 + 2560, Bottom: 1440}
	work := mon
	work.Bottom -= 72
	frame := winapi.Rect{Left: 2400, Top: 300, Right: 3400, Bottom: 1000}
	win, around := ringBounds(frame, mon, work, 1.5)
	if around != frame.Inset(-5) || win != around.Inset(-27) {
		t.Fatalf("around a window at 150%%: ring %+v in %+v", around, win)
	}
	if win, around = ringBounds(work, mon, work, 1.5); around != work || win != work {
		t.Fatalf("around a maximized window: ring %+v in %+v", around, win)
	}
	if win, around = ringBounds(mon, mon, work, 1.5); around != mon || win.Bottom != mon.Bottom-1 {
		t.Fatalf("around a window over the whole display: ring %+v in %+v", around, win)
	}
	// Half off the display's left edge, the ring closes at the edge.
	frame.Left = 1800
	if win, around = ringBounds(frame, mon, work, 1); around.Left != mon.Left || win.Left != mon.Left || around.Right != frame.Right+ringWidth {
		t.Fatalf("around a window half off the display: ring %+v in %+v", around, win)
	}
}

// The pill is at the bottom of the work area, in its middle, and no wider.
func TestPillBounds(t *testing.T) {
	work := winapi.Rect{Left: 1920, Right: 1920 + 2560, Bottom: 1368}
	r := pillBounds(work, 1.5)
	if r.W() != 960 || r.Left-work.Left != work.Right-r.Right || r.Bottom != work.Bottom-42 {
		t.Fatalf("the pill is at %+v", r)
	}
	if r = pillBounds(winapi.Rect{Right: 500, Bottom: 800}, 1); r.Left != 0 || r.W() != 500 {
		t.Fatalf("on a narrow display the pill is at %+v", r)
	}
}

func testNotice(joined bool) *notice {
	a := &App{settings: settings.Default()}
	a.settings.Language = "zh-Hans"
	n := &notice{a: a, joined: joined, name: "记事本", at: time.Now().Add(-ringPulse), around: ui.Rect{X: ringPad, Y: ringPad, W: 400, H: 260}, round: windowRadius + ringWidth}
	n.ring, n.pill = &noticeWindow{v: newSurface(), on: true}, &noticeWindow{v: newSurface(), on: true}
	return n
}

// An app made an exception left Stage Manager, and one that is no longer an
// exception joined it: the words follow the app's name and change in place.
func TestNoticeWords(t *testing.T) {
	n := testNotice(true)
	tt := ui.NewTester(n.pillView, pillWidth, pillHeight)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("记事本") || !tt.HasText("已加入台前调度") {
		t.Fatalf("an app that joined says %q", tt.Texts())
	}
	n.joined = false
	n.pill.v.redraw()
	tt.Frame()
	if !tt.HasText("从台前调度中移除") || tt.HasText("已加入台前调度") {
		t.Fatalf("an app that left says %q", tt.Texts())
	}
}

// The notice fades in from nothing, also as it is first drawn, and out, and
// asks for no frames while it only stays.
func TestNoticeFades(t *testing.T) {
	n := testNotice(true)
	tt := ui.NewTester(n.pillView, pillWidth, pillHeight)
	defer tt.Close()
	tw := n.pill.v.tweens["shown"]
	if tw == nil {
		t.Fatal("nothing drawn")
	}
	if k, _ := tw.value(tt.Now()); k > 0.1 {
		t.Fatalf("it begins shown %v", k)
	}
	run := func() float32 {
		for range 60 {
			tt.Frame()
		}
		k, rest := tw.value(tt.Now())
		if !rest || n.pill.v.dirty || n.pill.v.anyDirty() {
			t.Fatalf("still moving at %v", k)
		}
		return k
	}
	if k := run(); k != 1 {
		t.Fatalf("it comes in to %v", k)
	}
	n.pill.on = false
	n.pill.v.redraw()
	if k := run(); k != 0 {
		t.Fatalf("it fades to %v", k)
	}
}
