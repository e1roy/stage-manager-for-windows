package app

import (
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

func TestStripClosePointerCoverage(t *testing.T) {
	for _, width := range []int32{600, 2200} {
		for _, delta := range []float32{0, 7, -7} {
			s, got, tt := testStrip(t)
			s.d.sets[0].windows[0].Frame = winapi.Rect{Right: width, Bottom: 1400}
			frame(tt)
			tt.MoveTo(centerPt(s.d.layout.cards[0]))
			frame(tt)
			tt.Advance(time.Second)
			frame(tt)
			r, ok := tt.Find(s.a.tr().CloseWindow)
			if !ok {
				t.Fatal("missing close")
			}
			x, y := center(r)
			y += delta
			if !s.over(winapi.Point{X: int32(x), Y: int32(y)}) {
				t.Errorf("pass through %v at %v,%v card %v", r, x, y, s.hits[0])
			}
			tt.MoveTo(ui.Point{X: x, Y: y})
			frame(tt)
			tt.Advance(time.Second)
			tt.ClickAt(ui.Point{X: x, Y: y})
			frame(tt)
			if len(*got) != 1 || (*got)[0] != (request{actClose, "mail"}) {
				t.Errorf("click %v got %v", delta, *got)
			}
		}
	}
}
