package app

import (
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

// The veil goes all around the window, within the display, and leaves its
// middle, where the flight shows, alone.
func TestVeilBands(t *testing.T) {
	area := winapi.Rect{Right: 2000, Bottom: 1500}
	r := winapi.Rect{Left: 50, Top: 400, Right: 1000, Bottom: 1100}
	bands := veilBands(area, []winapi.Rect{r}, 1)
	covered := func(x, y int32) (n int) {
		for _, b := range bands {
			if b.Contains(winapi.Point{X: x, Y: y}) {
				n++
			}
		}
		return n
	}
	for _, p := range [][2]int32{{0, 700}, {49, 700}, {50, 400}, {51, 1099}, {999, 401}, {1001, 700}, {500, 399}, {500, 1100}, {1099, 1199}} {
		if n := covered(p[0], p[1]); n != 1 {
			t.Errorf("%v is in %d bands, want 1", p, n)
		}
	}
	for _, p := range [][2]int32{{500, 700}, {60, 700}, {1100, 700}, {500, 1200}} {
		if n := covered(p[0], p[1]); n != 0 {
			t.Errorf("%v is in %d bands, want none", p, n)
		}
	}
	for _, b := range bands {
		if b.Left < area.Left || b.Empty() {
			t.Errorf("band %v is off the display, or empty", b)
		}
	}
}

// It holds until it is lifted, then fades without a jump.
func TestVeilFades(t *testing.T) {
	now := time.Now()
	var none *veil
	v := &veil{span: veilIn}
	if none.opacity(now) != 0 || v.opacity(now.Add(time.Hour)) != 1 {
		t.Error("no veil shows, or one not lifted fades")
	}
	v.fades = now
	last := float32(1)
	for d := time.Duration(0); d <= veilIn; d += 8 * time.Millisecond {
		op := v.opacity(now.Add(d))
		if op > last || last-op > 0.15 {
			t.Errorf("%v in: from %v to %v", d, last, op)
		}
		last = op
	}
	if v.opacity(now.Add(veilIn)) != 0 {
		t.Error("it does not go")
	}
}
