package app

import (
	"bytes"
	"compress/flate"
	"image"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

// The stills flights draw are the most of what Stage Manager keeps in
// memory: some 10 MB a window on a 5K display, for pictures that show half
// a second per switch. Those no flight had a use for in a while rest: they
// are kept compressed, a twentieth of the size for most windows, and are
// unpacked again, in some 10 ms off the main thread, as the pointer comes
// to their card or a switch or the overview is about to fly them.

// restAfter is how long a flight's picture stays unpacked after its last
// use: longer than it takes to change one's mind and switch back.
const restAfter = 8 * time.Second

// gcPercent is how much garbage may pile up on top of what is in use, in
// percent, before Go collects it. Go's own 100 suits apps that allocate
// all the time; most of this heap is pictures without pointers, which cost
// a collection nothing.
const gcPercent = 40

// tameHeap sets the garbage collector up, unless GOGC does.
func tameHeap() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(gcPercent)
	}
}

// packed is a picture compressed without loss. It never changes.
type packed struct {
	w, h int
	data []byte
}

// pack compresses img, as image.NewRGBA lays it out. Off the main thread.
func pack(img *image.RGBA) *packed {
	var b bytes.Buffer
	w, err := flate.NewWriter(&b, flate.BestSpeed)
	if err != nil {
		return nil
	}
	if _, err := w.Write(img.Pix); err != nil {
		return nil
	}
	if err := w.Close(); err != nil {
		return nil
	}
	// The buffer grew by doubling: keep only what is in it.
	return &packed{w: img.Rect.Dx(), h: img.Rect.Dy(), data: bytes.Clone(b.Bytes())}
}

// unpack returns the picture, or nil should it not decompress. Off the
// main thread.
func (p *packed) unpack() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, p.w, p.h))
	if _, err := io.ReadFull(flate.NewReader(bytes.NewReader(p.data)), img.Pix); err != nil {
		return nil
	}
	return img
}

// rest puts away the flight pictures not used since restAfter before now,
// and gives the memory they took back to Windows. Main thread; the
// compressing happens off it.
func (m *media) rest(now time.Time) {
	type job struct {
		h   winapi.HWND
		img *image.RGBA
	}
	var jobs []job
	dropped := false
	for h, st := range m.stills {
		if st.img == nil || st.packing || now.Sub(st.used) < restAfter {
			continue
		}
		if st.packed != nil {
			// Woken since it was packed, and still the same picture.
			m.drop(st)
			dropped = true
			continue
		}
		st.packing = true
		jobs = append(jobs, job{h, st.img})
	}
	if len(jobs) == 0 {
		if dropped {
			go giveBack()
		}
		return
	}
	go func() {
		// One after another: there is no hurry, and the user may be busy.
		out := make([]*packed, len(jobs))
		for i, j := range jobs {
			out[i] = pack(j.img)
		}
		post(func() {
			for i, j := range jobs {
				m.packedAs(j.h, j.img, out[i])
			}
			// Let go of the pictures, for giveBack to find them unused.
			clear(jobs)
			go giveBack()
		})
	}()
}

// packedAs takes in p, what img, the flight picture of h, packed into. The
// still rests on it, unless a flight used the picture meanwhile: then it is
// kept for the next rest. A new picture taken meanwhile is not p's.
func (m *media) packedAs(h winapi.HWND, img *image.RGBA, p *packed) {
	st := m.stills[h]
	if st == nil {
		return
	}
	st.packing = false
	if st.img != img || p == nil {
		return
	}
	st.packed = p
	if time.Since(st.used) >= restAfter {
		m.drop(st)
	}
}

// drop lets go of a still's flight picture. It flies at its card's size
// until it is woken, if it is packed, or taken again.
func (m *media) drop(st *still) {
	if st.packed == nil {
		st.full = false // the next preview takes it again
	}
	st.fly, st.img = st.card, nil
	m.flyBytes -= st.flyBytes
	st.flyBytes = 0
}

// woken takes in a flight picture unpacked, unless a newer one was taken
// or another wake brought it meanwhile.
func (m *media) woken(s shot) {
	st := m.stills[s.h]
	if st == nil {
		return
	}
	st.waking = false
	if st.packed != s.from || st.img != nil {
		return
	}
	if s.img == nil {
		st.packed, st.full = nil, false // of no use: the next preview takes a new one
		return
	}
	st.fly, st.img = ui.NewBitmap(s.img), s.img
	st.flyBytes = len(s.img.Pix)
	m.flyBytes += st.flyBytes
	st.used = time.Now()
	m.trim()
}

// giveBack collects what is no longer used and returns it to Windows, which
// Go by itself would only do minutes later. Off the main thread.
func giveBack() {
	debug.FreeOSMemory()
	if debugOn {
		var s runtime.MemStats
		runtime.ReadMemStats(&s)
		debugf("memory: stills put away; Go heap %d MB in use, %d MB held", s.HeapAlloc>>20, (s.HeapSys-s.HeapReleased)>>20)
	}
}
