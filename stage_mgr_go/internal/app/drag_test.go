package app

import (
	"testing"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

// A window dragged into the strip goes back to where the drag began, or,
// restored by the drag from maximized or snapped, to where it was before
// that; one resized over the strip is not dragged there.
func TestCardHome(t *testing.T) {
	normal := winapi.Rect{Left: 300, Top: 200, Right: 1100, Bottom: 800}
	full := winapi.Rect{Left: -8, Top: -8, Right: 1928, Bottom: 1048}
	half := winapi.Rect{Left: 953, Top: 0, Right: 1927, Bottom: 1047}
	for _, c := range []struct {
		name     string
		from, to winapi.Rect
		snapped  bool
		home     winapi.Rect
		ok       bool
	}{
		{"moved", normal, normal.Offset(-280, 40), false, normal, true},
		{"maximized", full, winapi.Rect{Left: -200, Top: 90, Right: 600, Bottom: 690}, false, normal, true},
		{"snapped", half, winapi.Rect{Left: -200, Top: 90, Right: 600, Bottom: 690}, false, normal, true},
		{"snapped as it is let go", normal, winapi.Rect{Left: -7, Top: 0, Right: 967, Bottom: 1047}, true, winapi.Rect{}, false},
		{"maximized as it is let go", normal, full, true, winapi.Rect{}, false},
		{"left border", normal, winapi.Rect{Left: 20, Top: 200, Right: 1100, Bottom: 800}, false, winapi.Rect{}, false},
		{"bottom left corner", normal, winapi.Rect{Left: 20, Top: 200, Right: 1100, Bottom: 900}, false, winapi.Rect{}, false},
		{"snapped, left border", half, winapi.Rect{Left: 100, Top: 0, Right: 1927, Bottom: 1047}, false, winapi.Rect{}, false},
	} {
		g := &drag{from: c.from, normal: normal}
		if home, ok := g.cardHome(c.to, c.snapped); ok != c.ok || home != c.home {
			t.Errorf("%s: home %v, %v, want %v, %v", c.name, home, ok, c.home, c.ok)
		}
	}
}

// The corners of the edge bring no strip out, but keep one that is.
func TestEdgeWakes(t *testing.T) {
	m := winapi.Rect{Top: 100, Bottom: 2100}
	for _, c := range []struct {
		y     int32
		shown bool
		want  bool
	}{
		{100, false, false}, {259, false, false}, {260, false, true}, {1100, false, true},
		{1939, false, true}, {1940, false, false}, {2099, false, false},
		{100, true, true}, {2099, true, true}, {2100, true, false},
	} {
		if got := edgeWakes(c.y, m, 2, c.shown); got != c.want {
			t.Errorf("at %d, shown %v: %v", c.y, c.shown, got)
		}
	}
}
