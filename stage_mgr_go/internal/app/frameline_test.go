package app

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestFrameLine: a flight about to land shows the line Windows draws around
// the window, and once the real window is under it leaves that line to show
// through, the picture inside not changing: anything else flashes all around
// the window as it lands.
func TestFrameLine(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{0, 0, 255, 255}), image.Point{}, draw.Src)
	// A mark inside, to tell whether the picture moves.
	draw.Draw(img, image.Rect(100, 100, 120, 120), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	at := pose{x: 100, y: 80, w: 400, h: 300}
	sh := windowShade(true)
	sh.ambient, sh.key = 0, 0 // the line alone
	l := &layer{rect: winapi.Rect{Right: 700, Bottom: 500}, scale: 1}
	l.list = []flight{{still: ui.NewBitmap(img), from: at, to: at, shade: sh, toShade: sh, border: 2, fromOp: 1, toOp: 1}}
	tt := ui.NewTester(func() {
		ui.Box().Style(pos(0, 0, 700, 500), style.Background(style.RGB(227, 227, 227)))
		l.view()
	}, 700, 500)
	shows := func(phase tripPhase) *image.RGBA {
		l.trip = &trip{phase: phase, span: time.Hour, start: tt.Now(), land: func() {}}
		l.v.redraw()
		tt.Frame()
		return tt.Image()
	}
	near := func(got color.RGBA, r, g, b uint8) bool {
		d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
		return d(got.R, r) <= 2 && d(got.G, g) <= 2 && d(got.B, b) <= 2
	}
	flying, landed := shows(tripFlying), shows(tripLanded)
	for _, p := range []image.Point{{100, 230}, {101, 230}, {498, 230}, {499, 230}, {300, 80}, {300, 379}} {
		// As measured on the screen: e3 behind the line shows as b7.
		if c := flying.RGBAAt(p.X, p.Y); !near(c, 183, 183, 183) {
			t.Errorf("in flight, the line at %v is %v, want b7b7b7", p, c)
		}
		if c := landed.RGBAAt(p.X, p.Y); !near(c, 227, 227, 227) {
			t.Errorf("landed, %v shows %v rather than what is under it", p, c)
		}
	}
	for _, p := range []image.Point{{102, 230}, {497, 230}} {
		if c := flying.RGBAAt(p.X, p.Y); !near(c, 0, 0, 255) {
			t.Errorf("the picture at %v is %v, want blue right inside the line", p, c)
		}
	}
	for y := 90; y < 370; y++ {
		for x := 110; x < 490; x++ {
			if a, b := flying.RGBAAt(x, y), landed.RGBAAt(x, y); a != b {
				t.Fatalf("the picture changes as it lands: %v at %d,%d, then %v", a, x, y, b)
			}
		}
	}
	if cardShade(100).line != 0 || lerpShade(cardShade(100), windowShade(false), 0.5).line != 0.5 {
		t.Error("the line does not fade in between a card and the window")
	}
}

// TestLandedStillInPlace: over its real window, a still shows every pixel
// where the window has it. The still is what is within the line around the
// window; drawn any larger or smaller, the window seems to shrink or grow a
// little as it lands.
func TestLandedStillInPlace(t *testing.T) {
	const w, h, line = 400, 300, 2
	img := image.NewRGBA(image.Rect(0, 0, w-2*line, h-2*line))
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			img.SetRGBA(x, y, color.RGBA{uint8(x % 2 * 255), uint8(y % 2 * 255), uint8(x / 2), 255})
		}
	}
	at := pose{x: 100, y: 80, w: w, h: h}
	sh := windowShade(true)
	l := &layer{rect: winapi.Rect{Right: 700, Bottom: 500}, scale: 1}
	l.list = []flight{{still: ui.NewBitmap(img), from: at, to: at, shade: sh, toShade: sh, border: line, fromOp: 1, toOp: 1}}
	tt := ui.NewTester(l.view, 700, 500)
	l.trip = &trip{phase: tripLanded, span: time.Hour, start: tt.Now(), land: func() {}}
	l.v.redraw()
	tt.Frame()
	got := tt.Image()
	for y := 10; y < img.Rect.Dy()-10; y++ {
		for x := range img.Rect.Dx() {
			if a, b := got.RGBAAt(100+line+x, 80+line+y), img.RGBAAt(x, y); a != b {
				t.Fatalf("pixel %d,%d of the still shows as %v, want %v", x, y, a, b)
			}
		}
	}
}
