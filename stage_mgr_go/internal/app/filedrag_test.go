package app

import (
	"slices"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

// Files resting on a card bring its apps on, once, and only a card they
// moved onto: not one that slid under them.
func TestFilesBringCardOn(t *testing.T) {
	s, got, tt := testStrip(t)
	now := time.Now()
	at := func(i int) winapi.Point {
		x, y := center(s.d.layout.cards[i])
		return winapi.Point{X: int32(x), Y: int32(y)}
	}
	step := func(p winapi.Point, d time.Duration) {
		now = now.Add(d)
		s.followFiles(p, now)
		tt.Frame()
	}
	// The pointer alone, whatever it drags, brings nothing.
	step(at(0), 0)
	step(at(0), time.Second)
	if len(*got) != 0 {
		t.Fatalf("without files: %v", *got)
	}
	if tt.DragFiles(centerPt(s.d.layout.cards[0])) {
		t.Fatal("the strip takes the files")
	}
	step(at(0), 0)
	tt.Advance(time.Second)
	if l := s.d.card("mail").an.lift.Peek(); l <= 1 {
		t.Fatalf("the card under the files does not lift: %v", l)
	}
	step(at(0), fileDwell-time.Millisecond)
	if len(*got) != 0 {
		t.Fatalf("too soon: %v", *got)
	}
	step(at(0), time.Millisecond)
	want := []request{{actPick, "mail"}}
	if !slices.Equal(*got, want) {
		t.Fatalf("requests %v, want %v", *got, want)
	}
	// Another card takes its slot, under files that rest or tremble.
	slices.Reverse(s.d.sets)
	frame(tt)
	p := at(0)
	for range 5 {
		p.X++
		step(p, fileDwell)
	}
	if !slices.Equal(*got, want) {
		t.Fatalf("a card that slid under them came on: %v", *got)
	}
	// Moved on to the next card, they bring that one.
	step(at(1), 0)
	step(at(1), fileDwell)
	want = append(want, request{actPick, "mail"})
	if !slices.Equal(*got, want) {
		t.Fatalf("requests %v, want %v", *got, want)
	}
	tt.DragFilesOut()
	step(at(0), 0)
	step(at(0), fileDwell)
	if !slices.Equal(*got, want) || s.files.card != "" {
		t.Fatalf("after the files left: %v, %+v", *got, s.files)
	}
}

// Files that bring a floating strip out are on the card that slid under
// them once the strip is in.
func TestFilesBringStripOut(t *testing.T) {
	s, got, tt := testStrip(t)
	c := centerPt(s.d.layout.cards[0])
	s.shown = false
	frame(tt)
	tt.Advance(2 * time.Second)
	now := time.Now()
	p := winapi.Point{X: 1, Y: int32(c.Y)}
	step := func(d time.Duration) {
		now = now.Add(d)
		tt.DragFiles(ui.Point{X: float32(p.X), Y: float32(p.Y)})
		s.followFiles(p, now)
	}
	step(0)
	s.shown = true
	frame(tt)
	for p.X < int32(c.X) {
		p.X += 20
		tt.Advance(16 * time.Millisecond)
		step(16 * time.Millisecond)
	}
	if s.revealAt() == 0 {
		t.Fatal("the strip was in before the files were on the card")
	}
	tt.Advance(2 * time.Second)
	step(0)
	step(fileDwell)
	if !slices.Equal(*got, []request{{actPick, "mail"}}) {
		t.Fatalf("requests %v", *got)
	}
}

// The card of the apps on the stage has nothing to bring.
func TestFilesOverStagedCard(t *testing.T) {
	s, got, tt := testStrip(t)
	s.d.sets[0].staged = true
	frame(tt)
	c := centerPt(s.d.layout.cards[0])
	tt.DragFiles(c)
	p, now := winapi.Point{X: int32(c.X), Y: int32(c.Y)}, time.Now()
	s.followFiles(p, now)
	s.followFiles(p, now.Add(fileDwell))
	if len(*got) != 0 {
		t.Fatalf("requests %v", *got)
	}
}
