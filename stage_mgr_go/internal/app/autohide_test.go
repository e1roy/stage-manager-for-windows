package app

import (
	"testing"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

func TestFills(t *testing.T) {
	full := winapi.Rect{Left: 1920, Right: 3840, Bottom: 1080}
	over := winapi.Rect{Left: 1912, Top: -8, Right: 3848, Bottom: 1088}
	for _, c := range []struct {
		name   string
		r      winapi.Rect
		zoomed bool
		want   bool
	}{
		{"full screen", full, false, true},
		{"full screen, still maximized", full, true, true},
		{"larger than the display", over, false, true},
		{"maximized, no taskbar", over, true, false},
		{"short of the taskbar", winapi.Rect{Left: 1920, Right: 3840, Bottom: 1040}, false, false},
	} {
		if got := fills(c.r, full, c.zoomed); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Exceptions stay out of the windows the stages, cards and captures go by.
func TestExceptionsAreSortedOut(t *testing.T) {
	a := &App{settings: settings.Default().WithCompanion(`C:\Games\Game.exe`, true)}
	a.sortOut([]catalog.Window{{HWND: 1, Exe: `C:\Games\Game.exe`}, {HWND: 2, Exe: `C:\Apps\Notes.exe`}, {HWND: 3}})
	if len(a.free) != 1 || a.free[0].HWND != 1 {
		t.Errorf("free %v", a.free)
	}
	if len(a.windows) != 2 || a.windows[0].HWND != 2 || a.windows[1].HWND != 3 {
		t.Errorf("arranged %v", a.windows)
	}
	if _, ok := a.listed(1); ok {
		t.Error("an exception is listed")
	}
}

// An exception's window hides the strip only from over its cards.
func TestUnderTheStrip(t *testing.T) {
	d := &display{}
	s := &strip{d: d, scale: 2, rect: winapi.Rect{Left: 1000, Right: 1400, Bottom: 2000}}
	low := winapi.Rect{Left: 1000, Top: 1500, Right: 3000, Bottom: 2000}
	if !s.under(low) {
		t.Error("a window on a strip without cards is not over it")
	}
	// The cards take the pixels from 400 to 1200.
	d.layout.cards = []ui.Rect{{X: 10, Y: 200, W: 150, H: 150}, {X: 10, Y: 450, W: 150, H: 150}}
	for _, c := range []struct {
		name  string
		frame winapi.Rect
		want  bool
	}{
		{"maximized", winapi.Rect{Left: 1000, Right: 4000, Bottom: 2000}, true},
		{"over the edge of the cards", winapi.Rect{Left: 1390, Top: 500, Right: 2000, Bottom: 900}, true},
		{"beside the strip", winapi.Rect{Left: 1400, Right: 4000, Bottom: 2000}, false},
		{"below the cards", low, false},
	} {
		if got := s.under(c.frame); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
