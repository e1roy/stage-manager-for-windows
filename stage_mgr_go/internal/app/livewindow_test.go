package app

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestLiveShare: a window in flight is its still at the size of a card, at
// any scale, and the window itself well before it is as large as on the
// stage.
func TestLiveShare(t *testing.T) {
	for _, scale := range []float64{1, 1.5, 2, 3} {
		card := maxCardHeight * cardHoverLift * scale
		if s := liveShare(card, scale); s != 0 {
			t.Errorf("at %v, a card shows %v of the window live", scale, s)
		}
		last := float32(0)
		for h := card; h < 1000*scale; h += 10 {
			s := liveShare(h, scale)
			if s < last {
				t.Fatalf("at %v, the live picture fades again at %v", scale, h)
			}
			last = s
		}
		if last != 1 {
			t.Errorf("at %v, a large window is only %v live", scale, last)
		}
	}
}

// TestLiveFlightHidesStill: once DWM shows all of the window, the layer draws
// nothing under it but its shadow, which stays outside, or the still would
// show in the frame the real window takes over. Smaller, the still shows.
func TestLiveFlightHidesStill(t *testing.T) {
	blue, white := color.RGBA{0, 0, 255, 255}, color.RGBA{255, 255, 255, 255}
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	draw.Draw(img, img.Rect, image.NewUniform(blue), image.Point{}, draw.Src)
	for _, c := range []struct {
		name string
		h    float64
		live *liveWindow
		want color.RGBA
	}{
		{"large, live", 600, &liveWindow{}, white},
		{"large, with no live picture", 600, nil, blue},
		{"as small as a card, live", 170, &liveWindow{}, blue},
	} {
		at := pose{x: 100, y: 80, w: 500, h: c.h}
		l := &layer{rect: winapi.Rect{Right: 800, Bottom: 800}, scale: 1}
		sh := windowShade(true)
		l.list = []flight{{still: ui.NewBitmap(img), from: at, to: at, shade: sh, toShade: sh, border: 1, fromOp: 1, toOp: 1, live: c.live}}
		tt := ui.NewTester(func() {
			ui.Box().Style(pos(0, 0, 800, 800), style.Background(style.RGB(255, 255, 255)))
			l.view()
		}, 800, 800)
		l.trip = &trip{phase: tripFlying, span: time.Hour, start: tt.Now(), land: func() {}}
		l.v.redraw()
		tt.Frame()
		for _, p := range []image.Point{{350, 165}, {110, 90}} {
			if got := tt.Image().RGBAAt(p.X, p.Y); got != c.want {
				t.Errorf("%s: %v at %v, want %v", c.name, got, p, c.want)
			}
		}
		if got := tt.Image().RGBAAt(350, 80+int(c.h)+6); got == white {
			t.Errorf("%s: no shadow below", c.name)
		}
	}
}

// TestLiveStills: with the windows themselves in flight, nothing is captured
// larger than a card, neither for the pointer on a card nor at high quality,
// and a switch waits for no still to be unpacked.
func TestLiveStills(t *testing.T) {
	const h = winapi.HWND(0x7ffffff0)
	for _, live := range []bool{false, true} {
		m := newMedia()
		s := settings.Default()
		s.Quality, s.LiveFlights = settings.High, live
		m.apply(s)
		asked := make(chan int, 4)
		m.shoot = func(_ winapi.HWND, height int) *image.RGBA {
			asked <- height
			return nil
		}
		m.capture([]winapi.HWND{h}, false, time.Millisecond, nil)
		if got := <-asked; live && got != cardStillHeight(1) {
			t.Errorf("a still is taken %d tall, want a card's", got)
		}
		img := noisy(300, 200)
		m.take([]shot{{h: h, img: img, card: img}})
		m.preview([]catalog.Window{{HWND: h}})
		select {
		case <-asked:
			if live {
				t.Error("the pointer on a card had the window captured")
			}
		case <-time.After(50 * time.Millisecond):
			if !live {
				t.Error("the pointer on a card did not have the window captured")
			}
		}
		if !live {
			continue
		}
		st := m.stills[h]
		st.packed, st.img = pack(img), nil
		ready := false
		m.depart([]winapi.HWND{h}, nil, false, nil, func() { ready = true })
		if !ready || st.waking {
			t.Error("the switch waited for a still to be unpacked")
		}
	}
}
