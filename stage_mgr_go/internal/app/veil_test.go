package app

import (
	"image"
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

// solid is a picture of the screen at r, all of one gray.
func solid(r winapi.Rect) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, int(r.W()), int(r.H())))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	return img
}

// A window that takes off takes all of itself along: what is left in the
// veil is around it, the corners it is rounded by included. One that lands
// leaves the line around it.
func TestVeilLeavesWindowsOut(t *testing.T) {
	was := roundWindows
	defer func() { roundWindows = was }()
	roundWindows = true
	area := winapi.Rect{Right: 2000, Bottom: 1500}
	at := poseOf(winapi.Rect{Left: 200, Top: 300, Right: 1200, Bottom: 1000})
	// shows is how opaque the veil is at a point of the screen.
	shows := func(ring winapi.Ring, x, y int32) uint8 {
		for _, b := range veilBands(area, []winapi.Rect{ring.Inner}, 1) {
			if b.Contains(winapi.Point{X: x, Y: y}) {
				img := solid(b)
				punch(img, b, []winapi.Ring{ring}, winapi.Rect{}, 1)
				return img.RGBAAt(int(x-b.Left), int(y-b.Top)).A
			}
		}
		return 0
	}
	leaving, landing := leavingRing(at, 0, 1), ringOf(at, 2, true, 0, 1)
	for _, c := range []struct {
		name string
		ring winapi.Ring
		x, y int32
		want uint8
	}{
		{"left of it", leaving, 199, 650, 200},
		{"above it", leaving, 700, 299, 200},
		{"right of it", leaving, 1200, 650, 200},
		{"below it", leaving, 700, 1000, 200},
		{"past its rounded corner", leaving, 200, 300, 200},
		{"past the opposite one", leaving, 1199, 999, 200},
		{"its left edge", leaving, 200, 650, 0},
		{"its top edge", leaving, 700, 300, 0},
		{"its right edge", leaving, 1199, 650, 0},
		{"its bottom edge", leaving, 700, 999, 0},
		{"within its corner", leaving, 204, 304, 0},
		{"a square corner", leavingRing(at, 1, 1), 200, 300, 0},
		{"the line around one landing", landing, 201, 650, 200},
		{"within that line", landing, 202, 650, 0},
	} {
		if got := shows(c.ring, c.x, c.y); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	// Nothing of a band within the window is left to show.
	b := winapi.Rect{Left: 300, Top: 300, Right: 1100, Bottom: 310}
	if punch(solid(b), b, []winapi.Ring{leaving}, winapi.Rect{}, 1) {
		t.Error("a band within the window shows")
	}
}

// The veil leaves the cards out, on either side, without an edge beside them.
func TestVeilLeavesCardsOut(t *testing.T) {
	s, _, _ := testStrip(t)
	for _, right := range []bool{false, true} {
		s.placed = right
		cards := s.d.cardColumn()
		for i, r := range layoutStrip(3, 200, 900, 0, 20, defPanel, 0, 0.5, right).cards {
			// Turned, a card reaches less far than its place.
			outer := winapi.Point{X: int32(r.X) + 1, Y: int32(r.Y)}
			if right {
				outer.X = int32(r.X+r.W) - 1
			}
			if !cards.Contains(outer) {
				t.Errorf("right=%v: card %d at %v is not in %v", right, i, r, cards)
			}
		}
		if cards.W() >= s.rect.W() || cards.H() != s.rect.H() {
			t.Errorf("right=%v: %v leaves no room beside the cards of %v", right, cards, s.rect)
		}
		b := winapi.Rect{Left: -50, Top: 100, Right: 250, Bottom: 110}
		img := solid(b)
		punch(img, b, nil, cards, 1)
		// From the cards toward the stage.
		x, step := cards.Right, int32(1)
		if right {
			x, step = cards.Left-1, -1
		}
		if a := img.RGBAAt(int(x-step-b.Left), 5).A; a != 0 {
			t.Errorf("right=%v: the veil is over the cards, at %d", right, a)
		}
		last := uint8(0)
		for i := range int32(veilSoft + 1) {
			a := img.RGBAAt(int(x+i*step-b.Left), 5).A
			if a <= last || a-last > 40 {
				t.Errorf("right=%v: %d pixels beside the cards it goes from %d to %d", right, i, last, a)
			}
			last = a
		}
		if last != 200 {
			t.Errorf("right=%v: the veil never shows whole", right)
		}
	}
	if r := (&display{}).cardColumn(); !r.Empty() {
		t.Errorf("no strip, yet cards at %v", r)
	}
}

// A veil of a whole 5K display, off the main thread but in the way of the
// flights all the same.
func BenchmarkPunch(b *testing.B) {
	band := winapi.Rect{Right: 5120, Bottom: 2880}
	img := solid(band)
	ring := winapi.Ring{Inner: band.Inset(20), Radius: 16}
	for b.Loop() {
		punch(img, band, []winapi.Ring{ring}, winapi.Rect{Right: 350, Bottom: 2880}, 2)
	}
}
