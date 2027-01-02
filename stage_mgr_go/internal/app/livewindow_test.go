package app

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestLiveSpan: on any display, a window is turned as its card is in it, is
// upright before its live picture, which cannot be turned, shows at all, and
// is all live well before it lands. Its still is never blown up by much.
func TestLiveSpan(t *testing.T) {
	for _, scale := range []float64{1, 1.5, 2, 3} {
		for _, dips := range []float64{300, 500, 700, 1000, 1400} {
			card, stage := maxCardHeight*scale, dips*scale
			s := liveSpanOf(card, stage)
			if s == (liveSpan{}) {
				if stage > plainStillHeight*1.3 {
					t.Errorf("at %v, a window %v tall flies as a blurred still", scale, stage)
				}
				continue
			}
			if s.share(card) != 0 || s.turn(card) != 1 {
				t.Errorf("at %v, a card of a window %v tall is %v live and keeps %v of its turn", scale, stage, s.share(card), s.turn(card))
			}
			if s.share(stage*0.95) != 1 || s.turn(stage) != 0 {
				t.Errorf("at %v, a window %v tall lands %v live with %v of its turn", scale, stage, s.share(stage*0.95), s.turn(stage))
			}
			share, turn := float32(0), float32(1)
			for h := card; h <= stage; h++ {
				a, b := s.share(h), s.turn(h)
				if a < share || b > turn {
					t.Fatalf("at %v, a window %v tall turns back at %v", scale, stage, h)
				}
				if a > 0 && b != 0 {
					t.Fatalf("at %v, a window %v tall is %v live at %v while it is turned", scale, stage, a, h)
				}
				share, turn = a, b
			}
			if s.from > plainStillHeight*1.5 && s.from > card*1.5 {
				t.Errorf("at %v, the still of a window %v tall is drawn %v tall", scale, stage, s.from)
			}
		}
	}
}

// TestLiveFade: as the one picture gives way to the other, they are together
// as opaque as the flight, so that one fading does not flicker.
func TestLiveFade(t *testing.T) {
	f := &flight{live: &liveWindow{}, span: liveSpan{card: 100, from: 600, full: 800}}
	for _, op := range []float32{1, 0.65, 0.2, 0} {
		for h := 100.0; h <= 900; h += 20 {
			at, still, under, _ := f.shown(pose{h: h, tilt: 24}, op)
			if got := still + under*(1-still); math.Abs(float64(got-op)) > 1e-5 {
				t.Fatalf("%v tall, %v opaque, it shows %v", h, op, got)
			}
			if under > 0 && at.tilt != 0 {
				t.Fatalf("%v tall, it is live and turned %v", h, at.tilt)
			}
		}
	}
	// With no live picture it turns the same, for a switch that has one to
	// take it over; with the setting off it flies as its card is turned.
	f.live = nil
	at, still, under, live := f.shown(pose{h: 300, tilt: 24}, 1)
	if want := 24 * f.span.turn(300); at.tilt != want || still != 1 || under != 0 || live != 0 {
		t.Errorf("with no live picture it is turned %v, want %v", at.tilt, want)
	}
	f.span = liveSpan{}
	if at, _, _, _ := f.shown(pose{h: 900, tilt: 24}, 1); at.tilt != 24 {
		t.Error("with the setting off, the still does not fly as it is")
	}
}

var (
	liveRed   = color.RGBA{255, 0, 0, 255}
	liveBlue  = color.RGBA{0, 0, 255, 255}
	liveWhite = color.RGBA{255, 255, 255, 255}
)

// liveFlight is a flight h pixels tall, resting at x and y, with a still of
// color c. Live, DWM takes it over from 500 pixels on.
func liveFlight(c color.RGBA, x, y, w, h float64, live bool) flight {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	at, sh := pose{x: x, y: y, w: w, h: h}, windowShade(true)
	f := flight{still: ui.NewBitmap(img), from: at, to: at, shade: sh, toShade: sh, border: 1, fromOp: 1, toOp: 1}
	if live {
		f.live, f.span = &liveWindow{}, liveSpan{card: 100, from: 400, full: 500}
	}
	return f
}

// drawLayer is what a layer draws of list over white. What DWM draws of the
// live ones goes under it, and is not in the picture: there it stays white.
func drawLayer(list ...flight) *image.RGBA {
	return drawOn(&layer{rect: winapi.Rect{Right: 800, Bottom: 800}, scale: 1}, list...)
}

func drawOn(l *layer, list ...flight) *image.RGBA {
	l.list = list
	tt := ui.NewTester(func() {
		ui.Box().Style(pos(0, 0, 800, 800), style.Background(style.RGB(255, 255, 255)))
		l.view()
	}, 800, 800)
	l.trip = &trip{phase: tripFlying, span: time.Hour, start: tt.Now(), land: func() {}}
	l.v.redraw()
	tt.Frame()
	return tt.Image()
}

// TestLiveFlightHidesStill: once DWM shows all of a window, the layer draws
// nothing over it but the shadow around it. Smaller, its still shows.
func TestLiveFlightHidesStill(t *testing.T) {
	for _, c := range []struct {
		name string
		h    float64
		live bool
		want color.RGBA
	}{
		{"large, live", 600, true, liveWhite},
		{"large, with no live picture", 600, false, liveBlue},
		{"as small as a card, live", 170, true, liveBlue},
	} {
		img := drawLayer(liveFlight(liveBlue, 100, 80, 500, c.h, c.live))
		for _, p := range []image.Point{{350, 165}, {110, 90}} {
			if got := img.RGBAAt(p.X, p.Y); got != c.want {
				t.Errorf("%s: %v at %v, want %v", c.name, got, p, c.want)
			}
		}
		if got := img.RGBAAt(350, 80+int(c.h)+6); got == liveWhite {
			t.Errorf("%s: no shadow below", c.name)
		}
	}
}

// TestLiveFlightsKeepTheirOrder: whichever of two windows that overlap is
// live, the one in front shows over the other.
func TestLiveFlightsKeepTheirOrder(t *testing.T) {
	// A small one in front of a large live one, which is under the layer.
	img := drawLayer(liveFlight(liveRed, 100, 100, 600, 600, true), liveFlight(liveBlue, 200, 200, 200, 150, true))
	if got := img.RGBAAt(300, 275); got != liveBlue {
		t.Errorf("the small window in front shows %v", got)
	}
	if got := img.RGBAAt(300, 360); got == liveWhite {
		t.Error("the small window casts no shadow on the large one")
	}
	// A large live one in front of a small one: where they overlap, the
	// layer leaves its place out, shadows included.
	img = drawLayer(liveFlight(liveBlue, 50, 200, 200, 150, true), liveFlight(liveRed, 150, 100, 600, 600, true))
	for _, c := range []struct {
		name string
		p    image.Point
		want color.RGBA
	}{
		{"the small window beside the large one", image.Point{100, 275}, liveBlue},
		{"the small window behind the large one", image.Point{200, 275}, liveWhite},
		{"its shadow on the large one", image.Point{200, 360}, liveWhite},
	} {
		if got := img.RGBAAt(c.p.X, c.p.Y); got != c.want {
			t.Errorf("%s: %v at %v, want %v", c.name, got, c.p, c.want)
		}
	}
	// Two live ones: the shadow of the one behind stays off the one in front.
	img = drawLayer(liveFlight(liveBlue, 50, 50, 500, 500, true), liveFlight(liveRed, 250, 200, 500, 550, true))
	if got := img.RGBAAt(400, 560); got != liveWhite {
		t.Errorf("the shadow of the window behind shows on the one in front: %v", got)
	}
	if got := img.RGBAAt(240, 400); got == liveWhite {
		t.Error("the window in front casts no shadow on the one behind")
	}
}

// TestLiveFlightsElsewhere: on a display off the origin, at another scale,
// what is left out is where the live window is.
func TestLiveFlightsElsewhere(t *testing.T) {
	l := &layer{rect: winapi.Rect{Left: -3000, Top: 200, Right: -1800, Bottom: 1400}, scale: 1.5}
	img := drawOn(l, liveFlight(liveBlue, -2900, 500, 300, 200, true), liveFlight(liveRed, -2750, 300, 900, 900, true))
	// The small window is from 67 to 267 across on the layer, and from 200 to
	// 333 down; the live one begins at 167.
	for x, want := range map[int]color.RGBA{75: liveBlue, 90: liveBlue, 175: liveWhite, 260: liveWhite} {
		if got := img.RGBAAt(x, 265); got != want {
			t.Errorf("%v at %d, want %v", got, x, want)
		}
	}
}

// TestLiveFadeKeepsTheOrder: a window behind one that fades shows through it
// bit by bit, and never comes in front of it at once.
func TestLiveFadeKeepsTheOrder(t *testing.T) {
	last := 256
	for _, op := range []float32{0.1, 0.3, 0.49, 0.51, 0.7, 0.9, 1} {
		front := liveFlight(liveRed, 100, 100, 600, 600, true)
		front.fromOp, front.toOp = op, op
		img := drawLayer(liveFlight(liveBlue, 200, 200, 200, 150, true), front)
		// How much of the blue one shows, over white.
		got := 255 - int(img.RGBAAt(300, 275).R)
		if want := 255 * (1 - op); math.Abs(float64(float32(got)-want)) > 3 {
			t.Errorf("behind one %v opaque, %d of 255 shows, want %v", op, got, want)
		}
		if got > last {
			t.Errorf("it shows more behind one %v opaque", op)
		}
		last = got
	}
}

// TestVeilStaysBehindLiveWindows: the picture of the screen a window leaves
// under is not drawn over it as it moves past its old outline.
func TestVeilStaysBehindLiveWindows(t *testing.T) {
	for _, landing := range []bool{false, true} {
		l := &layer{rect: winapi.Rect{Right: 800, Bottom: 800}, scale: 1, v: newSurface()}
		at := winapi.Rect{Left: 50, Top: 150, Right: 300, Bottom: 600}
		pic := solid(at)
		draw.Draw(pic, pic.Rect, image.NewUniform(liveRed), image.Point{}, draw.Src)
		l.veil = &veil{bands: []veilBand{{at, ui.NewBitmap(pic)}}}
		l.list = []flight{liveFlight(liveBlue, 200, 100, 550, 600, true)}
		l.trip = &trip{phase: tripFlying, span: time.Hour, land: func() {}, landing: landing}
		tt := ui.NewTester(func() {
			ui.Box().Style(pos(0, 0, 800, 800), style.Background(style.RGB(255, 255, 255)))
			l.view()
		}, 800, 800)
		l.trip.start = tt.Now()
		l.v.redraw()
		tt.Frame()
		beside, over := tt.Image().RGBAAt(60, 400), tt.Image().RGBAAt(250, 400)
		if beside == liveWhite {
			t.Errorf("landing %v: no veil beside the window", landing)
		}
		if (over == liveWhite) == landing {
			t.Errorf("landing %v: over the window the layer shows %v", landing, over)
		}
	}
}

// thumbs stands in for DWM's thumbnails, and lists those registered and not
// dropped, in turn, with what on.
func thumbs(t *testing.T) (list *[]winapi.HWND, hosts map[winapi.HWND]winapi.HWND) {
	reg, drop := registerThumb, dropThumb
	t.Cleanup(func() { registerThumb, dropThumb = reg, drop })
	list, hosts = new([]winapi.HWND), map[winapi.HWND]winapi.HWND{}
	registerThumb = func(dest, src winapi.HWND) (winapi.Thumbnail, bool) {
		*list = append(*list, src)
		hosts[src] = dest
		return winapi.Thumbnail(src), true
	}
	dropThumb = func(h winapi.Thumbnail) {
		*list = slices.DeleteFunc(*list, func(src winapi.HWND) bool { return winapi.Thumbnail(src) == h })
	}
	return list, hosts
}

// TestLiveWindowsRegistered: the windows are registered from the back, under
// the layer, only where they can show live, and are all let go of.
func TestLiveWindowsRegistered(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	got, hosts := thumbs(t)
	back, front, icon, small := hiddenPane(t), hiddenPane(t), hiddenPane(t), hiddenPane(t)
	for _, h := range []winapi.HWND{back, front, icon, small} {
		defer winapi.DestroyPane(h)
	}
	span := liveSpan{card: 100, from: 400, full: 500}
	list := func() []flight {
		return []flight{{hwnd: back, span: span, casts: true}, {hwnd: icon, span: span, casts: true},
			{hwnd: small, casts: true}, {hwnd: front, span: span, casts: true}}
	}
	still := func(h winapi.HWND) bool { return h != icon }
	a, d, _ := overviewApp(t)
	l := &layer{hwnd: 1, uhwnd: 2, v: newSurface(), list: list()}
	a.flights.layers[d.mon.Device] = l
	l.enliven(l.list, false, still)
	if len(*got) != 0 {
		t.Fatalf("with the setting off, %x are live", *got)
	}
	l.enliven(l.list, true, still)
	if want := []winapi.HWND{back, front}; !slices.Equal(*got, want) {
		t.Fatalf("live are %x, want %x", *got, want)
	}
	if hosts[back] != l.uhwnd || hosts[front] != l.uhwnd {
		t.Errorf("they show on %x, want the window under the layer", hosts)
	}

	// Taken over, they stay until their caller lets go of them.
	gone := l.takeLive()
	l.release()
	if len(*got) != 2 {
		t.Errorf("taken over, %x are left", *got)
	}
	for _, w := range gone {
		w.release()
		w.release() // once more does no harm
	}
	if len(*got) != 0 {
		t.Errorf("%x outlived their flights", *got)
	}

	// Stopped, with a switch on its way to fly them on, they stay in the air
	// while it waits for its stills. With none they go.
	l.list, l.trip = list(), &trip{phase: tripStopped, span: time.Hour}
	l.enliven(l.list, true, still)
	a.take(holdSwitch, &switchRequest{d: d})
	a.flights.handedOver(d)
	if l.trip == nil || len(*got) != 2 || len(a.flights.airborne(d, time.Now())) != 4 {
		t.Error("the flights went before the next switch set off")
	}
	a.letGo(holdSwitch)
	a.flights.handedOver(d)
	if l.trip != nil || l.list != nil || len(*got) != 0 {
		t.Errorf("with nothing to fly them on, %x stay in the air", *got)
	}
	// Flights of a switch under way are not its to take.
	l.list, l.trip = list(), &trip{phase: tripFlying}
	a.flights.ground(d)
	if l.trip == nil {
		t.Error("the flights of the switch under way went")
	}
}

// TestLivePlace: a live window is placed from the layer's corner, with the
// line around it in flight, and within that over the real one.
func TestLivePlace(t *testing.T) {
	w := &liveWindow{src: winapi.Rect{Left: 7, Right: 407, Bottom: 300}, border: 2}
	origin, at := winapi.Rect{Left: -1000, Top: 50}, pose{x: -900, y: 80, w: 400, h: 300}
	dest, src := w.place(origin, at, true)
	if want := (winapi.Rect{Left: 100, Top: 30, Right: 500, Bottom: 330}); dest != want || src != w.src {
		t.Errorf("in flight %v of %v", dest, src)
	}
	dest, src = w.place(origin, at, false)
	if want := (winapi.Rect{Left: 102, Top: 32, Right: 498, Bottom: 328}); dest != want || src != w.src.Inset(2) {
		t.Errorf("over the real one %v of %v", dest, src)
	}
}

// TestLiveStills: with the windows themselves in flight, the pointer on a
// card has nothing captured at the size of its window, but for one with no
// still at all. What flies with no live picture, as around a window being
// dragged, needs stills as good as without the setting.
func TestLiveStills(t *testing.T) {
	const h, missing = winapi.HWND(0x7ffffff0), winapi.HWND(0x7ffffff1)
	for _, live := range []bool{false, true} {
		m := newMedia()
		s := settings.Default()
		s.LiveFlights = live
		m.apply(s)
		asked := make(chan winapi.HWND, 4)
		m.shoot = func(w winapi.HWND, height int) *image.RGBA {
			if height < plainStillHeight {
				t.Errorf("live %v: a still is taken only %d tall", live, height)
			}
			asked <- w
			return nil
		}
		m.capture([]winapi.HWND{h}, false, time.Millisecond, nil)
		<-asked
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
		m.preview([]catalog.Window{{HWND: missing}})
		if got := <-asked; got != missing {
			t.Errorf("live %v: captured %x for a card with no still", live, got)
		}
	}
}
