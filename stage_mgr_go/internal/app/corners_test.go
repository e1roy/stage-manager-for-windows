package app

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/appshadow"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestWindowCorners: a window flies with the corners Windows gives it,
// rounded on Windows 11 and square on Windows 10, or they jump as it lands.
func TestWindowCorners(t *testing.T) {
	was := roundWindows
	defer func() { roundWindows = was }()
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	blue := color.RGBA{0, 0, 255, 255}
	draw.Draw(img, img.Rect, image.NewUniform(blue), image.Point{}, draw.Src)
	at := pose{x: 100, y: 80, w: 400, h: 300}
	for _, round := range []bool{true, false} {
		roundWindows = round
		if want := map[bool]float32{true: 8}[round]; stillRadius(1000) != want || tileRadius(1000) != want {
			t.Errorf("round=%v: radii %v and %v, want %v", round, stillRadius(1000), tileRadius(1000), want)
		}
		l := &layer{rect: winapi.Rect{Right: 700, Bottom: 500}, scale: 1}
		l.list = []flight{{still: ui.NewBitmap(img), from: at, to: at, fromOp: 1, toOp: 1}}
		tt := ui.NewTester(func() {
			ui.Box().Style(pos(0, 0, 700, 500), style.Background(style.RGB(255, 255, 255)))
			l.view()
		}, 700, 500)
		l.trip = &trip{phase: tripFlying, span: time.Hour, start: tt.Now(), land: func() {}}
		l.v.redraw()
		tt.Frame()
		for _, p := range []image.Point{{100, 80}, {499, 80}, {100, 379}, {499, 379}} {
			if filled := tt.Image().RGBAAt(p.X, p.Y) == blue; filled == round {
				t.Errorf("round=%v: the corner at %v filled is %v", round, p, filled)
			}
		}
	}
}

// TestSquareWindowCorners: a window Windows does not round, as a snapped
// one, lands square on Windows 11 too, and rounds on the way to its card.
func TestSquareWindowCorners(t *testing.T) {
	was := roundWindows
	defer func() { roundWindows = was }()
	roundWindows = true
	blue := color.RGBA{0, 0, 255, 255}
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	draw.Draw(img, img.Rect, image.NewUniform(blue), image.Point{}, draw.Src)
	at := pose{x: 100, y: 80, w: 400, h: 300}
	for _, phase := range []tripPhase{tripFlying, tripLanded} {
		l := &layer{rect: winapi.Rect{Right: 700, Bottom: 500}, scale: 1}
		sh := ownShade(false, nil, false, 1)
		l.list = []flight{{still: ui.NewBitmap(img), from: at, to: at, shade: sh, toShade: sh, fromOp: 1, toOp: 1}}
		tt := ui.NewTester(l.view, 700, 500)
		l.trip = &trip{phase: phase, span: time.Hour, start: tt.Now(), land: func() {}}
		l.v.redraw()
		tt.Frame()
		if c := tt.Image().RGBAAt(100, 80); c != blue {
			t.Errorf("%v: the corner shows %v, want it filled", phase, c)
		}
	}
	if s := lerpShade(ownShade(true, nil, true, 1), cardShade(100), 0.5).square; s != 0.5 {
		t.Errorf("half-way to its card it is %v square, want 0.5", s)
	}
}

// TestOverviewShadowOnce: over the real windows and cards, the overview
// casts no shadow of its own on top of theirs.
func TestOverviewShadowOnce(t *testing.T) {
	under := func(phase overviewPhase) color.RGBA {
		o, _ := perfOverview()
		tile := o.tiles[0]
		tile.from = pose{x: 500, y: 300, w: 800, h: 500}
		tile.to, tile.fromSh, tile.toSh = tile.from, windowShade(true), windowShade(true)
		o.tiles = []ovTile{tile}
		o.phase, o.start, o.spreadFrom, o.spreadTo = phase, time.Time{}, 0, 0
		tt := ui.NewTester(func() {
			ui.Box().Style(pos(0, 0, 2560, 1392), style.Background(style.RGB(255, 255, 255)))
			o.view()
		}, 2560, 1392)
		tt.Frame()
		return tt.Image().RGBAAt(900, 812)
	}
	white := color.RGBA{255, 255, 255, 255}
	for _, phase := range []overviewPhase{ovHolding, ovLanded} {
		if c := under(phase); c != white {
			t.Errorf("%v: it casts a shadow, %v, over the real one", phase, c)
		}
	}
	if c := under(ovLanding); c == white {
		t.Error("landing, before the real windows show, it casts no shadow")
	}
}

// TestAppShadow: a window of an app that draws its own shadow flies with
// that shadow, as measured around the real one over white, at 200%.
func TestAppShadow(t *testing.T) {
	app := appshadow.For("WXWork.exe", "WeWorkWindow")
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	at := pose{x: 200, y: 160, w: 800, h: 600} // 100, 80 and 400 by 300 DIPs
	sh := ownShade(false, app, true, 0)
	l := &layer{rect: winapi.Rect{Right: 1400, Bottom: 1000}, scale: 2}
	l.list = []flight{{still: ui.NewBitmap(img), from: at, to: at, shade: sh, toShade: sh, border: 2, app: app, fromOp: 1, toOp: 1}}
	tt := ui.NewTester(func() {
		ui.Box().Style(pos(0, 0, 700, 500), style.Background(style.RGB(255, 255, 255)))
		l.view()
	}, 700, 500)
	l.trip = &trip{phase: tripFlying, span: time.Hour, start: tt.Now(), land: func() {}}
	l.v.redraw()
	tt.Frame()
	got := tt.Image()
	for _, c := range []struct {
		where string
		p     image.Point
		want  int
	}{
		{"the line beside", image.Pt(99, 230), 190}, {"beside", image.Pt(98, 230), 237}, {"beside", image.Pt(95, 230), 246}, {"beside", image.Pt(500+6, 230), 250},
		{"the line above", image.Pt(300, 79), 204}, {"above", image.Pt(300, 78), 251},
		{"the line below", image.Pt(300, 380), 177}, {"below", image.Pt(300, 381), 218}, {"below", image.Pt(300, 386), 235}, {"below", image.Pt(300, 392), 251},
	} {
		if v := int(got.RGBAAt(c.p.X, c.p.Y).G); v < c.want-4 || v > c.want+4 {
			t.Errorf("%s, %v: %d, measured %d", c.where, c.p, v, c.want)
		}
	}
}
