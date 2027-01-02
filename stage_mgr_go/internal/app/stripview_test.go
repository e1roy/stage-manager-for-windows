package app

import (
	"slices"
	"testing"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/ui"
)

type request struct {
	act action
	app string
}

// testStrip builds a strip of two apps whose cards report what they ask
// for, without any window or the system behind them.
func testStrip(t *testing.T) (*strip, *[]request, *ui.Tester) {
	t.Helper()
	var got []request
	a := &App{settings: settings.Default(), media: newMedia(), ready: true}
	a.act = func(act action, _ *display, s *set) { got = append(got, request{act, s.key}) }
	d := newDisplay(winapi.Monitor{})
	d.mon.Work = winapi.Rect{Right: 2000, Bottom: 900}
	// A drag also asks the mouse where it is (aimCard); where the display
	// is put here, no real pointer can be over the strip or the stage.
	d.mon.Monitor = d.mon.Work.Offset(-100000, 0)
	for i, app := range []string{"mail", "notes"} {
		w := catalog.Window{HWND: winapi.HWND(i + 1), Title: app, App: app, Frame: winapi.Rect{Right: 1600, Bottom: 1000}}
		d.sets = append(d.sets, newSet([]*group{{app: app, name: app, windows: []catalog.Window{w}, z: i}}))
	}
	s := &strip{a: a, d: d, shown: true, scale: 1, rect: winapi.Rect{Right: 200, Bottom: 900}}
	d.strip = s
	tt := ui.NewTester(s.view, 200, 900)
	frame(tt)
	return s, &got, tt
}

func center(r ui.Rect) (float32, float32) { return r.X + r.W/2, r.Y + r.H/2 }

func centerPt(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

func TestClickPicksCard(t *testing.T) {
	s, got, tt := testStrip(t)
	x, y := center(s.d.layout.cards[1])
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if len(*got) != 1 || (*got)[0] != (request{actPick, "notes"}) {
		t.Fatalf("requests %v", *got)
	}
	if s.dragging {
		t.Fatal("a click left the strip dragging")
	}
}

func TestDragOutJoinsStage(t *testing.T) {
	s, got, tt := testStrip(t)
	x, y := center(s.d.layout.cards[0])
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Frame()
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	for i := 1; i <= 10; i++ {
		tt.MoveTo(ui.Point{X: x + float32(i)*25, Y: y})
		tt.Frame()
	}
	if !s.dragging {
		t.Fatal("not dragging after the pointer moved")
	}
	tt.Release(ui.Point{X: x + 250, Y: y})
	tt.Frame()
	if len(*got) != 1 || (*got)[0] != (request{actJoin, "mail"}) {
		t.Fatalf("requests %v", *got)
	}
	if s.dragging {
		t.Fatal("still dragging after release")
	}
}

// From a strip on the right, the stage is leftward: a card dragged that
// way joins it, one dragged as far the other way does not.
func TestRightStripDragsLeftToStage(t *testing.T) {
	drag := func(dx float32) []request {
		s, got, tt := testStrip(t)
		s.a.settings.Sides = map[string]settings.Side{s.d.mon.Device: settings.Right}
		frame(tt)
		card := s.d.layout.cards[0]
		x, y := center(card)
		if edge := s.d.viewW - stripPadLeft; card.X+card.W < edge-0.01 || card.X+card.W > edge+0.01 {
			t.Fatalf("a card of a strip on the right ends at %v, want %v", card.X+card.W, edge)
		}
		tt.MoveTo(ui.Point{X: x, Y: y})
		tt.Frame()
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.Frame()
		for i := 1; i <= 10; i++ {
			tt.MoveTo(ui.Point{X: x + float32(i)*dx/10, Y: y})
			tt.Frame()
		}
		tt.Release(ui.Point{X: x + dx, Y: y})
		tt.Frame()
		return *got
	}
	if got := drag(-250); len(got) != 1 || got[0] != (request{actJoin, "mail"}) {
		t.Fatalf("dragged toward the stage: requests %v", got)
	}
	if got := drag(250); len(got) != 0 {
		t.Fatalf("dragged away from the stage: requests %v", got)
	}
}

func TestShortDragReturnsWithoutClick(t *testing.T) {
	s, got, tt := testStrip(t)
	x, y := center(s.d.layout.cards[0])
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Frame()
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	for i := 1; i <= 4; i++ {
		tt.MoveTo(ui.Point{X: x, Y: y + float32(i)*10})
		tt.Frame()
	}
	tt.Release(ui.Point{X: x, Y: y + 40})
	tt.Frame()
	tt.Advance(time.Second)
	if len(*got) != 0 {
		t.Fatalf("a drag that went nowhere asked for %v", *got)
	}
}

func TestContextMenu(t *testing.T) {
	s, got, tt := testStrip(t)
	x, y := center(s.d.layout.cards[0])
	tt.RightClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if m := tt.Menu(); len(m) == 0 || m[0] != s.a.tr().PickStage {
		t.Fatalf("menu %v", m)
	}
	if err := tt.ChooseMenuItem(s.a.tr().CloseWindow); err != nil {
		t.Fatal(err)
	}
	frame(tt)
	if len(*got) != 1 || (*got)[0] != (request{actClose, "mail"}) {
		t.Fatalf("requests %v", *got)
	}
}

// A right click between the cards goes on to what is below the strip; one
// on a card and a left click do not.
func TestRightClickBetweenCardsGoesOn(t *testing.T) {
	s, _, tt := testStrip(t)
	n := 0
	s.v.bare = func() { n++ }
	last := s.d.layout.cards[1]
	empty := ui.Point{X: last.X + last.W/2, Y: last.Y + last.H + 80}
	tt.ClickAt(empty)
	if n != 0 {
		t.Fatal("handed on a left click")
	}
	tt.RightClickAt(empty)
	if m := tt.Menu(); n != 1 || len(m) != 0 {
		t.Fatalf("handed on %d clicks, menu %v", n, m)
	}
	tt.RightClickAt(centerPt(last))
	if m := tt.Menu(); n != 1 || len(m) == 0 {
		t.Fatalf("on a card: handed on %d clicks, menu %v", n-1, m)
	}
}

func TestHiddenStripHasNoHits(t *testing.T) {
	s, _, tt := testStrip(t)
	if len(s.hits) != 2 {
		t.Fatalf("hits %v", s.hits)
	}
	s.shown = false
	frame(tt)
	if len(s.hits) != 0 {
		t.Fatalf("a hidden strip keeps hits %v", s.hits)
	}
	if s.footerHit.W != 0 {
		t.Fatalf("a hidden strip keeps its footer %v", s.footerHit)
	}
}

// A floating strip sliding out is away, for its window to hide, only once
// it has stopped, and in a frame that asks for no other: sooner, the frame
// left waiting would start the next slide in late and end it at once.
func TestStripAwayOnceStopped(t *testing.T) {
	s, _, tt := testStrip(t)
	s.shown = false
	frame(tt)
	for at := time.Duration(0); at < 3*time.Second; at += 10 * time.Millisecond {
		if s.away {
			if tt.FrameRequested() {
				t.Fatalf("away at %v with a frame to come", at)
			}
			return
		}
		tt.Advance(10 * time.Millisecond)
	}
	t.Fatal("never away")
}

// The band at the bottom of the strip takes the pointer, to bring up the
// overview's button, and a click there opens the overview. While the
// overview shows, the band is gone.
func TestFooterOpensOverview(t *testing.T) {
	s, _, tt := testStrip(t)
	var got []action
	s.a.act = func(act action, d *display, _ *set) {
		if d != s.d {
			t.Errorf("asked for display %p, not %p", d, s.d)
		}
		got = append(got, act)
	}
	x, y := center(footerButton(200, 900, s.a.panel(), false))
	if !s.over(winapi.Point{X: int32(x), Y: int32(y)}) {
		t.Fatalf("the strip lets the pointer through at its footer %v", s.footerHit)
	}
	if s.over(winapi.Point{X: int32(x), Y: int32(s.footerHit.Y - 10)}) {
		t.Fatal("the strip takes the pointer above its footer, where no card is")
	}
	// A narrow panel leaves the bottom beside it to the desktop.
	s.a.settings.PanelWidth = 0.3
	frame(tt)
	if s.over(winapi.Point{X: stripPadLeft + 4, Y: int32(y)}) {
		t.Fatalf("the strip takes the pointer beside a narrow panel, in %v", s.footerHit)
	}
	s.a.settings.PanelWidth = 1
	frame(tt)
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Frame()
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if len(got) != 1 || got[0] != actOverview {
		t.Fatalf("requests %v", got)
	}
	s.d.inOverview = true
	frame(tt)
	if s.footerHit.W != 0 {
		t.Fatalf("the footer stays %v while the overview shows", s.footerHit)
	}
}

func TestShiftClickJoinsStage(t *testing.T) {
	s, got, tt := testStrip(t)
	s.d.model.Init("code", time.Now())
	p := centerPt(s.d.layout.cards[1])
	tt.Press(p, ui.Shift)
	tt.Release(p)
	tt.Frame()
	if len(*got) != 1 || (*got)[0] != (request{actJoin, "notes"}) {
		t.Fatalf("requests %v", *got)
	}
}

func TestSetCardSplits(t *testing.T) {
	s, got, tt := testStrip(t)
	s.d.sets = []*set{newSet([]*group{s.d.sets[0].apps[0], s.d.sets[1].apps[0]})}
	frame(tt)
	// The card slides to its new place first.
	tt.Advance(time.Second)
	tt.Frame()
	if len(s.d.layout.cards) != 1 {
		t.Fatalf("%d cards for one set", len(s.d.layout.cards))
	}
	x, y := center(s.d.layout.cards[0])
	tt.RightClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if err := tt.ChooseMenuItem(s.a.tr().SplitSet); err != nil {
		t.Fatalf("%v; menu %v", err, tt.Menu())
	}
	frame(tt)
	if len(*got) != 1 || (*got)[0] != (request{actSplit, "mail"}) {
		t.Fatalf("requests %v", *got)
	}
}

// The stage's own card, of two apps, splits too; the card menu no longer
// picks companions, which the settings do.
func TestStagedCardSplits(t *testing.T) {
	s, got, tt := testStrip(t)
	s.d.sets = []*set{newSet([]*group{s.d.sets[0].apps[0], s.d.sets[1].apps[0]})}
	s.d.sets[0].staged = true
	s.d.sets[0].windows[0].Exe = `C:\Tools\mail.exe`
	frame(tt)
	tt.Advance(time.Second)
	tt.Frame()
	x, y := center(s.d.layout.cards[0])
	tt.RightClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if err := tt.ChooseMenuItem(s.a.tr().CompanionLabel); err == nil {
		t.Fatal("the card menu picks companions")
	}
	tt.RightClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if err := tt.ChooseMenuItem(s.a.tr().SplitSet); err != nil {
		t.Fatalf("%v; menu %v", err, tt.Menu())
	}
	frame(tt)
	if len(*got) != 1 || (*got)[0] != (request{actSplit, "mail"}) {
		t.Fatalf("requests %v", *got)
	}
}

// Dragged down past the next card, a card takes its place.
func TestDragDownReorders(t *testing.T) {
	s, got, tt := testStrip(t)
	x, y := center(s.d.layout.cards[0])
	step := s.d.layout.extent / 10
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Frame()
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.Frame()
	for i := 1; i <= 10; i++ {
		tt.MoveTo(ui.Point{X: x, Y: y + float32(i)*step})
		tt.Frame()
	}
	if c := s.a.cardDrag; c == nil || c.aim != aimSort || c.at != 1 {
		t.Fatalf("dragged %+v", c)
	}
	tt.Release(ui.Point{X: x, Y: y + 10*step})
	tt.Frame()
	if len(*got) != 1 || (*got)[0] != (request{actReorder, "mail"}) {
		t.Fatalf("requests %v", *got)
	}
}

// The strip makes room for a card coming in from another display's strip,
// and around one of its own dragged up or down, which is drawn last.
func TestRoomForDraggedCard(t *testing.T) {
	s, _, _ := testStrip(t)
	other := &display{}
	s.a.cardDrag = &cardDrag{from: other, key: "music", aim: aimMove, to: s.d, at: 1}
	if slots, n, order := s.room(); !slices.Equal(slots, []int{0, 2}) || n != 3 || !slices.Equal(order, []int{0, 1}) {
		t.Fatalf("coming in: slots %v of %d, order %v", slots, n, order)
	}
	s.a.cardDrag = &cardDrag{from: s.d, key: "mail", aim: aimSort, to: s.d, at: 1}
	if slots, n, order := s.room(); !slices.Equal(slots, []int{0, 0}) || n != 2 || !slices.Equal(order, []int{1, 0}) {
		t.Fatalf("held: slots %v of %d, order %v", slots, n, order)
	}
	// Let go, it takes the slot it was dragged to till the strip has it.
	s.a.cardDrag.done = true
	if slots, _, order := s.room(); !slices.Equal(slots, []int{1, 0}) || !slices.Equal(order, []int{0, 1}) {
		t.Fatalf("let go: slots %v, order %v", slots, order)
	}
}

// The card of the stage last left is marked, whichever way the stage
// changed, and none is with the setting off.
func TestMarksPreviousStage(t *testing.T) {
	s, _, tt := testStrip(t)
	if s.previous != "" {
		t.Fatalf("%q marked before any switch", s.previous)
	}
	now := time.Now()
	s.d.model.Strip([]string{"mail", "notes", "code"})
	s.d.model.Switch([]string{"code"}, now)
	s.d.model.Switch([]string{"notes"}, now)
	frame(tt)
	if s.previous != "code" {
		t.Fatalf("marked %q, want code", s.previous)
	}
	s.d.model.Switch([]string{"mail"}, now)
	frame(tt)
	if s.previous != "notes" {
		t.Fatalf("marked %q, want notes", s.previous)
	}
	// Minimized, the stage does not come back by itself, but it was the last.
	(&switchRequest{d: s.d, next: []string{"code"}, minimized: true}).commit(now)
	frame(tt)
	if s.previous != "mail" {
		t.Fatalf("marked %q after a minimize, want mail", s.previous)
	}
	s.a.settings.MarkPrevious = false
	frame(tt)
	if s.previous != "" {
		t.Fatalf("marked %q with the setting off", s.previous)
	}
}

// The pointer over a card makes it grow and leaves it turned as it rests, as
// on macOS; one being dragged turns to face the user.
func TestHoverGrowsWithoutTurning(t *testing.T) {
	s, _, tt := testStrip(t)
	rest, dragged := cardTilts(s.a.settings.Tilt)
	if rest == 0 || dragged >= rest {
		t.Fatalf("tilts %v at rest, %v dragged", rest, dragged)
	}
	p := centerPt(s.d.layout.cards[0])
	tt.MoveTo(p)
	tt.Frame()
	tt.Advance(2 * time.Second)
	an := s.d.card("mail").an
	if an.lift.Target() != cardHoverLift || an.tilt.Target() != rest || an.tilt.Peek() != rest {
		t.Fatalf("hovered: lift %v, tilt %v→%v, want %v and %v", an.lift.Target(), an.tilt.Peek(), an.tilt.Target(), cardHoverLift, rest)
	}
	tt.Press(p, 0)
	tt.MoveTo(ui.Point{X: p.X, Y: p.Y + 40})
	tt.Frame()
	if !s.d.card("mail").dragging || an.tilt.Target() != dragged {
		t.Fatalf("dragged: tilt target %v, want %v", an.tilt.Target(), dragged)
	}
}

// While the pointer is on a card, a button at its front window's top right
// turns red under the pointer and closes the card's windows, rather than
// the card taking the click.
func TestCardCloseButton(t *testing.T) {
	s, got, tt := testStrip(t)
	tt.MoveTo(centerPt(s.d.layout.cards[0]))
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	r, ok := tt.Find(s.a.tr().CloseWindow)
	if !ok {
		t.Fatalf("no close button on the hovered card: %q", tt.Texts())
	}
	// With the pointer on the card, not on the button, the button shows in
	// full, and the strip, at rest, asks for no frame.
	if an := s.d.card("mail").an; an == nil || an.close.Peek() != 1 {
		t.Fatalf("the close button of the hovered card shows %v", an.close.Peek())
	}
	if tt.FrameRequested() {
		t.Fatal("a strip hovered at rest asks for a frame")
	}
	x, y := center(r)
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Advance(time.Second)
	if c := tt.Image().RGBAAt(int(x+r.W/4), int(y)); c.R < 150 || c.G > 100 {
		t.Fatalf("close button under the pointer is %v, not red", c)
	}
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if len(*got) != 1 || (*got)[0] != (request{actClose, "mail"}) {
		t.Fatalf("requests %v", *got)
	}
}

// A window with a card of its own goes by its title, and its card's menu
// keeps the windows of its app together again.
func TestSplitWindowCard(t *testing.T) {
	s, got, tt := testStrip(t)
	g := s.d.sets[0].apps[0]
	for _, ws := range [][]catalog.Window{g.windows, s.d.sets[0].windows} {
		ws[0].Exe, ws[0].Program, ws[0].Title = `C:\Tools\mail.exe`, `C:\TOOLS\MAIL.EXE`, "Inbox"
		ws[0].App = catalog.Unit(ws[0].Program, ws[0].HWND)
	}
	if title := s.d.sets[0].title(); title != "Inbox" {
		t.Fatalf("title %q", title)
	}
	x, y := center(s.d.layout.cards[0])
	tt.RightClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if err := tt.ChooseMenuItem(s.a.tr().KeepTogetherLabel); err == nil {
		t.Fatal("the menu keeps windows together while they are not split")
	}
	s.a.settings.SplitWindows = true
	tt.RightClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if err := tt.ChooseMenuItem(s.a.tr().KeepTogetherLabel); err != nil {
		t.Fatalf("%v; menu %v", err, tt.Menu())
	}
	frame(tt)
	if len(*got) != 1 || (*got)[0] != (request{actKeepTogether, "mail"}) {
		t.Fatalf("requests %v", *got)
	}
}

// A card dragged across the panel does not light it up, nor brings it in:
// while the button is down on a card, the pointer is over nothing else.
func TestDragOverPanelLeavesIt(t *testing.T) {
	s, _, tt := testStrip(t)
	from := centerPt(s.d.layout.cards[1])
	tt.MoveTo(from)
	tt.Frame()
	tt.Press(from, 0)
	tt.Frame()
	to := centerPt(s.footerHit)
	for i := 1; i <= 10; i++ {
		k := float32(i) / 10
		tt.MoveTo(ui.Point{X: from.X + (to.X-from.X)*k, Y: from.Y + (to.Y-from.Y)*k})
		tt.Frame()
	}
	if s.footHover || s.v.hovered(footerKey) {
		t.Fatal("the panel is hovered under a dragged card")
	}
	tt.Release(to)
	tt.Frame()
}

// A floating strip slid out and in again takes the pointer on its cards
// where they rest, not where they were while it was away: the poll asks it
// whether the pointer is on a card (strip.over), to keep it in.
func TestStripHitsAfterSlideIn(t *testing.T) {
	s, _, tt := testStrip(t)
	s.visible = true
	s.setShown(false)
	tt.Advance(2 * time.Second)
	if !s.away {
		t.Fatal("never away")
	}
	s.setShown(true)
	tt.Advance(2 * time.Second)
	for i, r := range s.hits {
		if r != s.d.layout.cards[i] {
			t.Fatalf("card %d takes the pointer at %v, resting at %v", i, r, s.d.layout.cards[i])
		}
	}
	x, y := center(s.d.layout.cards[0])
	if !s.over(winapi.Point{X: int32(x), Y: int32(y)}) {
		t.Fatal("the pointer on a card is not over the strip")
	}
}

// giveWay has the card of notes give way to that of another app, whose
// windows fly into it, as a switch does once it commits.
func giveWay(s *strip, tt *ui.Tester) {
	s.d.sets[1] = newSet(groupsOfApps("other"))
	s.d.landing["other"] = true
	frame(tt)
}

// A card that gives way to another with the button down on it leaves the
// click to the one in its place, which the user sees there as they let go.
func TestClickGoesToTheCardInPlace(t *testing.T) {
	press := func(t *testing.T) (*strip, *[]request, *ui.Tester, ui.Point) {
		s, got, tt := testStrip(t)
		p := centerPt(s.d.layout.cards[1])
		tt.MoveTo(p)
		frame(tt)
		tt.Press(p, 0)
		frame(tt)
		return s, got, tt, p
	}
	for _, c := range []struct {
		name string
		by   []float32 // how far below where it went down the pointer goes
		want []request
	}{
		{"let go where it went down", nil, []request{{actPick, "other"}}},
		{"held by an unsteady hand", []float32{3}, []request{{actPick, "other"}}},
		{"moved on over the card", []float32{20}, nil},
		{"moved away and back", []float32{20, 0}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, got, tt, p := press(t)
			giveWay(s, tt)
			at := p
			for _, by := range c.by {
				at.Y = p.Y + by
				tt.MoveTo(at)
				frame(tt)
			}
			tt.Release(at)
			frame(tt)
			if !slices.Equal(*got, c.want) {
				t.Errorf("requests %v, want %v", *got, c.want)
			}
		})
	}
	t.Run("let go over another card", func(t *testing.T) {
		s, got, tt, _ := press(t)
		giveWay(s, tt)
		tt.Release(centerPt(s.d.layout.cards[0]))
		frame(tt)
		if len(*got) != 0 {
			t.Errorf("requests %v, want none", *got)
		}
	})
	t.Run("pressed on the close button", func(t *testing.T) {
		s, got, tt := testStrip(t)
		tt.MoveTo(centerPt(s.d.layout.cards[1]))
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		r, ok := tt.Find(s.a.tr().CloseWindow)
		if !ok {
			t.Fatal("no close button")
		}
		tt.MoveTo(centerPt(r))
		tt.Frame()
		tt.Press(centerPt(r), 0)
		tt.Frame()
		giveWay(s, tt)
		tt.Release(centerPt(r))
		frame(tt)
		if len(*got) != 0 {
			t.Errorf("requests %v, want none", *got)
		}
	})
}

// A card that windows land in under the resting pointer stays as it is till
// their flights are gone and the pointer moves, but takes clicks.
func TestLandedCardWaitsForThePointer(t *testing.T) {
	s, got, tt := testStrip(t)
	p := centerPt(s.d.layout.cards[1])
	tt.MoveTo(p)
	frame(tt)
	s.a.hold = holdSwitch
	giveWay(s, tt)
	still := func(when string) {
		t.Helper()
		for range 3 {
			tt.Advance(100 * time.Millisecond)
			frame(tt)
		}
		an := s.d.card("other").an
		if an.lift.Target() != 1 || an.lift.Peek() != 1 || an.close.Target() != 0 || an.label.Target() != 0 {
			t.Fatalf("%s: lift %v, close button %v, name %v", when, an.lift.Peek(), an.close.Target(), an.label.Target())
		}
	}
	still("in the air")
	clear(s.d.landing)
	still("landed, the flights still over it")
	tt.MoveTo(ui.Point{X: p.X, Y: p.Y + 5})
	still("moved under them")
	tt.MoveTo(p)
	s.a.hold = holdNone
	still("the flights gone")
	tt.MoveTo(ui.Point{X: p.X + 1, Y: p.Y + 1})
	still("hardly moved")
	tt.ClickAt(p)
	tt.Frame()
	if len(*got) != 1 || (*got)[0] != (request{actPick, "other"}) {
		t.Fatalf("clicked: requests %v", *got)
	}
	// By itself, with no redraw from elsewhere.
	tt.MoveTo(ui.Point{X: p.X, Y: p.Y + 5})
	tt.Frame()
	tt.Frame()
	if an := s.d.card("other").an; an.lift.Target() != cardHoverLift {
		t.Fatalf("the pointer moved, yet the card is to lift to %v", an.lift.Target())
	}
}

// A floating strip with room shows by itself, unless only the screen's edge
// may bring it out. Then neither room nor a switch does, but a switch made
// from a strip that is out keeps it out for the windows to land.
func TestStripEdgeOnly(t *testing.T) {
	s, _, _ := testStrip(t)
	s.visible = true
	s.a.settings.EdgeOnly = true
	if !s.restsOut() {
		t.Fatal("the setting hides a fixed strip")
	}
	s.a.settings.Mode = settings.Floating
	s.a.settings.EdgeOnly = false
	if !s.restsOut() {
		t.Fatal("a floating strip with room does not show")
	}
	s.a.settings.EdgeOnly = true
	if s.restsOut() {
		t.Fatal("the strip shows with the pointer away from the edge")
	}

	s.setShown(false)
	s.visible = false
	s.holdOpen(time.Second)
	if s.shown || !s.holdUntil.IsZero() || !s.lastInside.IsZero() {
		t.Fatal("a switch brought the strip out")
	}
	// Sliding out, its window still shows, and the windows fly into it.
	s.visible = true
	s.holdOpen(time.Second)
	if !s.shown {
		t.Fatal("a strip on its way out went, with windows flying into it")
	}
	s.holdUntil = time.Time{}
	s.holdOpen(time.Second)
	if !s.shown || s.holdUntil.IsZero() {
		t.Fatal("a strip that is out does not stay for the windows to land")
	}
}

// The poll hides the strip with the pointer away, room or not, and brings it
// out at the screen's edge.
func TestStripEdgeOnlyPoll(t *testing.T) {
	s, _, _ := testStrip(t)
	s.a.settings.Mode = settings.Floating
	s.a.settings.EdgeOnly = true
	s.a.settings.StageList = false
	// There is no window behind the view: it counts as showing, and is not
	// slid all the way out, for the poll to have none to show or hide.
	s.visible = true
	m := s.d.mon.Monitor
	away := winapi.Point{X: m.Left + 1000, Y: m.Top + 450}
	edge := winapi.Point{X: m.Left, Y: m.Top + 450}
	now := time.Now()
	s.poll(away, now)
	if s.shown {
		t.Fatal("out with the pointer away")
	}
	for i := range 40 {
		s.poll(edge, now.Add(time.Duration(i)*16*time.Millisecond))
	}
	if !s.shown {
		t.Fatal("the pointer at the edge did not bring it out")
	}

	// Between two cards it stays; away from them it goes after edgeHide.
	r0, r1 := s.hits[0], s.hits[1]
	s.rect = s.rect.Offset(m.Left-s.rect.Left, 0)
	gap := winapi.Point{X: s.rect.Left + 100, Y: s.rect.Top + int32((r0.Y+r0.H+r1.Y)/2)}
	now = now.Add(time.Second)
	s.lastInside = now
	for i := range 100 {
		now = now.Add(time.Duration(i%2) * 32 * time.Millisecond)
		s.poll(gap, now)
	}
	if !s.shown {
		t.Fatal("went with the pointer between two cards")
	}
	// One that comes out by itself takes the pointer there as gone.
	s.a.settings.EdgeOnly, s.d.covered = false, true
	was := s.lastInside
	s.poll(gap, now.Add(time.Millisecond))
	if s.lastInside != was {
		t.Fatal("the pointer between two cards keeps any floating strip out")
	}
	s.a.settings.EdgeOnly, s.d.covered = true, false
	s.poll(away, now.Add(edgeHide-time.Millisecond))
	if !s.shown {
		t.Fatal("went before its time")
	}
	s.poll(away, now.Add(edgeHide))
	if s.shown {
		t.Fatal("still out after the pointer left")
	}
}

// Out for the settings, the strip leaves the clicks over their window to it,
// and goes in its time though the pointer is where a card is. Elsewhere on it
// the pointer uses it as any strip.
func TestStripPeekLeavesTheSettingsAlone(t *testing.T) {
	s, _, _ := testStrip(t)
	a, m := s.a, s.d.mon.Monitor
	a.settings.Mode, a.settings.EdgeOnly, a.settings.StageList = settings.Floating, true, false
	s.rect = s.rect.Offset(m.Left-s.rect.Left, 0)
	card := func(i int) winapi.Point {
		x, y := center(s.hits[i])
		return winapi.Point{X: s.rect.Left + int32(x), Y: s.rect.Top + int32(y)}
	}
	// The settings window lies over the first card, not the second.
	frame := winapi.Rect{Left: m.Left + 10, Top: m.Top, Right: m.Left + 800, Bottom: (card(0).Y + card(1).Y) / 2}
	a.settingsUI = &settingsWindow{frame: func() winapi.Rect { return frame }}
	away := func() {
		s.visible, s.shown, s.preview = true, false, false
		s.holdUntil, s.lastInside, s.clickThrough = time.Time{}, time.Time{}, false
	}

	away()
	s.peek(panelPeek)
	s.poll(card(0), s.holdUntil.Add(-time.Millisecond))
	if !s.shown || !s.clickThrough {
		t.Fatalf("over the settings window: out %v, lets clicks through %v", s.shown, s.clickThrough)
	}
	s.poll(card(0), s.holdUntil)
	if s.shown {
		t.Fatal("the pointer over the settings window keeps the strip out")
	}
	if !s.clickThrough {
		t.Fatal("on its way out it takes the clicks")
	}

	away()
	s.peek(panelPeek)
	s.poll(card(1), s.holdUntil)
	if !s.shown || s.clickThrough {
		t.Fatalf("with the pointer on a card: out %v, lets clicks through %v", s.shown, s.clickThrough)
	}
	// Used once, it is there to use, over the settings window too.
	s.poll(card(0), s.holdUntil.Add(time.Millisecond))
	if s.clickThrough {
		t.Fatal("a strip in use lets the clicks through")
	}

	// Made a fixed one meanwhile, it takes them as it always does.
	away()
	s.peek(panelPeek)
	a.settings.Mode = settings.Fixed
	s.clickThrough = true
	s.poll(card(0), s.holdUntil.Add(-time.Millisecond))
	if s.clickThrough {
		t.Fatal("a fixed strip lets the clicks through")
	}
	a.settings.Mode = settings.Floating

	// One that was out already is not there for the settings.
	away()
	s.shown = true
	s.peek(panelPeek)
	s.poll(card(0), s.holdUntil.Add(-time.Millisecond))
	if s.clickThrough {
		t.Fatal("a strip that was out lets the clicks through")
	}
}

// A strip the settings bring out goes again by itself, each change giving it
// its time anew and none cutting a longer stay short. A full-screen app
// keeps it away.
func TestStripPeek(t *testing.T) {
	s, _, _ := testStrip(t)
	s.a.settings.Mode = settings.Floating
	s.a.settings.EdgeOnly = true
	s.a.settings.StageList = false
	s.visible, s.shown = true, false // no window is behind the view to show
	m := s.d.mon.Monitor
	away := winapi.Point{X: m.Left + 1000, Y: m.Top + 450}
	s.peek(panelPeek)
	until := s.holdUntil
	s.poll(away, until.Add(-time.Millisecond))
	if !s.shown {
		t.Fatal("went before its time")
	}
	s.peek(panelPeek / 2)
	if !s.holdUntil.Equal(until) {
		t.Fatal("a shorter peek cut the stay short")
	}
	s.peek(2 * panelPeek)
	if !s.holdUntil.After(until) {
		t.Fatal("the next change did not give it its time anew")
	}
	s.poll(away, s.holdUntil)
	if s.shown {
		t.Fatal("still out after the peek")
	}
	s.d.autoHidden = true
	s.peek(panelPeek)
	if s.shown {
		t.Fatal("came out over a full-screen app")
	}
}
