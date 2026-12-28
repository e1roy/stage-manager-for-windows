package app

import (
	"testing"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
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
