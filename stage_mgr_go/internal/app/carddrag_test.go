package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// holdCard presses card i and moves it to height y of the strip in steps.
func holdCard(tt *ui.Tester, s *strip, i int, y float32) ui.Point {
	// Where a card goes is told by the mouse's real place too (aimCard): the
	// display is put where whoever runs the tests cannot have it.
	s.d.mon.Monitor = s.d.mon.Monitor.Offset(-100000, 0)
	p := centerPt(s.d.layout.cards[i])
	tt.MoveTo(p)
	tt.Frame()
	tt.Press(p, 0)
	tt.Frame()
	from := p.Y
	for k := 1; k <= 10; k++ {
		p.Y = from + (y-from)*float32(k)/10
		tt.MoveTo(p)
		tt.Frame()
	}
	return p
}

// A card held over another goes into it; the other keeps its place
// meanwhile, and makes way for one dragged past it.
func TestHeldOverCardMerges(t *testing.T) {
	s, got, tt := testStrip(t)
	next := s.d.layout.cards[1]
	p := holdCard(tt, s, 0, next.Y+next.H/2)
	if slots, _, _ := s.room(); s.a.cardDrag.over != "notes" || slots[1] != 1 {
		t.Fatalf("over the next card: %+v, slots %v", s.a.cardDrag, slots)
	}
	tt.Advance(mergeDwell + time.Second)
	if c := s.a.cardDrag; c.aim != aimMerge {
		t.Fatalf("held there: %+v", c)
	}
	if a, b := s.d.card("mail").an, s.d.card("notes").an; a.lift.Peek() > 0.85 || b.lift.Peek() < 1.05 || b.merge.Peek() < 0.99 {
		t.Fatalf("lifts %v and %v, outline %v", a.lift.Peek(), b.lift.Peek(), b.merge.Peek())
	}
	tt.Release(p)
	tt.Frame()
	if len(*got) != 1 || (*got)[0] != (request{actMerge, "mail"}) {
		t.Fatalf("requests %v", *got)
	}
}

func TestCardDraggedPastOtherSorts(t *testing.T) {
	s, got, tt := testStrip(t)
	next := s.d.layout.cards[1]
	p := holdCard(tt, s, 0, next.Y+next.H/2+0.3*s.d.layout.extent)
	tt.Advance(mergeDwell + time.Second)
	if slots, _, _ := s.room(); s.a.cardDrag.aim != aimSort || slots[1] != 0 {
		t.Fatalf("past the next card: %+v, slots %v", s.a.cardDrag, slots)
	}
	tt.Release(p)
	tt.Frame()
	if len(*got) != 1 || (*got)[0] != (request{actReorder, "mail"}) {
		t.Fatalf("requests %v", *got)
	}
}

// Held over the card of the stage, in a strip that lists it, a card joins
// the stage; moved away from it again, it does not.
func TestHeldOverStagedCardJoins(t *testing.T) {
	for _, away := range []bool{false, true} {
		s, got, tt := testStrip(t)
		s.d.sets[1].staged = true
		frame(tt)
		home, next := s.d.layout.cards[0], s.d.layout.cards[1]
		p := holdCard(tt, s, 0, next.Y+next.H/2)
		tt.Advance(mergeDwell + time.Second)
		if away {
			p.Y = home.Y + home.H/2 + 10
			tt.MoveTo(p)
			tt.Frame()
		}
		tt.Release(p)
		tt.Frame()
		if away && len(*got) != 0 {
			t.Fatalf("moved away: requests %v", *got)
		}
		if !away && (len(*got) != 1 || (*got)[0] != (request{actJoin, "mail"})) {
			t.Fatalf("requests %v", *got)
		}
	}
}

func TestOverCard(t *testing.T) {
	l := stripLayout{extent: 100}
	for i := range 4 {
		l.cards = append(l.cards, ui.Rect{Y: float32(i) * 100, H: 80})
	}
	// The middle of slot i is at 100i+40.
	for _, c := range []struct {
		from, room int
		y          float32
		slot, over int
	}{
		{0, 0, 60, 0, -1},  // about home
		{0, 0, 120, 0, 1},  // over the next
		{0, 0, 160, 1, -1}, // past it
		{0, 1, 130, 1, -1}, // where it made way
		{0, 1, 60, 1, 1},   // back over it, in the slot left
		{0, 1, 20, 0, -1},  // and past it
		{0, 0, 330, 2, 3},  // straight to the last
		{3, 3, 60, 1, 0},   // up to the first
		{2, 2, 900, 3, -1}, // beyond the end
	} {
		if slot, over := l.overCard(c.from, c.room, c.y, passCard); slot != c.slot || over != c.over {
			t.Errorf("card %d, room at %d, dragged to %v: slot %d over %d, want %d over %d", c.from, c.room, c.y, slot, over, c.slot, c.over)
		}
	}
}
