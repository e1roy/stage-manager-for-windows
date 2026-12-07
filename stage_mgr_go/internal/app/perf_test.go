package app

// Benchmarks of the custom-drawn windows, headless: what a frame costs to
// build, lay out and turn into a scene (not to rasterize or present), and
// whether a window at rest keeps asking for frames. Run with
//
//	go test ./internal/app -run '^$' -bench . -benchmem
//
// One op is one frame of 16 ms. builds/op counts the drawings the window's
// surface made anew (bridge.go), frames/op the frames MyGo ran.

import (
	"fmt"
	"image/color"
	"sort"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/i18n"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var perfHues = []color.RGBA{{30, 30, 36, 255}, {245, 245, 250, 255}, {250, 250, 252, 255}, {240, 240, 235, 255}, {220, 60, 80, 255}}

// perfApp is an app of n apps on one 2560×1440 display, each of one to
// three windows with a still and an icon. The stills a card flies with
// differ from those it shows, so a pointer over a card takes none
// (media.preview): nothing here touches a real window.
func perfApp(n int) (*App, *display) {
	a := &App{settings: settings.Default(), media: newMedia(), ready: true}
	a.act = func(action, *display, *set) {}
	d := newDisplay(winapi.Monitor{})
	d.mon = winapi.Monitor{Device: `\\.\PERF1`, Monitor: winapi.Rect{Right: 2560, Bottom: 1440}, Work: winapi.Rect{Right: 2560, Bottom: 1392}, DPI: 96, Primary: true}
	h := winapi.HWND(1)
	var groups []*group
	for i := 0; i < n; i++ {
		name := "app" + string(rune('A'+i))
		aspect := []float64{16.0 / 10, 16.0 / 9, 4.0 / 3, 0.8, 1.4}[i%5]
		g := &group{app: name, name: name, z: i}
		for j := 0; j < 1+i%3; j++ {
			w := catalog.Window{HWND: h, Title: name, App: name, Exe: `C:\Apps\` + name + ".exe", Frame: winapi.Rect{Right: int32(1000 * aspect), Bottom: 1000}}
			card := ui.NewBitmap(fakeWindow(int(200*aspect), 200, perfHues[i%5], j))
			fly := ui.NewBitmap(fakeWindow(int(200*aspect), 200, perfHues[i%5], j+1))
			a.media.stills[h] = &still{card: card, fly: fly}
			g.windows = append(g.windows, w)
			h++
		}
		a.media.icons[name] = ui.NewBitmap(fakeIcon(i))
		groups = append(groups, g)
	}
	// The first two left the stage together, as one card.
	d.sets = append(d.sets, newSet(groups[:2]))
	for _, g := range groups[2:] {
		d.sets = append(d.sets, newSet([]*group{g}))
	}
	return a, d
}

const perfStripW, perfStripH = 220, 1392

// perfStrip is a strip of 16 cards (17 apps), at rest.
func perfStrip(b *testing.B) (*strip, *ui.Tester) {
	a, d := perfApp(17)
	s := &strip{a: a, d: d, shown: true, scale: 1, rect: winapi.Rect{Right: perfStripW, Bottom: perfStripH}}
	d.strip = s
	tt := ui.NewTester(s.view, perfStripW, perfStripH)
	tt.Advance(3 * time.Second)
	return s, tt
}

// perfCount reports builds and frames per op from where it is made.
type perfCount struct {
	b     *testing.B
	tt    *ui.Tester
	v     *surface
	gen   uint64
	stats ui.Stats
}

func countFrom(b *testing.B, tt *ui.Tester, v *surface) *perfCount {
	return &perfCount{b: b, tt: tt, v: v, gen: v.gen, stats: tt.Stats()}
}

// report gives, per op, the drawings made, the frames run, and of MyGo's
// work the nodes made, the texts shaped and the nodes painted anew.
func (p *perfCount) report() {
	n := float64(p.b.N)
	s := p.tt.Stats()
	p.b.ReportMetric(float64(p.v.gen-p.gen)/n, "builds/op")
	p.b.ReportMetric(float64(s.Frames-p.stats.Frames)/n, "frames/op")
	p.b.ReportMetric(float64(s.Made-p.stats.Made)/n, "made/op")
	p.b.ReportMetric(float64(s.Shaped-p.stats.Shaped)/n, "shaped/op")
	p.b.ReportMetric(float64(s.Painted-p.stats.Painted)/n, "painted/op")
}

// visibleCards are the middles of the cards wholly in the strip.
func visibleCards(s *strip) []ui.Point {
	var ps []ui.Point
	for _, r := range s.d.layout.cards {
		if r.Y >= 0 && r.Y+r.H <= perfStripH {
			ps = append(ps, centerPt(r))
		}
	}
	return ps
}

// TestPerfIdle says whether a window at rest asks for frames, and how many
// drawings it makes in 5 s of nothing happening.
func TestPerfIdle(t *testing.T) {
	a, d := perfApp(17)
	s := &strip{a: a, d: d, shown: true, scale: 1, rect: winapi.Rect{Right: perfStripW, Bottom: perfStripH}}
	d.strip = s
	tt := ui.NewTester(s.view, perfStripW, perfStripH)
	tt.Advance(3 * time.Second)
	gen, frames := s.v.gen, tt.Stats().Frames
	asked := tt.FrameRequested()
	tt.Advance(5 * time.Second)
	t.Logf("strip at rest: frame requested %v; in 5 s: %d drawings, %d frames (Advance's own final frame included)",
		asked, s.v.gen-gen, tt.Stats().Frames-frames)
	if asked || s.v.gen != gen {
		t.Errorf("a strip at rest asks for frames: %v, %d drawings in 5 s", asked, s.v.gen-gen)
	}
	// Hovered, then left alone: the springs settle and the frames stop.
	tt.MoveTo(visibleCards(s)[2])
	tt.Advance(3 * time.Second)
	gen, frames = s.v.gen, tt.Stats().Frames
	asked = tt.FrameRequested()
	tt.Advance(5 * time.Second)
	t.Logf("strip hovered, at rest: frame requested %v; in 5 s: %d drawings, %d frames", asked, s.v.gen-gen, tt.Stats().Frames-frames)
	if asked || s.v.gen != gen {
		t.Errorf("a strip with the pointer resting on a card asks for frames: %v, %d drawings in 5 s", asked, s.v.gen-gen)
	}
	// How long a hover's springs ask for frames.
	tt.MoveTo(visibleCards(s)[5])
	gen, frames = s.v.gen, tt.Stats().Frames
	n := 0
	for tt.FrameRequested() && n < 1000 {
		tt.Frame()
		n++
	}
	t.Logf("strip hover onto another card: frames asked for %d (%v), %d drawings", n, time.Duration(n)*16*time.Millisecond, s.v.gen-gen)
	// The springs settle in under a second and a half.
	if n >= 90 {
		t.Errorf("a hover onto another card asks for %d frames", n)
	}

	// The overview spread out, the pointer resting on a window.
	o, _ := perfOverview()
	o.phase, o.spreadFrom = ovOpen, 1
	for i := range o.tiles {
		o.tiles[i].from = o.tiles[i].to
	}
	ot := ui.NewTester(o.view, 2560, 1392)
	x, y, w, h := o.local(o.tiles[2].slot)
	ot.MoveTo(ui.Point{X: x + w/2, Y: y + h/2})
	ot.Advance(3 * time.Second)
	gen, frames = o.v.gen, ot.Stats().Frames
	asked = ot.FrameRequested()
	ot.Advance(5 * time.Second)
	t.Logf("overview open, hovered, at rest: frame requested %v; in 5 s: %d drawings, %d frames", asked, o.v.gen-gen, ot.Stats().Frames-frames)
	if asked || o.v.gen != gen {
		t.Errorf("an overview at rest asks for frames: %v, %d drawings in 5 s", asked, o.v.gen-gen)
	}
}

// An idle frame: nothing changed, nothing asked for. MyGo 1.0 should do
// next to nothing.
func BenchmarkStripIdleFrame(b *testing.B) {
	s, tt := perfStrip(b)
	c := countFrom(b, tt, s.v)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.Frame()
	}
	b.StopTimer()
	c.report()
}

// A redraw with nothing changed: the whole strip made anew, as the app's
// periodic refresh and most events ask for.
func BenchmarkStripRedraw(b *testing.B) {
	s, tt := perfStrip(b)
	c := countFrom(b, tt, s.v)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.v.redraw()
		tt.Frame()
	}
	b.StopTimer()
	c.report()
}

// The pointer moves onto another card every 12 frames (192 ms): one card
// lifts and turns, the last one settles back, the name and close button
// fade.
func BenchmarkStripHover(b *testing.B) {
	s, tt := perfStrip(b)
	ps := visibleCards(s)
	c := countFrom(b, tt, s.v)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%12 == 0 {
			tt.MoveTo(ps[(i/12)%len(ps)])
		} else {
			tt.Frame()
		}
	}
	b.StopTimer()
	c.report()
}

// Every 30 frames the first card goes to the end: every card slides.
func BenchmarkStripSlide(b *testing.B) {
	s, tt := perfStrip(b)
	d := s.d
	c := countFrom(b, tt, s.v)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%30 == 0 {
			d.sets = append(d.sets[1:], d.sets[0])
			s.v.redraw()
		}
		tt.Frame()
	}
	b.StopTimer()
	c.report()
}

// A card held and moved up and down the strip, 6 DIPs a frame, past the
// cards around it, which make way.
func BenchmarkStripDrag(b *testing.B) {
	s, tt := perfStrip(b)
	p := centerPt(s.d.layout.cards[3])
	tt.MoveTo(p)
	tt.Press(p, 0)
	span := s.d.layout.cards[3].H * 2.5
	c := countFrom(b, tt, s.v)
	b.ReportAllocs()
	b.ResetTimer()
	y := float32(0)
	dir := float32(6)
	for i := 0; i < b.N; i++ {
		y += dir
		if y > span || y < -span {
			dir = -dir
		}
		tt.MoveTo(ui.Point{X: p.X + float32(i%7), Y: p.Y + y})
	}
	b.StopTimer()
	c.report()
	tt.Release(ui.Point{X: p.X, Y: p.Y + y})
}

// perfOverview is the overview of 12 windows over a 2560×1392 work area,
// opening: they fly from the cards to their places.
func perfOverview() (*overview, func()) {
	a, d := perfApp(7) // 1+2+3+1+2+3+1 = 13 windows
	o := &overview{a: a, d: d, rect: d.mon.Work, scale: 1, phase: ovOpening, spreadFrom: 0, spreadTo: 1}
	var ws []catalog.Window
	var items []overviewItem
	for _, s := range d.sets {
		for _, w := range s.windows {
			if len(ws) == 12 {
				break
			}
			items = append(items, overviewItem{w: float32(w.Frame.W()), h: float32(w.Frame.H()), cx: float32(len(ws) * 37 % 300), cy: float32(len(ws) * 140)})
			ws = append(ws, w)
		}
	}
	slots := layoutOverview(ui.Rect{X: overviewMargin, Y: overviewMargin, W: 2560 - 2*overviewMargin, H: 1392 - overviewMargin - overviewBottom},
		items, overviewGapX, overviewGapY)
	for i, w := range ws {
		t := ovTile{w: w, name: w.App, icon: a.media.icons[w.App], still: a.media.stills[w.HWND].card}
		t.slot = o.screen(slots[i])
		t.origin = pose{x: 20, y: float64(60 + i*100), w: 180, h: 110}
		t.from, t.to, t.fromOp, t.toOp, t.fromSh, t.toSh = t.origin, t.slot, 1, 1, cardShade(110), overviewShade
		o.tiles = append(o.tiles, t)
	}
	start := append([]ovTile(nil), o.tiles...)
	reset := func() {
		if o.phase != ovOpening {
			copy(o.tiles, start)
			o.phase, o.start, o.spreadFrom = ovOpening, time.Time{}, 0
		}
	}
	return o, reset
}

// A frame of the overview opening; it opens over and over.
func BenchmarkOverviewOpen(b *testing.B) {
	o, reset := perfOverview()
	tt := ui.NewTester(o.view, 2560, 1392)
	tt.Frame()
	c := countFrom(b, tt, o.v)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reset()
		o.v.redraw() // as the pacer does each frame
		tt.Frame()
	}
	b.StopTimer()
	c.report()
}

// A frame of six flights (three out of the stage into cards, three in)
// over a 2560×1392 layer, with full-size stills; it flies over and over.
func BenchmarkFlights(b *testing.B) {
	a, d := perfApp(4)
	l := &layer{rect: d.mon.Work, scale: 1, name: "perf"}
	big := ui.NewBitmap(fakeWindow(1280, 800, perfHues[0], 0))
	for i := 0; i < 6; i++ {
		stage := pose{x: 400 + float64(i*60), y: 120 + float64(i*40), w: 1280, h: 800}
		card := pose{x: 20, y: float64(60 + i*120), w: 180, h: 112, tilt: 12}
		f := flight{still: big, hwnd: winapi.HWND(100 + i), from: stage, to: card, shade: windowShade(true), toShade: cardShade(112), fromOp: 1, toOp: 1}
		if i >= 3 {
			f.from, f.to, f.shade, f.toShade, f.lands = card, stage, cardShade(112), windowShade(false), true
		}
		l.list = append(l.list, f)
	}
	span := a.flightSpan()
	l.trip = &trip{phase: tripFlying, span: span}
	tt := ui.NewTester(l.view, 2560, 1392)
	tt.Frame()
	c := countFrom(b, tt, l.v)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if l.trip.phase != tripFlying {
			l.trip = &trip{phase: tripFlying, span: span}
		}
		l.v.redraw() // as the pacer does each frame
		tt.Frame()
	}
	b.StopTimer()
	c.report()
}

func perfSettings() *settingsWindow {
	a, _ := perfApp(3)
	return newSettingsWindow(a)
}

// The settings window made and drawn once.
func BenchmarkSettingsBuild(b *testing.B) {
	sw := perfSettings()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ui.NewTester(sw.view, 760, 1000)
	}
}

// A click on the next pane's name in the sidebar.
func BenchmarkSettingsTabs(b *testing.B) {
	sw := perfSettings()
	tt := ui.NewTester(sw.view, 760, 1000)
	tr := sw.a.tr()
	frames := tt.Stats().Frames
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := tt.Click(paneNames[(i+1)%len(paneNames)](tr)); err != nil {
			b.Fatal(err)
		}
	}
	if want := b.N % len(paneNames); sw.tab.Peek() != want {
		b.Fatalf("pane %d, not %d", sw.tab.Peek(), want)
	}
	b.StopTimer()
	b.ReportMetric(float64(tt.Stats().Frames-frames)/float64(b.N), "frames/op")
}

// A slider of the settings dragged to and fro, a frame each move. The
// window's own sliders apply the settings as they move, which reaches the
// system (applySettings places the strips, saves the file): this one is
// made as they are (form.slider), over the window, and applies nothing.
func BenchmarkSettingsSlider(b *testing.B) {
	sw := perfSettings()
	val := 0.5
	tt := ui.NewTester(func() {
		sw.view()
		ui.Box().Style(pos(20, 920, 300, 60)).Children(func() {
			ui.Row().Style(style.Align(style.Center)).Children(func() {
				f := form{sw: sw, tr: sw.a.tr(), card: style.Palette.Surface}
				f.slider(&val, 0, 1, 0, 0.5, percent, func() {})
			})
		})
	}, 760, 1000)
	r, ok := tt.Find(percent(val))
	if !ok {
		b.Fatal("no slider value")
	}
	p := ui.Point{X: 20 + sliderWidth/2, Y: r.Y + r.H/2}
	tt.MoveTo(p)
	tt.Press(p, 0)
	frames := tt.Stats().Frames
	b.ReportAllocs()
	b.ResetTimer()
	x, dir := float32(0), float32(3)
	for i := 0; i < b.N; i++ {
		x += dir
		if x > 60 || x < -60 {
			dir = -dir
		}
		tt.MoveTo(ui.Point{X: p.X + x, Y: p.Y})
	}
	b.StopTimer()
	b.ReportMetric(float64(tt.Stats().Frames-frames)/float64(b.N), "frames/op")
	tt.Release(ui.Point{X: p.X + x, Y: p.Y})
	if !tt.HasText(percent(val)) || x != 0 && val == 0.5 {
		b.Fatalf("the slider did not move: %v", val)
	}
}

// settle runs frames while the window asks for them, up to max, and
// returns how many it ran: what an animation costs, start to rest.
func settle(tt *ui.Tester, max int) int {
	n := 0
	for tt.FrameRequested() && n < max {
		tt.Frame()
		n++
	}
	return n
}

// perAnim reports, per op of one whole animation, the frames it took and
// the time of one of them.
func perAnim(b *testing.B, frames int) {
	if frames == 0 {
		return
	}
	b.ReportMetric(float64(frames)/float64(b.N), "anim-frames/op")
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(frames), "ns/frame")
}

// rebuilt names the regions of v drawn since gens were taken.
func rebuilt(v *surface, gens map[any]uint64) []string {
	var out []string
	for k, r := range v.regions {
		if r.gen != gens[k] {
			out = append(out, fmt.Sprint(k))
		}
	}
	sort.Strings(out)
	return out
}

func regionGens(v *surface) map[any]uint64 {
	m := map[any]uint64{}
	for k, r := range v.regions {
		m[k] = r.gen
	}
	return m
}

// The pointer moves onto another card and rests there until every spring
// is still: one hover, start to rest.
func BenchmarkStripHoverAnim(b *testing.B) {
	s, tt := perfStrip(b)
	ps := visibleCards(s)
	settle(tt, 1000)
	c := countFrom(b, tt, s.v)
	frames := 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.MoveTo(ps[i%len(ps)])
		frames += 1 + settle(tt, 1000)
	}
	b.StopTimer()
	c.report()
	perAnim(b, frames)
}

// The first card goes to the end and every card slides to its new slot,
// to rest: a reorder, start to rest, its first frame the redraw.
func BenchmarkStripSlideAnim(b *testing.B) {
	s, tt := perfStrip(b)
	d := s.d
	c := countFrom(b, tt, s.v)
	frames := 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.sets = append(d.sets[1:], d.sets[0])
		s.v.redraw()
		tt.Frame()
		frames += 1 + settle(tt, 1000)
	}
	b.StopTimer()
	c.report()
	perAnim(b, frames)
}

// The strip of 16 cards drawn anew after its state changed (the cards
// reordered), from rest: redraw-ns/op is the frame of the redraw alone,
// timed by hand (StopTimer and StartTimer read the memory statistics,
// which costs more than the frame), the rest of the op the slide after it.
func BenchmarkStripRedrawChange(b *testing.B) {
	s, tt := perfStrip(b)
	d := s.d
	var builds uint64
	var took time.Duration
	made, painted := 0, 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.sets = append(d.sets[1:], d.sets[0])
		s.v.redraw()
		g, st := s.v.gen, tt.Stats()
		t0 := time.Now()
		tt.Frame()
		took += time.Since(t0)
		builds += s.v.gen - g
		made += tt.Stats().Made - st.Made
		painted += tt.Stats().Painted - st.Painted
		settle(tt, 1000)
	}
	b.StopTimer()
	n := float64(b.N)
	b.ReportMetric(float64(took.Nanoseconds())/n, "redraw-ns/op")
	b.ReportMetric(float64(builds)/n, "builds/op")
	b.ReportMetric(float64(made)/n, "made/op")
	b.ReportMetric(float64(painted)/n, "painted/op")
}

// A card pressed, dragged 60 moves of 6 DIPs down the strip past the
// cards around it and 60 back, let go, and every card come to rest.
func BenchmarkStripDragSeq(b *testing.B) {
	s, tt := perfStrip(b)
	c := countFrom(b, tt, s.v)
	frames := 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := centerPt(s.d.layout.cards[3])
		tt.MoveTo(p)
		tt.Press(p, 0)
		frames += 2
		y := float32(0)
		for j := 0; j < 120; j++ {
			if j < 60 {
				y += 6
			} else {
				y -= 6
			}
			tt.MoveTo(ui.Point{X: p.X + float32(j%5), Y: p.Y + y})
			frames++
		}
		tt.Release(ui.Point{X: p.X, Y: p.Y + y})
		frames += 1 + settle(tt, 1000)
	}
	b.StopTimer()
	c.report()
	perAnim(b, frames)
}

// perfSettingsSafe is the settings window over an App that takes what it
// applies as it is: applySettings would reach the system.
func perfSettingsSafe(tab int) *settingsWindow {
	a, _ := perfApp(3)
	a.settings.Language = i18n.English
	sw := newSettingsWindow(a)
	sw.save = func(s settings.Settings) { a.settings = s.Normalize().Clone() }
	sw.tab.Set(tab)
	return sw
}

// A switch of the settings turned, and its knob come to rest: nothing of
// the pane should be made anew.
func BenchmarkSettingsToggle(b *testing.B) {
	sw := perfSettingsSafe(1)
	tt := ui.NewTester(sw.view, 760, 1000)
	settle(tt, 1000)
	tr := sw.a.tr()
	st := tt.Stats()
	first, frames := 0, 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m := tt.Stats().Made
		if err := tt.Click(tr.AllStages); err != nil {
			b.Fatal(err)
		}
		first += tt.Stats().Made - m
		frames += 1 + settle(tt, 1000)
	}
	b.StopTimer()
	if want := b.N%2 == 1; sw.a.settings.AllStages != want {
		b.Fatalf("AllStages %v, not %v", sw.a.settings.AllStages, want)
	}
	s := tt.Stats()
	n := float64(b.N)
	b.ReportMetric(float64(s.Made-st.Made)/n, "made/op")
	b.ReportMetric(float64(first)/n, "made-click/op")
	b.ReportMetric(float64(s.Painted-st.Painted)/n, "painted/op")
	b.ReportMetric(float64(s.Shaped-st.Shaped)/n, "shaped/op")
	perAnim(b, frames)
}

// TestPerfAnims logs, per animation, the frames it asks for, the drawings
// it makes and which regions they are, and checks that the windows come to
// rest: the corner button and the settings window after a toggle besides
// the strip and the overview TestPerfIdle covers.
func TestPerfAnims(t *testing.T) {
	a, d := perfApp(17)
	s := &strip{a: a, d: d, shown: true, scale: 1, rect: winapi.Rect{Right: perfStripW, Bottom: perfStripH}}
	d.strip = s
	tt := ui.NewTester(s.view, perfStripW, perfStripH)
	tt.Advance(3 * time.Second)
	ps := visibleCards(s)
	run := func(name string, fn func()) {
		gens, gen, st := regionGens(s.v), s.v.gen, tt.Stats()
		fn()
		n := 1 + settle(tt, 1000)
		e := tt.Stats()
		t.Logf("%-20s %3d frames, %2d drawings %v, made %d, painted %d", name, n, s.v.gen-gen, rebuilt(s.v, gens), e.Made-st.Made, e.Painted-st.Painted)
		if tt.FrameRequested() {
			t.Errorf("%s: still asks for frames after %d", name, n)
		}
	}
	run("hover in", func() { tt.MoveTo(ps[2]) })
	run("hover across", func() { tt.MoveTo(ps[5]) })
	run("hover out", func() { tt.MoveTo(ui.Point{X: perfStripW - 2, Y: 2}) })
	run("slide (reorder)", func() {
		d.sets = append(d.sets[1:], d.sets[0])
		s.v.redraw()
		tt.Frame()
	})
	run("redraw, no change", func() { s.v.redraw(); tt.Frame() })
	run("relayout, no change", func() { s.v.relayoutSoon(); tt.Frame() })
	p := centerPt(d.layout.cards[3])
	run("press", func() { tt.MoveTo(p); tt.Press(p, 0) })
	tt.MoveTo(ui.Point{X: p.X, Y: p.Y + 6})
	tt.MoveTo(ui.Point{X: p.X, Y: p.Y + 12})
	gens, gen := regionGens(s.v), s.v.gen
	tt.MoveTo(ui.Point{X: p.X, Y: p.Y + 18})
	t.Logf("%-20s a move draws %d: %v", "drag", s.v.gen-gen, rebuilt(s.v, gens))
	run("release", func() { tt.Release(ui.Point{X: p.X, Y: p.Y + 18}) })
	run("hide (reveal out)", func() { s.shown = false; s.v.redraw(); tt.Frame() })
	run("show (reveal in)", func() { s.shown = true; s.v.redraw(); tt.Frame() })

	// The corner button, hovered and left alone.
	h := &cornerHint{a: a, d: d, visible: true, near: 1}
	ct := ui.NewTester(h.view, hotCorner, hotCorner)
	ct.MoveTo(ui.Point{X: 24, Y: 24})
	n := settle(ct, 1000)
	ct.Advance(3 * time.Second)
	if ct.FrameRequested() {
		t.Error("the corner button hovered asks for frames at rest")
	}
	f := ct.Stats().Frames
	ct.Advance(5 * time.Second)
	t.Logf("corner hovered: %d frames to rest; in 5 s at rest %d frames (Advance's own final one included)", n, ct.Stats().Frames-f)

	// The settings window, a switch turned.
	sw := perfSettingsSafe(1)
	st := ui.NewTester(sw.view, 760, 1000)
	st.Advance(3 * time.Second)
	m := st.Stats().Made
	if err := st.Click(sw.a.tr().AllStages); err != nil {
		t.Fatal(err)
	}
	n = settle(st, 1000)
	st.Advance(3 * time.Second)
	if st.FrameRequested() {
		t.Error("the settings window asks for frames after a toggle")
	}
	f = st.Stats().Frames
	st.Advance(5 * time.Second)
	t.Logf("settings toggle: made %d, %d frames to rest; in 5 s at rest %d frames (Advance's own included)", st.Stats().Made-m, n, st.Stats().Frames-f)
}

// TestPerfReduceMotion checks that while the desktop asks for less motion
// what moves goes at once, and what fades still fades.
func TestPerfReduceMotion(t *testing.T) {
	a, d := perfApp(17)
	s := &strip{a: a, d: d, shown: true, scale: 1, rect: winapi.Rect{Right: perfStripW, Bottom: perfStripH}}
	d.strip = s
	tt := ui.NewTester(s.view, perfStripW, perfStripH)
	tt.SetReduceMotion(true)
	tt.Advance(3 * time.Second)
	ps := visibleCards(s)
	tt.MoveTo(ps[2])
	tt.Frame() // what a drawing aims is aimed as the next frame starts
	var hov *cardAnims
	for _, g := range d.sets {
		if st := d.cards[g.key]; st != nil && st.an != nil && st.an.lift.Target() != 1 {
			hov = st.an
		}
	}
	if hov == nil {
		t.Fatal("no card lifted under the pointer")
	}
	moving := hov.lift.Peek() != hov.lift.Target() || hov.tilt.Peek() != hov.tilt.Target()
	fading := hov.label.Peek() != hov.label.Target() || hov.close.Peek() != hov.close.Target()
	n := 2 + settle(tt, 1000)
	t.Logf("hover: lift/tilt moving after 2 frames %v, name/close fading %v; %d frames to rest", moving, fading, n)
	if moving {
		t.Errorf("a hover turns and lifts the card with less motion asked for: lift %v→%v tilt %v→%v",
			hov.lift.Peek(), hov.lift.Target(), hov.tilt.Peek(), hov.tilt.Target())
	}
	if !fading {
		t.Error("the name and close button do not fade in")
	}
	tt.MoveTo(ui.Point{X: perfStripW - 2, Y: 2})
	settle(tt, 1000)

	d.sets = append(d.sets[1:], d.sets[0])
	s.v.redraw()
	tt.Frame()
	tt.Frame()
	still := 0
	for _, g := range d.sets {
		if st := d.cards[g.key]; st != nil && st.an != nil && (st.an.x.Peek() != st.an.x.Target() || st.an.y.Peek() != st.an.y.Target()) {
			still++
		}
	}
	n = 2 + settle(tt, 1000)
	t.Logf("slide: %d cards still moving after 2 frames; %d frames to rest", still, n)
	if still > 0 {
		t.Errorf("%d cards slide with less motion asked for", still)
	}

	s.shown = false
	s.v.redraw()
	tt.Frame()
	tt.Frame()
	sliding := s.reveal.Peek() != s.reveal.Target()
	n = 2 + settle(tt, 1000)
	t.Logf("reveal out: sliding after 2 frames %v; %d frames to rest", sliding, n)
	if sliding {
		t.Error("the strip slides out with less motion asked for")
	}
}
