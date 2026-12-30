package app

import (
	"bytes"
	"image"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

// noisy is a w by h picture, flat but for a band of noise.
func noisy(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
		if i < len(img.Pix)/10 && i%4 != 3 {
			img.Pix[i] = uint8(rand.IntN(256))
		}
	}
	return img
}

// TestPack: a picture put away comes back the same to the byte.
func TestPack(t *testing.T) {
	img := noisy(301, 200)
	p := pack(img)
	if p == nil || len(p.data) >= len(img.Pix)/2 {
		t.Fatalf("packed badly: %v", p != nil)
	}
	got := p.unpack()
	if got == nil || got.Rect != img.Rect || !bytes.Equal(got.Pix, img.Pix) {
		t.Fatal("the picture changed")
	}
	p.data = p.data[:len(p.data)/2]
	if p.unpack() != nil {
		t.Error("a broken picture unpacked")
	}
}

// TestStillRests follows a still from its capture to its rest and back.
func TestStillRests(t *testing.T) {
	const h = winapi.HWND(1)
	m := newMedia()
	img := noisy(1200, 900)
	m.take([]shot{{h: h, img: img, card: shrink(img, cardStillHeight(1))}})
	st := m.stills[h]
	if st.fly == st.card || m.flyBytes != len(img.Pix) {
		t.Fatalf("no flight picture: %d bytes", m.flyBytes)
	}

	// Used while it was being packed, it stays, and rests next time.
	p := pack(img)
	m.packedAs(h, img, p)
	if st.resting() || st.packed != p {
		t.Fatal("a picture in use was put away")
	}
	st.used = time.Now().Add(-restAfter)
	m.rest(time.Now())
	if !st.resting() || st.fly != st.card || m.flyBytes != 0 {
		t.Fatalf("not at rest: fly is the card's %v, %d bytes", st.fly == st.card, m.flyBytes)
	}

	// Woken twice at once, as by the pointer and the click, it counts once.
	for range 2 {
		m.take([]shot{{h: h, img: p.unpack(), from: p}})
	}
	if st.resting() || st.fly == st.card || m.flyBytes != len(img.Pix) {
		t.Fatalf("not awake: %d bytes", m.flyBytes)
	}
	if w, hh := st.fly.Size(); w != 1200 || hh != 900 {
		t.Errorf("woke at %dx%d", w, hh)
	}

	// A picture taken since is not replaced by the one before it.
	next := noisy(1000, 800)
	m.take([]shot{{h: h, img: next, card: shrink(next, cardStillHeight(1))}, {h: h, img: p.unpack(), from: p}})
	if st.img != next || st.packed != nil || m.flyBytes != len(next.Pix) {
		t.Error("an older picture came back over a new one")
	}
	m.packedAs(h, img, p)
	if st.packed != nil {
		t.Error("packed as a picture it no longer shows")
	}
	m.forget(map[winapi.HWND]bool{})
	if m.flyBytes != 0 {
		t.Errorf("%d bytes counted for no still", m.flyBytes)
	}
}

// TestTrimSparesWoken: over budget, the picture just woken stays, however
// long ago it was taken.
func TestTrimSparesWoken(t *testing.T) {
	m := newMedia()
	a, b := noisy(1200, 900), noisy(1200, 900)
	m.budget = len(a.Pix)
	m.take([]shot{{h: 1, img: a, card: shrink(a, cardStillHeight(1))}})
	p := pack(a)
	m.stills[1].packed = p
	m.stills[1].used = time.Now().Add(-time.Second)
	m.take([]shot{{h: 2, img: b, card: shrink(b, cardStillHeight(1))}})
	if !m.stills[1].resting() {
		t.Fatal("the budget did not put the older picture away")
	}
	m.stills[2].used = time.Now().Add(-time.Second)
	m.take([]shot{{h: 1, img: p.unpack(), from: p}})
	if m.stills[1].resting() || m.stills[2].fly != m.stills[2].card {
		t.Error("the picture just woken was dropped")
	}
}

// TestPreviewKnowsFull: at low quality a window's still is taken small as
// it leaves, and once at the size it shows as the pointer comes to its card;
// a card the pointer rests on asks no more of it.
func TestPreviewKnowsFull(t *testing.T) {
	m := newMedia()
	img := noisy(1100, plainStillHeight)
	m.take([]shot{{h: 1, img: img, card: shrink(img, cardStillHeight(1))}})
	st := m.stills[1]
	if st.full || st.fly == st.card {
		t.Fatal("a plain still flies at its own size, and is not a full one")
	}
	small := noisy(300, 200)
	m.take([]shot{{h: 1, img: small, card: small, full: true}})
	if !st.full || st.fly != st.card {
		t.Error("a small window's full still is its card's")
	}
	// Dropped before it was packed, it has to be taken again.
	m.take([]shot{{h: 1, img: img, card: shrink(img, cardStillHeight(1)), full: true}})
	m.drop(st)
	if st.full {
		t.Error("a picture lost still counts as full")
	}
}

func TestCardStillHeight(t *testing.T) {
	for _, c := range []struct {
		scale float64
		want  int
	}{{1, leastCardStill}, {2, 367}, {3, 550}, {5, plainStillHeight}} {
		if got := cardStillHeight(c.scale); got != c.want {
			t.Errorf("at %v: %d, want %d", c.scale, got, c.want)
		}
	}
}
