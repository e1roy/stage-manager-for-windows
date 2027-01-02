package app

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
)

// plainStillHeight is how tall a window's still is taken for a flight that
// need not be as sharp as the window: into its card, at low quality.
const plainStillHeight = 640

// leastCardStill is the fewest pixels tall a card's still is, whatever it
// shows at: a flight whose own picture is not back in time draws it instead
// (media.prepare), and it is not to be a blur.
const leastCardStill = 320

// cardStillHeight is how tall the still a card draws is on a display of
// scale: no window shows taller in a card, the pointer over it included.
func cardStillHeight(scale float64) int {
	return min(max(int(math.Ceil(maxCardHeight*cardHoverLift*scale)), leastCardStill), plainStillHeight)
}

// flyBudgets bound the memory the stills flights draw take, by quality: a
// window on a 5K display is some 59 MB at the size it shows, and one of
// those per app would add up. The stills used longest ago fall back to
// their card's and fly to the stage less sharp. Low keeps two such stills,
// medium six and high some seventeen.
var flyBudgets = map[settings.Quality]int{
	settings.Low:    128 << 20,
	settings.Medium: 384 << 20,
	settings.High:   1 << 30,
}

// stillHeight is how tall a window's still is: the height the window shows
// at, so that a flight to the stage is as sharp as the window it stands in
// for. Smaller stills blur as a flight grows them, which reads as the
// window sharpening when it lands.
//
// Light, it is the height the window shows at in DIPs instead, as on a
// display at 100% (settings.LightFlights).
func stillHeight(h winapi.HWND, light bool) int {
	height := 0
	if r := winapi.FrameBounds(h); r.H() > 0 {
		height = int(r.H())
	}
	// A window cannot show bigger than its display.
	mon := winapi.MonitorInfo(winapi.MonitorFromWindow(h))
	if mon.Monitor.H() > 0 {
		height = min(height, int(mon.Monitor.H()))
	}
	if scale := mon.Scale(); light && scale > 1 {
		height = max(int(float64(height)/scale), plainStillHeight)
	}
	if height <= 0 {
		height = plainStillHeight
	}
	return height
}

// still is a picture of a window, taken when it last showed: one the size
// its card draws, and one the size the window shows at, which a flight to
// the stage draws it at.
type still struct {
	card *ui.Bitmap
	fly  *ui.Bitmap // the same as card while the window is no larger, or it rests
	// flyBytes is what fly takes in memory, counted only while it is a
	// picture of its own.
	flyBytes int
	at       time.Time
	// img is the pixels fly shows, shared with it, for rest to pack; nil
	// while fly is the card's.
	img *image.RGBA
	// packed is the same picture compressed, once rest packed it. While the
	// still rests, fly is the card's and packed the only full picture.
	packed *packed
	// used is when a flight last had a use for fly, or might soon have.
	used            time.Time
	packing, waking bool
	// full says fly is as sharp as the window shows, as preview takes it.
	full bool
}

// resting reports whether the flight's picture is only there packed.
func (st *still) resting() bool { return st.packed != nil && st.img == nil }

// media holds the pictures the strips show: stills of windows and icons of
// apps. It lives on the main thread; captures run on goroutines.
type media struct {
	// arrived, if set, runs as stills come that were too late for what
	// asked for them (prepare).
	arrived func()
	stills  map[winapi.HWND]*still
	pending map[winapi.HWND]bool
	tried   map[winapi.HWND]time.Time
	icons   map[string]*ui.Bitmap // by app
	sem     chan struct{}
	// shoot takes a still; winapi.Capture, or a stand-in in tests.
	shoot    func(h winapi.HWND, maxHeight int) *image.RGBA
	flyBytes int // what all the flight pictures take, against budget
	budget   int
	// full takes every still at the size the window shows, so that windows
	// fly out of the stage as sharp as they fly in.
	full bool
	// light takes the stills windows fly with at the size they show in
	// DIPs (settings.LightFlights).
	light bool
	// live has DWM show the windows in flight (settings.LiveFlights): no
	// flight needs a still larger than its card's.
	live bool
}

func newMedia() *media {
	m := &media{
		stills:  map[winapi.HWND]*still{},
		pending: map[winapi.HWND]bool{},
		tried:   map[winapi.HWND]time.Time{},
		icons:   map[string]*ui.Bitmap{},
		// A few at a time: each asks an app to draw itself.
		sem:   make(chan struct{}, 3),
		shoot: winapi.Capture,
	}
	m.apply(settings.Default())
	return m
}

// apply takes what the settings say of the stills: how sharp flights are
// and how much memory their stills may take, a lower budget letting go of
// what is over it at once. Stills taken before keep their size until they
// are taken again.
func (m *media) apply(s settings.Settings) {
	q := s.Normalize().Quality
	m.budget = flyBudgets[q]
	m.live = s.LiveFlights
	m.full = !m.live && (q == settings.Medium || q == settings.High)
	m.light = s.LightFlights
	m.trim()
}

func (m *media) still(h winapi.HWND) *still { return m.stills[h] }

// picture is the sharpest picture there is of a window, or nil.
func (m *media) picture(h winapi.HWND) *ui.Bitmap {
	st := m.stills[h]
	switch {
	case st == nil:
		return nil
	case st.fly != nil:
		return st.fly
	}
	return st.card
}

// preview takes the stills of the windows of a card the pointer rests on,
// at the size the windows show: a switch may follow, and a flight is only
// as sharp as the picture it draws. It runs while the pointer is on the
// card, so it costs nothing on the way of a click.
func (m *media) preview(ws []catalog.Window) {
	var hs, rested []winapi.HWND
	for _, w := range ws {
		if st := m.stills[w.HWND]; st != nil {
			st.used = time.Now()
			if st.resting() && !st.waking {
				rested = append(rested, w.HWND)
			}
			if st.full || m.live {
				continue
			}
		}
		hs = append(hs, w.HWND)
	}
	if m.live {
		// DWM has the windows at their size. Only a still that is missing is
		// of use.
		rested = nil
	}
	m.prepare(hs, rested, !m.live, 2*time.Second, nil)
}

// shot is a capture on its way to the main thread: the picture the window
// shows and the smaller one its card draws, which is the same picture while
// the window is a card's size.
type shot struct {
	h    winapi.HWND
	img  *image.RGBA
	card *image.RGBA
	// full says img is the size the window shows at, or was asked to be.
	full bool
	// from is what img was unpacked from, for a still woken rather than
	// taken; it has no card then.
	from *packed
}

// capture takes stills of windows on goroutines and calls done on the main
// thread once all are in, or after timeout, so that a window that does not
// answer cannot hold up a switch; stills arriving later still reach the
// strip. A full capture is the size the window shows at, for a flight into
// the stage; the others are plainStillHeight, which a window flying out shrinks
// into and a flight back in grows from.
//
// A window already being captured is not asked again: a second capture
// would only wait behind the first. Nor is one whose app hangs: the
// capture would wait on it, holding one of the few slots, and every switch
// away from it would take another until none was left for the others.
func (m *media) capture(hs []winapi.HWND, full bool, timeout time.Duration, done func()) {
	m.prepare(hs, nil, full, timeout, done)
}

// staleAfter is how old the still of a window on the desktop may be for a
// switch to fly it without asking for a new one.
const staleAfter = 2 * time.Second

// depart gets the stills ready for a switch that takes the windows of leaving
// off the desktop and flies those of wake besides, and calls done, on the
// main thread, for the flights to set off. Only a window with no still at all
// is waited for. An old one flies as it is, and with renew is taken again
// meanwhile, for the flight to go on with and the card to keep, renewed
// running once it is in: a capture of a large window takes longer than a
// click can wait for, and until the switch commits, the strip still shows,
// and takes clicks on, the cards from before it.
func (m *media) depart(leaving, wake []winapi.HWND, renew bool, renewed, done func()) {
	t0 := time.Now()
	wake = slices.Clone(wake)
	var need, old []winapi.HWND
	for _, h := range leaving {
		st := m.stills[h]
		if st == nil {
			need = append(need, h)
			continue
		}
		wake = append(wake, h)
		if renew && t0.Sub(st.at) > staleAfter {
			old = append(old, h)
		}
	}
	if len(old) > 0 {
		m.capture(old, false, time.Second, renewed)
	}
	if m.live {
		// Their cards' stills will do.
		wake = nil
	}
	m.prepare(need, wake, false, 150*time.Millisecond, func() {
		debugf("switch: captured %d in %v, renewing %d", len(need), time.Since(t0), len(old))
		done()
	})
}

// prepare is capture that also wakes the stills of the windows of wake that
// rest, for flights about to draw them, within the same timeout: one that
// is not back by then flies at its card's size.
func (m *media) prepare(hs, wake []winapi.HWND, full bool, timeout time.Duration, done func()) {
	wake = slices.DeleteFunc(slices.Clone(wake), func(h winapi.HWND) bool {
		st := m.stills[h]
		if st == nil {
			return true
		}
		st.used = time.Now()
		return !st.resting()
	})
	hs = slices.DeleteFunc(slices.Clone(hs), func(h winapi.HWND) bool { return m.pending[h] || winapi.IsHung(h) })
	if len(hs)+len(wake) == 0 {
		if done != nil {
			done()
		}
		return
	}
	// Read here: the goroutines must not touch the media.
	full = full || m.full
	light, live, shoot := m.light, m.live, m.shoot
	// Some apps flash when asked to draw themselves: a capture nobody
	// expected is worth seeing in the log.
	if len(hs) > 0 {
		debugf("capture %x full=%v", hs, full)
	}
	var mu sync.Mutex
	var got []shot
	var wg sync.WaitGroup
	for _, h := range hs {
		m.pending[h] = true
		m.tried[h] = time.Now()
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.sem <- struct{}{}
			height := plainStillHeight
			switch {
			case full:
				height = stillHeight(h, light)
			case live:
				height = cardStillHeight(winapi.MonitorInfo(winapi.MonitorFromWindow(h)).Scale())
			}
			img := shoot(h, height)
			<-m.sem
			card := img
			if img != nil {
				mon := winapi.MonitorInfo(winapi.MonitorFromWindow(h))
				if ch := cardStillHeight(mon.Scale()); img.Rect.Dy() > ch {
					card = shrink(img, ch)
				}
			}
			mu.Lock()
			got = append(got, shot{h: h, img: img, card: card, full: full})
			mu.Unlock()
		}()
	}
	for _, h := range wake {
		st := m.stills[h]
		st.waking = true
		p := st.packed
		wg.Add(1)
		go func() {
			defer wg.Done()
			img := p.unpack()
			mu.Lock()
			got = append(got, shot{h: h, img: img, from: p})
			mu.Unlock()
		}()
	}
	drain := func() []shot {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	go func() {
		select {
		case <-finished:
		case <-time.After(timeout):
		}
		first := drain()
		post(func() {
			m.take(first)
			if done != nil {
				done()
			}
		})
		<-finished
		if late := drain(); len(late) > 0 {
			post(func() {
				m.take(late)
				if m.arrived != nil {
					m.arrived()
				}
			})
		}
	}()
}

// take keeps captured pictures as bitmaps. Main thread.
func (m *media) take(shots []shot) {
	for _, s := range shots {
		if s.from != nil {
			m.woken(s)
			continue
		}
		delete(m.pending, s.h)
		if s.img == nil {
			continue
		}
		st := m.stills[s.h]
		if st == nil {
			st = &still{}
			m.stills[s.h] = st
		}
		m.flyBytes -= st.flyBytes
		st.flyBytes = 0
		st.img, st.packed = nil, nil
		// The flight's picture may be the card's one; a new one must not
		// take the card's bitmap over.
		if st.fly == st.card {
			st.fly = nil
		}
		put(&st.card, s.card)
		if s.card == s.img {
			st.fly = st.card
		} else {
			put(&st.fly, s.img)
			w, h := st.fly.Size()
			st.flyBytes = w * h * 4
			st.img = s.img
		}
		m.flyBytes += st.flyBytes
		st.at, st.full = time.Now(), s.full
		st.used = st.at
		// Right away, so that a batch of captures never holds more than
		// the budget at once.
		m.trim()
	}
}

// put gives *bmp the picture, reusing the bitmap when it is the right size.
func put(bmp **ui.Bitmap, img *image.RGBA) {
	if *bmp != nil {
		if w, h := (*bmp).Size(); w == img.Rect.Dx() && h == img.Rect.Dy() {
			(*bmp).Update(img)
			return
		}
	}
	*bmp = ui.NewBitmap(img)
}

// shrink returns img scaled down to height pixels tall.
func shrink(img *image.RGBA, height int) *image.RGBA {
	w := max(1, int(float64(img.Rect.Dx())*float64(height)/float64(img.Rect.Dy())))
	small := image.NewRGBA(image.Rect(0, 0, w, height))
	// By a whole factor first, averaging all it drops: a card's still is
	// several times smaller than the window, and sampled here and there its
	// text would break into dots. What is left is less than half to go.
	if f := img.Rect.Dy() / height; f > 1 {
		img = shrinkBy(img, f)
	}
	xdraw.ApproxBiLinear.Scale(small, small.Rect, img, img.Rect, xdraw.Src, nil)
	return small
}

// trim drops the flight pictures used longest ago once they take more
// memory than the budget allows; those not packed yet fly to the stage at
// their card's size, which is less sharp.
func (m *media) trim() {
	for m.flyBytes > m.budget {
		var oldest *still
		for _, st := range m.stills {
			if st.flyBytes > 0 && (oldest == nil || st.used.Before(oldest.used)) {
				oldest = st
			}
		}
		if oldest == nil {
			return
		}
		m.drop(oldest)
	}
}

// forget drops what is kept of windows that are gone. A minimized window,
// which cannot be captured, keeps the still it left with: the overview shows
// it (openOverviewOn).
func (m *media) forget(alive map[winapi.HWND]bool) {
	for h, st := range m.stills {
		if !alive[h] && !winapi.IsIconic(h) {
			m.flyBytes -= st.flyBytes
			delete(m.stills, h)
		}
	}
	for h := range m.tried {
		if !alive[h] {
			delete(m.tried, h)
		}
	}
	// A capture still on its way for a window gone is no longer waited
	// for; what it brings is dropped with the next forget.
	for h := range m.pending {
		if !alive[h] {
			delete(m.pending, h)
		}
	}
}

// iconKey is what the icon of a window's app is kept by: its program, as
// the windows of an app split into cards of their own share one.
func iconKey(w catalog.Window) string {
	if w.Program != "" {
		return w.Program
	}
	return w.App
}

// cachedIcon returns the icon of a window's app if it is loaded.
func (m *media) cachedIcon(w catalog.Window) *ui.Bitmap { return m.icons[iconKey(w)] }

// icon returns the icon of an app, loading it on first use. Main thread:
// the shell draws icons there, in a few milliseconds each.
func (m *media) icon(w catalog.Window) *ui.Bitmap {
	if b, ok := m.icons[iconKey(w)]; ok {
		return b
	}
	var img *image.NRGBA
	// A packaged app, as Calculator or Photos, keeps its icon among its
	// package's assets: its executable holds none, and the shell then draws
	// the generic one for programs. Ask for what the Start menu and the
	// taskbar show for the app instead. The frame of a suspended UWP app
	// has no hosted process, so its ID is read off the window.
	id := winapi.PackageAppID(w.PID)
	if id == "" && w.Exe == "" {
		id = winapi.WindowAppID(w.HWND)
	}
	if id != "" {
		img = shellIcon(`shell:AppsFolder\` + id)
	}
	if img == nil && w.Exe != "" {
		// The program's own icon, drawn from its largest image: the shell
		// would put that of an app with no large one, as Q-Dir, small in
		// the middle of a tile.
		img = winapi.FileIcon(w.Exe, 256)
		if img == nil {
			img = shellIcon(w.Exe)
		}
	}
	if img == nil {
		img = winapi.WindowIcon(w.HWND)
	}
	var b *ui.Bitmap
	if img != nil {
		b = ui.NewBitmap(trimIcon(img))
	}
	m.icons[iconKey(w)] = b
	return b
}

// shellIcon returns the icon Explorer shows for a file or a shell item at
// 256 pixels, or nil.
func shellIcon(path string) *image.NRGBA {
	data, err := mygo.Shell.FileIcon(path, 256)
	if err != nil {
		return nil
	}
	d, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return toNRGBA(d)
}
