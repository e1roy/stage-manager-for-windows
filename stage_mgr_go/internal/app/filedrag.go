package app

import (
	"math"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

// Files dragged from another app onto a card bring its apps onto the stage
// after a moment, for the files to be dropped there, as they do on macOS.
// The strip takes no files itself, it only watches them pass
// (ui.Element.OnFileDragHover): a window or a selection of text dragged over
// it is no file, and brings nothing.

// fileDwell is how long the files rest on a card before its apps come on:
// long enough to pass over a card on the way to another.
const fileDwell = 500 * time.Millisecond

// fileDrag is what files dragged over a strip are on, and since when.
type fileDrag struct {
	over bool // files are over the strip's window
	// at is where they were last, and in whether that was over the strip.
	at winapi.Point
	in bool
	// card is the key of the card they came on, "" for none, since when,
	// and picked that it was asked for: once, however long they stay.
	card   string
	since  time.Time
	picked bool
}

// follow takes the files to p, with cardAt telling the card at a point as
// the strip shows them now, and returns the key of the card to bring on, ""
// for none. The files come on a card only as they move onto it: cards that
// slide under them as they rest, as the one that takes the slot of the card
// just brought on, would otherwise bring the stages on in turn.
func (f *fileDrag) follow(p winapi.Point, now time.Time, cardAt func(winapi.Point) string) string {
	if !f.over {
		*f = fileDrag{}
		return ""
	}
	if !f.in || p != f.at {
		card := cardAt(p)
		if !f.in || card != cardAt(f.at) {
			f.card, f.since, f.picked = card, now, false
		}
		f.at, f.in = p, true
	}
	if f.card == "" || f.picked || now.Sub(f.since) < fileDwell {
		return ""
	}
	f.picked = true
	return f.card
}

// followFiles follows files dragged over the strip with the pointer at cur.
func (s *strip) followFiles(cur winapi.Point, now time.Time) {
	was := s.files.card
	if !s.shown || math.Abs(float64(s.revealAt())) > 0.5 {
		// A strip on its way in slides its cards under the files that
		// brought it out: they come on the one they are over once it is in.
		s.files.in = false
		s.files.card = ""
		if was != "" {
			s.v.redrawRegion(cardRegion(was))
		}
		return
	}
	pick := s.files.follow(cur, now, s.cardAt)
	if s.files.card != was {
		for _, key := range []string{was, s.files.card} {
			s.v.redrawRegion(cardRegion(key))
		}
	}
	// The apps on the stage already have nothing to bring.
	if g := s.d.setByKey(pick); g != nil && !g.staged {
		debugf("files dragged onto card %q", g.title())
		s.a.request(actPick, s.d, g)
	}
}

// cardAt is the key of the card at a point of the screen, "" for none.
func (s *strip) cardAt(p winapi.Point) string {
	if !s.shown || s.d.inOverview {
		return ""
	}
	x, y := s.toLocal(p)
	x -= s.revealAt()
	for key, r := range s.boxes {
		if inside(r, x, y, 0) {
			return key
		}
	}
	return ""
}
