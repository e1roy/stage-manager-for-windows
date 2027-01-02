package app

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/i18n"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// cardState is what a card remembers between frames.
type cardState struct {
	dx, dy   float32 // how far it is dragged
	dragging bool
	moved    bool // the press became a drag, so it is no click
	// poses are where the card's windows show on the flight layer while
	// it is dragged, and returning that it is on its way back.
	poses     map[winapi.HWND]pose
	returning bool
	// follow is how it followed the pointer as it was last dragged: not
	// at all, kept in the strip, or out of it.
	follow follow
	// an are the values it moves by, while the strip shows it, nil
	// otherwise: windows flying out of it start from its tilt and lift.
	an *cardAnims
	// arrive is where, on the screen, a card dragged in from another
	// display's strip was let go, for it to settle into its slot from
	// there rather than come in from the edge.
	arrive winapi.Rect
	// over is whether the pointer was on the card in the last frame, and
	// shook when the stage's card was last shaken (shakeGap).
	over  bool
	shook time.Time
	// quiet is set as windows fly into the card, until they are gone from the
	// flight layer and the pointer moved from quietAt, where it was as they
	// flew: till then the pointer over the card is no news to it.
	quiet   bool
	quietAt ui.Point
}

// stirred is how far, in DIPs, the pointer has to go to count as moved, and
// not only as held by a hand that clicks.
const stirred = 3

type follow int8

const (
	followNone follow = iota
	followIn
	followOut
)

// catchUp is the spring that takes up the gap between a dragged card and
// the pointer as the card leaves its strip, which held it, or comes back:
// quick, for the card is under the pointer again before it goes far. The
// gap starts from rest: what velocity Jump would make of it, jumping, is
// none the card had.
var catchUp = ui.Animation{Spring: ui.SpringOptions{Duration: 200 * time.Millisecond, Velocity: 1e-6, Precision: slidePrecision}}

// slidePrecision is how close, in DIPs, what slides comes to where it goes
// before it rests there: MyGo's default, a thousandth, is far below a
// pixel, and a card would be drawn for half a second more, still to the
// eye.
const slidePrecision = 0.05

func (d *display) card(key string) *cardState {
	st := d.cards[key]
	if st == nil {
		st = &cardState{}
		d.cards[key] = st
	}
	return st
}

// landingOf reports whether windows are flying into a card, or are out in
// the overview: either way it holds still and shows nothing till they land.
func (d *display) landingOf(s *set) bool {
	if d.inOverview {
		return true
	}
	for _, g := range s.apps {
		if d.landing[g.app] {
			return true
		}
	}
	return false
}

var (
	white     = style.RGB(255, 255, 255)
	pillColor = style.RGBA(18, 18, 22, 0.72)
	// Cards slide to their places and come in from the display's edge,
	// here the left one, cardEnter DIPs out and at cardEnterScale. They
	// leave at once: a card that goes is either flying to the stage, where
	// its flight takes over, or an app that closed.
	cardSlide      = precise(springFollow, slidePrecision)
	cardEnter      = float32(36)
	cardEnterScale = float32(0.86)
	// Opacity must not swing past 1, as the slide it goes with may.
	cardFade = fading(springRetreat)
	// cardTurn turns a card, in degrees, cardLift lifts it, by its scale,
	// and cardBack brings one dragged back to its slot, in DIPs.
	cardTurn = precise(springFollow, 0.02)
	cardLift = precise(springFollow, 0.0005)
	cardBack = precise(springRetreat, slidePrecision)
	// fadeQuick fades what the pointer lights up, and turns back smoothly
	// as the pointer leaves half-way.
	fadeQuick = fading(springFeedback)
	// ghostFade is how long the card of the apps on the stage takes to become
	// a ghost, or back to a card: as long as the windows take to leave it.
	ghostFade = fadeOver(320 * time.Millisecond)
	// shakeSize is how far, in DIPs, the stage's card is knocked aside when
	// clicked: the strip has the room, its cards keeping stripPadLeft and
	// stripPadRight from its edges. shakeSpring lets it swing back and forth
	// about its place, about 140 ms from side to side, as a shake does: a
	// spring that bounces a lot, which stills in half a second.
	shakeSize = float32(9)
	// shakeGap is the time before the pointer coming on the stage's card
	// shakes it again: the shake takes under a second, and has the card back
	// under the pointer, which is then no news.
	shakeGap    = 800 * time.Millisecond
	shakeSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 140 * time.Millisecond, Bounce: 0.8, Precision: slidePrecision}}
	// The badge on the card of the stage is a small green button of glass, as
	// the checks of macOS and Windows settings are: lit from the upper left,
	// with a gloss on its top, a shadow it casts on the card, and a white check
	// standing on it. It is kept light, in minty greens that end at the system
	// green rather than in the dark ones that give a button weight: on a card
	// that is a ghost, a heavy one pulls the eye from the card, and the check is
	// all it has to say.
	badgeLight  = style.RGB(178, 248, 196)
	badgeMid    = style.RGB(98, 222, 132)
	badgeDeep   = style.RGB(52, 199, 89)
	badgeEdge   = style.RGBA(30, 150, 66, 0.35)
	badgeCast   = style.RGBA(0, 60, 20, 0.3)
	badgeGloss  = style.RGBA(255, 255, 255, 0.55)
	badgeCheck  = style.RGB(255, 255, 255)
	badgeEmboss = style.RGBA(16, 120, 50, 0.35)
	// badgeTurn is how much of the card's turn the badge takes, as a share,
	// and badgePerspective how far away, in DIPs, it is seen from: the
	// closer, the more the side turned from the eye shrinks.
	badgeTurn        = float32(0.5)
	badgePerspective = float32(160)
)

// checkIcon is the mark in the badge: a bold check, in the text color.
var checkIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 12.6l4.4 4.4 7.8-9"/></svg>`))

// stageBadge draws the badge of the card of the stage in r, posed as pose
// says as it changes: grown to its size as it pops in, and turned about its
// own middle by a share of the card's turn. It
// turns itself, rather than ride in the layer of the card's windows and be
// turned back there: MyGo does not undo a turn inside a turned layer, it only
// squeezes by another. It is built of what MyGo has, which is linear
// gradients, inset shadows and the shadow below: a disc that goes from light
// at its upper left to green at its lower right, a light rim inside its top
// edge and a faint dark one inside its bottom, the gloss of a pill of white
// fading downward across its top half, and the check, white, over a copy of
// itself in green a little below, which makes it stand off the disc.
func stageBadge(r ui.Rect, pose func() style.Transform) {
	d := r.W
	ui.Box().Style(
		pos(r.X, r.Y, d, d), style.Radius(d/2),
		ui.LivePose(pose),
		ui.GradientFill(ui.LinearGradient{Angle: 155, Stops: []ui.GradientStop{{Color: badgeLight, At: 0}, {Color: badgeMid, At: 0.45}, {Color: badgeDeep, At: 1}}}),
		style.BorderWidth(max(d*0.03, 0.5)), style.BorderColor(badgeEdge),
		style.Shadow(
			style.BoxShadow{Y: d * 0.08, Blur: d * 0.22, Color: badgeCast},
			style.BoxShadow{Y: d * 0.05, Blur: d * 0.07, Color: style.RGBA(255, 255, 255, 0.5), Inset: true},
			style.BoxShadow{Y: -d * 0.07, Blur: d * 0.12, Color: style.RGBA(20, 140, 60, 0.22), Inset: true},
		),
	).Children(func() {
		ui.Box().Style(pos(d*0.13, d*0.05, d*0.74, d*0.44), style.Radius(d*0.22),
			ui.GradientFill(ui.LinearGradient{From: badgeGloss, To: style.RGBA(255, 255, 255, 0), Angle: 180}))
		// The check sits a little above the middle, where the eye puts it on a
		// lit disc, and its copy a little below it.
		mark := d * 0.6
		x, y := (d-mark)/2, (d-mark)/2+d*0.02
		ui.Icon(checkIcon).Style(pos(x, y+d*0.05, mark, mark), style.FontSize(mark), style.TextColor(badgeEmboss))
		ui.Icon(checkIcon).Style(pos(x, y, mark, mark), style.FontSize(mark), style.TextColor(badgeCheck))
	})
}

// view draws a strip: the cards of the apps off the stage, over nothing.
// The strip slides in and out (reveal), and its cards slide, turn and fade
// (cardAnims), by animated values MyGo moves at paint; what each card
// shows is a region of its own, drawn anew as the pointer comes on it or
// leaves it, and the list of the stage's windows and the overview's panel
// another (drawFront).
func (s *strip) view() {
	if s.v == nil {
		s.v = newSurface()
	}
	v := s.v
	c := ui.Current()
	c.Root().Style(style.Background(style.Transparent))
	size := c.Size()
	s.viewSize = size.Peek
	v.scroll = func(ev ui.ScrollEvent) bool {
		d := s.d
		d.scroll = min(max(d.scroll+ev.DY, 0), d.layout.maxScroll(d.viewH))
		return true
	}
	v.bare = func() { s.handing = true }
	// The targets show where the strip slid them.
	v.shift = func() ui.Point {
		if s.reveal == nil {
			return ui.Point{}
		}
		return ui.Point{X: s.reveal.Peek()}
	}
	root := v.mount(s.layoutPass, func() {
		ui.Watch(size.Get, func(_, _ ui.Size) { v.redraw() })
		s.reveal = ui.NewAnimated(s.revealTarget(), s.revealMotion())
		ui.Watch(s.reveal.Get, s.slide)
		ui.Watch(s.reveal.Settled, func(rest, _ bool) { s.away = !s.shown && rest })
		ui.Box().Style(fillWindow, ui.LivePose(ui.AnimatedPose{X: s.reveal})).Children(func() {
			v.region(stripBack, s.drawBack)
			ui.For(func() []string {
				v.laidOut()
				return s.keys
			}, func(k string) string { return k }, s.cardRow)
			v.region(stripFront, s.drawFront)
		})
	})
	root.OnFileDragHover(func(over bool) { s.files.over = over })
}

// The regions of a strip besides its cards': what shows under them, the
// hint of an empty strip, and over them, the list of the stage's windows
// and the overview's panel.
const (
	stripBack  = "back"
	stripFront = "front"
)

// cardRegion keys the region of the card of a set.
type cardRegion string

// layoutPass lays the strip out, before its regions draw (surface.mount's
// prepare): where each card goes, which the cards slide to, the order
// they show in, and where the strip slides. It reports whether what the
// regions read of it changed: as a card dragged moves the others, it
// does not.
func (s *strip) layoutPass() bool {
	d, v := s.d, s.v
	sz := s.viewSize()
	w, h := sz.Width, sz.Height
	d.viewW, d.viewH = w, h
	right := s.right()
	// The cards keep below the list of the stage's windows.
	staged := s.stageWindows()
	line := layoutLineup(len(staged), w, h, right)
	l := s.cardLayout(len(d.sets), w, h, d.scroll, line.extent)
	if d.scroll > l.maxScroll(h) {
		d.scroll = l.maxScroll(h)
		l = s.cardLayout(len(d.sets), w, h, d.scroll, line.extent)
	}
	d.layout = l
	slots, n, order := s.room()
	shown := l
	if n != len(d.sets) {
		shown = s.cardLayout(n, w, h, d.scroll, line.extent)
	}
	s.previous = s.previousStage()
	// Made anew, not changed in place: For compares them with the last.
	keys := make([]string, 0, len(order))
	layers := make([]any, 0, len(order)+2)
	layers = append(layers, stripBack)
	boxes := make(map[string]ui.Rect, len(order))
	var hits []ui.Rect
	for _, i := range order {
		g := d.sets[i]
		box := shown.cards[slots[i]]
		boxes[g.key] = box
		keys = append(keys, g.key)
		layers = append(layers, cardRegion(g.key))
		if st := d.cards[g.key]; st != nil && st.an != nil {
			aimAt(st.an.x, s.snap(box.X), cardSlide)
			aimAt(st.an.y, s.snap(box.Y), cardSlide)
			// A card let go here from another display's strip comes in
			// from where it was let go only as it is made: one already
			// here stays where it is.
			st.arrive = winapi.Rect{}
		}
		if s.shown {
			// Where the cards rest, as the strip slid in (strip.over).
			hits = append(hits, box)
		}
	}
	layers = append(layers, stripFront)
	changed := !slices.Equal(keys, s.keys) || s.empty != (n == 0) || len(staged) != len(s.listed) || line.extent != s.list.extent
	s.list, s.listed, s.empty = line, staged, n == 0
	s.keys, s.boxes, s.hits = keys, boxes, hits
	v.layered(layers...)
	// A floating strip slides out over its display's edge; its window
	// hides once it has stopped there (strip.poll).
	out := s.revealTarget()
	if s.reveal != nil {
		aimAt(s.reveal, out, s.revealMotion())
		s.away = !s.shown && s.reveal.Peek() == out && ui.Untrack(s.reveal.Settled)
	} else {
		s.away = !s.shown
	}
	return changed
}

// snap rounds v, in DIPs, to the display's pixels: a card comes to rest
// where layout would have placed it, on whole pixels, rather than between
// two, where every edge it has blurs.
func (s *strip) snap(v float32) float32 {
	k := s.scale
	if k <= 0 {
		k = 1
	}
	return float32(math.Round(float64(v)*k) / k)
}

// revealTarget is where the strip slides to: in, or out over its
// display's edge.
func (s *strip) revealTarget() float32 {
	if s.shown {
		return 0
	}
	return -(s.d.viewW + 32) * turnSign(s.right())
}

// revealMotion is how the strip slides: in with a little bounce, and out
// without, as past where it goes it is out of sight, and would only keep
// its window up a while longer, bouncing back out of sight.
func (s *strip) revealMotion() ui.Animation {
	if s.shown {
		return precise(springEmerge, slidePrecision)
	}
	return precise(springSink, slidePrecision)
}

// revealAt is how far the strip has slid, as it shows.
func (s *strip) revealAt() float32 {
	if s.reveal == nil {
		return s.revealTarget()
	}
	return s.reveal.Peek()
}

// slide follows the strip sliding to x: DWM's pictures of the stage's
// windows, which are not drawn with it, slide with it by hand.
func (s *strip) slide(x, _ float32) {
	s.placeThumbs(s.thumbWant, x)
	s.v.repoint()
}

// drawBack draws what shows under the cards: the hint of a strip with
// none.
func (s *strip) drawBack() {
	s.v.laidOut()
	if s.empty && s.a.ready {
		emptyHint(s.a.tr(), s.d.viewW, s.d.viewH)
	}
}

// drawFront draws what shows over the cards: the overview's panel, and
// the list of the stage's windows, should the cards scroll up to it.
func (s *strip) drawFront() {
	a, d, v := s.a, s.d, s.v
	v.laidOut()
	w, h := d.viewW, d.viewH
	if debugOn {
		t0 := time.Now()
		s.frames.frame(v.now, s.motion())
		s.frames.burst("strip " + d.mon.Device)
		defer func() { s.frames.built(time.Since(t0)) }()
	}
	footer := ui.Rect{}
	if a.ready && !d.inOverview {
		footer = s.footer(w, h)
	} else {
		s.footState(false, false)
	}
	list := s.lineupView(s.list, s.listed, s.revealAt())
	s.footerHit, s.lineupHit = footer, list
}

// footerKey is the target of the overview's panel.
const footerKey = "footer"

// footer draws the panel at the bottom of the strip that opens the
// overview. It comes in as the pointer nears it (strip.approach), or for a
// moment as the settings size it, so the strip looks as it does on macOS
// until it is wanted. It returns where it takes the pointer, for hit
// testing. Joined to the corner button below it, it draws the top of the
// one button the two make.
func (s *strip) footer(w, h float32) ui.Rect {
	a, d, v := s.a, s.d, s.v
	p := a.panel()
	joined := s.joined
	band := footerBand(w, h, p, s.right())
	r := footerButton(w, h, p, s.right())
	if joined {
		band, r = jointBand(w, h, p), jointButton(w, h, p)
	}
	t := v.target(footerKey, band)
	t.cursor = style.CursorPointer
	hovered, pressed := v.hovered(footerKey), v.pressed(footerKey)
	s.footState(hovered, pressed)
	now := time.Now()
	peek := now.Before(a.panelUntil)
	// The corner button joined to it lights it up, presses it and shows
	// it as it does itself.
	if hint := s.joint(); hint != nil {
		hovered, pressed = hovered || hint.hover, pressed || hint.pressing
		peek = peek || now.Before(hint.peek)
	}
	// A click lights the panel up and lets it go with a little pop, so it
	// is seen to take the click in the moment before the overview opens.
	t.click = func(ui.Modifiers) {
		debugf("overview panel clicked on %s", d.mon.Device)
		a.requestOverview(d)
		d.flashAt = time.Now()
		if hint := s.joint(); hint != nil {
			hint.redraw()
		}
		s.redrawFront()
	}
	flash := d.flash(now)
	if flash > 0 {
		s.redrawFront()
	}
	near := s.near
	if hovered || pressed || peek {
		near = 1
	}
	op := max(v.to("footer.shown", near, fadeQuick), flash)
	// The glass is taken as the panel comes in, while nothing of it
	// shows yet to be taken with what is behind it.
	if near > 0 && !s.frosted {
		s.frosted = true
		s.frost(s.buttonScreen(r))
	} else if near == 0 && op == 0 {
		s.frosted = false
	}
	hot := v.to("footer.hot", b2f(hovered), fadeQuick)
	down := v.to("footer.down", b2f(pressed), panelPress)
	press := v.to("footer.press", 1-0.08*b2f(pressed), precise(springFeedback, 0.0005))
	lit := max(down, flash)
	accent, outlined := a.accent()
	// Under the pointer the border takes the accent, as the corner
	// button's does; otherwise the panel keeps the faint edge it rests
	// with.
	edge := panelEdge(hot, lit, accent, outlined)
	ui.Box().Style(posRect(band)).Children(func() {
		if joined {
			s.jointFooter(band, r, op, hot, lit, accent, edge)
			return
		}
		// It grows into place as it comes in.
		scale := (0.9 + 0.1*op) * press * (1 + 0.04*flash)
		bg := panelFill(float32(a.settings.PanelOpacity), hot).Mix(accent, lit)
		// Its corners round as a window's do on Windows 11, less on a
		// thin panel.
		radius := min(8, r.H/4)
		at := pos(r.X-band.X, r.Y-band.Y, r.W, r.H)
		if b := s.glass.bmp; b != nil {
			ui.Image(b).Fit(ui.FillBox).Style(at, style.Radius(radius), style.Scale(scale), style.Opacity(op))
		}
		ui.Row().Style(at, style.Align(style.Center), style.Justify(style.Center),
			style.Radius(radius), style.Background(bg), style.BorderWidth(1), style.BorderColor(edge),
			style.Shadow(style.BoxShadow{Y: 4, Blur: 14, Color: style.RGBA(0, 0, 0, 0.28)}),
			style.Scale(scale), style.Opacity(op),
		).Children(func() {
			if g := min(16, r.H*0.42, r.W*0.6); g >= 8 {
				overviewGlyph(g, white)
			}
		})
	})
	if !s.shown {
		return ui.Rect{}
	}
	return band
}

// jointFooter draws the panel as the top of one button with the corner
// button below it (corner.go): flush with the display's left edge and the
// taskbar, outlined and rounded all round with it, as one button, but not
// between the two, and the overview's mark centered on the two. Neither
// grows nor shrinks, which would part them.
func (s *strip) jointFooter(band, r ui.Rect, op, hot, lit float32, accent, edge style.Color) {
	bg := panelFill(float32(s.a.settings.PanelOpacity), hot).Mix(accent, lit)
	below := s.cornerHeight()
	g, gh, y := jointGlyphBox(r.H, below, r.W)
	x0, y0 := r.X-band.X, r.Y-band.Y
	radius := style.Radius(jointRadius, jointRadius, 0, 0)
	// The glass is the whole button's: the panel shows its top.
	if b := s.glass.bmp; b != nil {
		ui.Box().Style(pos(x0, y0, r.W, r.H), radius, style.Overflow(style.Clip), style.Opacity(op)).Children(func() {
			ui.Image(b).Fit(ui.FillBox).Style(pos(0, 0, r.W, r.H+below))
		})
	}
	ui.Box().Style(pos(x0, y0, r.W, r.H), radius, style.Background(bg),
		style.BorderWidth(1, 1, 0, 1), style.BorderColor(edge), style.Opacity(op))
	if y+gh <= r.H && g >= 8 {
		ui.Box().Style(style.Position(style.Absolute), style.Left(x0+(r.W-g)/2), style.Top(y0+y), style.Opacity(op)).Children(func() {
			overviewGlyph(g, white)
		})
	}
}

var (
	// The press shows at once; the flash of a click fades as the overview
	// opens.
	panelPress = ui.Animation{Duration: 70 * time.Millisecond, NonMotion: true}
	panelFlash = ui.Animation{Duration: 420 * time.Millisecond, NonMotion: true}
)

func b2f(v bool) float32 {
	if v {
		return 1
	}
	return 0
}

// panel is the size of the overview's panel the settings give.
func (a *App) panel() panel {
	return panel{share: float32(a.settings.PanelWidth), h: float32(a.settings.PanelHeight)}
}

// cardLayout lays out n cards in a strip's view of w by h, scrolled by
// scroll, below a list of the stage's windows head tall. It is the one
// place that reads what the layout depends on, so that the flights land
// where view draws the cards, and reveal scrolls to where they are: a
// setting added to the layout is added here, for all of them.
func (s *strip) cardLayout(n int, w, h, scroll, head float32) stripLayout {
	a := s.a
	return layoutStrip(n, w, h, scroll, float32(a.settings.Spacing), a.panel(), head, float32(a.settings.CardsAt), s.right())
}

// restingLayout lays out a strip's cards as view last drew them, from the
// size and scroll it left: for the flights and reveal, between frames.
func (s *strip) restingLayout() (stripLayout, float32) {
	d := s.d
	head := s.lineupFor(d.viewW, d.viewH).extent
	return s.cardLayout(len(d.sets), d.viewW, d.viewH, d.scroll, head), head
}

// panelPeek is how long the strips show the overview's panel after the
// settings size it, though the pointer is not there, and how long those that
// are away come out as the settings change them.
const panelPeek = 1500 * time.Millisecond

// showStrips brings every floating strip out for a moment, as the settings
// change how it looks. Called after the change is applied, it brings out the
// strips of the displays as they are then, but for those a full-screen app or
// an exception keeps away: auto-hide goes by the foreground, which the
// settings window has.
func (a *App) showStrips() {
	if !a.ready || a.quitting {
		return
	}
	for _, d := range a.displays {
		if s := d.strip; s != nil && (s.shown || !a.keptAway(s)) {
			s.peek(panelPeek)
		}
	}
}

// showPanel shows the overview's panel on every strip for a moment, as the
// settings size it, and puts it away after.
func (a *App) showPanel() {
	a.panelUntil = time.Now().Add(panelPeek)
	a.showStrips()
	a.redraw()
	after(panelPeek+20*time.Millisecond, a.redraw)
}

// overviewGlyph draws the mark of the overview: four windows side by side.
func overviewGlyph(size float32, color style.Color) {
	h, g := size*glyphAspect, size*0.14
	cw, ch := (size-g)/2, (h-g)/2
	ui.Box().Style(style.Width(size), style.Height(h)).Children(func() {
		for i := 0; i < 4; i++ {
			x, y := float32(i%2)*(cw+g), float32(i/2)*(ch+g)
			ui.Box().Style(pos(x, y, cw, ch), style.Radius(1.6), style.Background(color))
		}
	})
}

func emptyHint(tr *i18n.Strings, w, h float32) {
	ui.Column().Style(pos(0, h/2-30, w, 60), style.Align(style.Center), style.Justify(style.Center), style.Gap(4)).Children(func() {
		ui.Text(tr.EmptyStrip).Style(style.FontSize(13), style.TextColor(style.RGBA(255, 255, 255, 0.78)), style.FontWeight(style.Bold))
		ui.Text(tr.EmptyStripHint).Style(style.FontSize(11), style.TextColor(style.RGBA(255, 255, 255, 0.55)))
	})
}

// cardPart keys a value a card animates, and the targets of the card
// (part "") and of its close button.
type cardPart struct{ card, part string }

// cardAnims are the values a card moves by, which MyGo moves at paint
// (ui.LivePose, ui.LiveOpacity): a card sliding to its slot, turning and
// lifting under the pointer, or fading to a ghost draws nothing anew. A
// spring retargeted on the way keeps its velocity, and while the desktop
// asks for less motion what moves goes at once, while what fades still
// fades.
type cardAnims struct {
	// x and y are where its slot is, and grow and in how far it has come
	// in, at its size and opacity; shown is 0 while it shows elsewhere, on
	// the flight layer.
	x, y, grow, in, shown *ui.Animated
	// dx and dy are how far it is dragged, gap the distance the strip's
	// edge put between it and the pointer, and shake how far a shake
	// knocked it aside.
	dx, dy, gap, shake *ui.Animated
	tilt, lift         *ui.Animated
	// ghost is how far it is the stage's ghost, close and label how far
	// its close button and its name show, mark its outline as the stage
	// last left, and merge that as the card another goes into.
	ghost, close, label, mark, merge *ui.Animated
}

// offset is how far across and down the card shows from its slot.
func (an *cardAnims) offset() (float32, float32) {
	return an.dx.Peek() + an.gap.Peek() + an.shake.Peek(), an.dy.Peek()
}

// setByKey is the set of the card of key, nil for none.
func (d *display) setByKey(key string) *set {
	for _, g := range d.sets {
		if g.key == key {
			return g
		}
	}
	return nil
}

// cardRow makes the card of the set of key, for as long as the strip has
// it: its animated values and the element they move, and in it, the
// region its windows, icons and badge are drawn in.
func (s *strip) cardRow(key string) {
	a, d, v := s.a, s.d, s.v
	st := d.card(key)
	g := d.setByKey(key)
	box := s.boxes[key]
	sign := turnSign(s.right())
	// It comes in from the display's edge, smaller, fading in, but where
	// the strip was there all along, and where windows fly into it: it
	// enters where it lands rather than slide in, to be in place when they
	// get there.
	ex, ey, scale, fadeIn := -cardEnter*sign, float32(0), cardEnterScale, float32(0)
	switch {
	case !st.arrive.Empty():
		// It comes in where its windows were let go, at their size, about
		// the card's middle.
		r := s.rectToLocal(st.arrive)
		st.arrive = winapi.Rect{}
		ex, ey = r.X+r.W/2-(box.X+box.W/2), r.Y+r.H/2-(box.Y+box.H/2)
		scale, fadeIn = r.W/max(box.W, 1), 1
	case v.mounting || g == nil || d.landingOf(g):
		ex, ey, scale, fadeIn = 0, 0, 1, 1
	}
	tilt, _ := cardTilts(a.settings.Tilt)
	an := &cardAnims{
		x:     ui.NewAnimated(box.X+ex, cardSlide),
		y:     ui.NewAnimated(box.Y+ey, cardSlide),
		grow:  ui.NewAnimated(scale, cardSlide),
		in:    ui.NewAnimated(fadeIn, cardFade),
		shown: ui.NewAnimated(1, cardFade),
		dx:    ui.NewAnimated(0, cardBack),
		dy:    ui.NewAnimated(0, cardBack),
		gap:   ui.NewAnimated(0, catchUp),
		shake: ui.NewAnimated(0, shakeSpring),
		tilt:  ui.NewAnimated(tilt, cardTurn),
		lift:  ui.NewAnimated(1, cardLift),
		ghost: ui.NewAnimated(b2f(g != nil && g.staged), ghostFade),
		close: ui.NewAnimated(0, fadeQuick),
		label: ui.NewAnimated(0, fadeQuick),
		mark:  ui.NewAnimated(b2f(g != nil && s.marks(g)), markFade),
		merge: ui.NewAnimated(0, fadeQuick),
	}
	v.aim(an.x, s.snap(box.X), cardSlide)
	v.aim(an.y, s.snap(box.Y), cardSlide)
	v.aim(an.grow, 1, cardSlide)
	v.aim(an.in, 1, cardFade)
	st.an = an
	ui.OnCleanup(func() {
		if st.an == an {
			st.an = nil
		}
	})
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0),
		style.Width(func() float32 {
			v.laidOut()
			return s.boxes[key].W
		}),
		style.Height(func() float32 {
			v.laidOut()
			return s.boxes[key].H
		}),
		ui.LivePose(func() style.Transform {
			return style.Transform{X: an.x.Get() + an.dx.Get() + an.gap.Get() + an.shake.Get(), Y: an.y.Get() + an.dy.Get(), Scale: an.grow.Get()}
		}),
		ui.LiveOpacity(func() float32 { return an.in.Get() * an.shown.Get() }),
	).Children(func() {
		v.region(cardRegion(key), func() { s.cardBody(key, an) })
	})
	// The pointer resting where a card slides to, or from, finds it there.
	ui.Watch(func() float32 {
		return an.x.Get() + an.y.Get() + an.dx.Get() + an.dy.Get() + an.gap.Get() + an.shake.Get()
	}, func(_, _ float32) { v.repoint() })
}

// shakeCard knocks a card aside, to swing to and fro about its place along
// the strip's width, as a head shakes.
func shakeCard(an *cardAnims) {
	an.shake.Jump(shakeSize)
	an.shake.Animate(0, shakeSpring)
}

// dragCard follows card g, at box, held and moved by dx and dy, as the
// pointer moves: it moves with the pointer in the same frame, and the
// others make room as it goes.
func (s *strip) dragCard(g *set, st *cardState, an *cardAnims, box ui.Rect, dx, dy float32) {
	a, d, v := s.a, s.d, s.v
	was := st.dragging
	s.drag(g, st, dx, dy)
	if !st.dragging {
		return
	}
	if !was {
		// Lifted and turned as it goes.
		v.redrawRegion(cardRegion(g.key))
	}
	// Moved up or down the strip, the card stays in it, whatever way the
	// pointer strays across: the strip is hardly wider than the card. Once
	// it heads for the stage or another display, it follows the pointer
	// out. Either way it moves with the pointer, frame for frame: a spring
	// chasing it would trail behind as long as it moves. Only the gap the
	// strip's edge made between them, as the card leaves or comes back, a
	// spring takes up.
	sorting := a.cardDrag.sorts()
	tx, ty := st.dx, st.dy
	mode := followOut
	if sorting {
		tx, ty = s.keepIn(box, tx, ty, an.lift.Peek())
		mode = followIn
	}
	if mode != st.follow {
		st.follow = mode
		an.gap.Jump(an.dx.Peek() + an.gap.Peek() - tx)
		an.gap.Animate(0, catchUp)
	}
	an.dx.Jump(tx)
	an.dy.Jump(ty)
	ox, oy := an.dx.Peek()+an.gap.Peek(), an.dy.Peek()
	// Out of the strip, toward the stage or another display, it shows on
	// the flight layer, which reaches beyond the strip; here it leaves its
	// place empty.
	shown := float32(1)
	if a.flights != nil {
		if sorting && s.holds(box, ox, oy, an.lift.Peek()) {
			// Moved up or down the strip, the card shows here, in the same
			// frames as the cards making way for it: on the flight layer,
			// a window of its own drawn at its own times, it would lag
			// behind them and the pointer.
			if st.poses != nil {
				st.poses = nil
				a.flights.endDrag(d, 0)
			}
		} else if st.poses = s.dragPoses(g, box, ox, oy, an.lift.Peek(), an.tilt.Peek()); len(st.poses) > 0 {
			shown = 0
		}
	}
	if an.shown.Peek() != shown {
		an.shown.Jump(shown)
	}
	v.relayoutSoon()
}

// cardBody draws the card of the set of key, which an moves, and handles
// its input: drawn anew as the strip is, and as the pointer comes on it,
// leaves it, presses it or drags it.
func (s *strip) cardBody(key string, an *cardAnims) {
	a, d, v := s.a, s.d, s.v
	g := d.setByKey(key)
	if g == nil {
		return
	}
	box := s.boxes[key]
	part := func(p string) cardPart { return cardPart{key, p} }
	tk := part("")
	now := v.now
	st := d.card(key)
	// A card that windows are flying into shows nothing until they land.
	landing := d.landingOf(g)
	right := s.right()
	sign := turnSign(right)
	// The stage's own card, in a strip that lists every stage, is a ghost
	// holding the stage's slot: nothing comes of a click on it, but for a
	// while after the click on it that brought the stage, when the next
	// takes the user back where they came from (backTo), as a look at
	// another app is two clicks with the pointer left where it was.
	var back *set
	if g.staged {
		if back = a.backTo(d, now); back != nil {
			// A drawing when the time is up, for the cursor to follow with
			// the pointer resting where it clicked.
			v.after(d.pickedAt.Add(a.backWithin()).Sub(now))
		}
	}
	cursor := style.CursorPointer
	if g.staged && back == nil {
		cursor = style.CursorDefault
	}
	// A card dragged goes where it is let go (carddrag.go): back, up or
	// down the strip, onto the stage or into another display's strip. Held
	// tells whether the button is down on it, wherever the pointer is.
	held := v.held(tk)
	click := func(mods ui.Modifiers) {
		if st.moved {
			return
		}
		debugf("card %q clicked", g.title())
		// Whether it goes back is asked again as it is clicked: the time or
		// the setting may have run out since the drawing that made this.
		var back *set
		if g.staged {
			back = a.backTo(d, v.c.Now())
		}
		switch {
		case back != nil:
			debugf("card %q clicked again: back to %q", g.title(), back.title())
			a.request(actPick, d, back)
		case g.staged:
			// Nothing to switch to, and a click that does nothing looks like
			// one that was missed: the card shakes its head, as the login
			// box of macOS does for a wrong password.
			shakeCard(an)
			st.shook = v.c.Now()
		case mods&ui.Shift != 0 && !d.model.Empty():
			// Shift-click adds the card to the stage, as on macOS.
			a.request(actJoin, d, g)
		default:
			a.request(actPick, d, g)
		}
		v.redrawRegion(cardRegion(key))
	}
	if !held {
		st.moved = false
	}

	// The windows that just left the stage most often land right under the
	// pointer, which clicked the card they take the place of. Lifted as they
	// land, the card would grow under the flight still over it, and jump out
	// from behind it as that goes. It takes clicks all the same.
	if landing {
		st.quiet, st.quietAt = true, v.at
	} else if st.quiet && !a.busy() && strayed(v.at, st.quietAt, stirred) {
		st.quiet = false
	}

	// A card being landed in holds still for its flights, but takes clicks:
	// one turns them back. While a card is dragged, the others take no
	// notice of the pointer passing over them as they make room: they
	// would lift, and capture their windows at full size for a switch that
	// will not come, holding the main thread up mid-drag.
	// The button that closes the card is the card's too.
	on := v.hovered(tk) || v.hovered(part("close"))
	// Files dragged onto it from another app light it up as the pointer
	// does, which they keep from it (filedrag.go).
	files := s.files.card == key && !g.staged
	hovered := (st.dragging || (on && !st.quiet || files) && a.cardDrag == nil) && !landing
	// The pointer coming onto the stage's card shakes it too, as a click
	// does: it has nothing to bring, and it says so before the click that
	// would ask. The shake moves the card from under the pointer and back, so
	// that it comes on it again: not within shakeGap of the last, or it would
	// shake on forever at the card's edge.
	over := hovered && !st.dragging
	if g.staged && back == nil && over && !st.over && now.Sub(st.shook) > shakeGap {
		v.soon(func() { shakeCard(an) })
		st.shook = now
	}
	st.over = over
	// No switch follows a click on the stage's own card, so the pointer over
	// it does not lift it, nor takes the pictures of its windows,
	// which the user is in; held and moved, it is a card like the others.
	live := hovered && (!g.staged || st.dragging)
	if (on || files) && !st.dragging && a.cardDrag == nil && !landing && !g.staged && !(st.quiet && a.busy()) {
		// A switch may follow, the card lifted or quiet: take the pictures
		// its flights need now, at the size the card cannot show.
		a.media.preview(g.windows)
	}
	// The pointer over a card does not turn it, as on macOS: it only grows.
	tilt, dragTilt := cardTilts(a.settings.Tilt)
	if live && st.dragging {
		tilt = dragTilt
	}
	v.aim(an.tilt, tilt, cardTurn)
	lift := float32(1)
	target := a.cardDrag.into(d)
	merging, into := target != "" && st.dragging, target == key
	switch {
	case held && !st.moved && !g.staged:
		lift = 0.96
	case merging:
		lift = mergeLift
	case into:
		lift = mergedLift
	case st.dragging:
		lift = 1.08
	case live:
		lift = cardHoverLift
	}
	v.aim(an.lift, lift, cardLift)
	if !st.dragging {
		st.follow = followNone
		v.aim(an.dx, 0, cardBack)
		v.aim(an.dy, 0, cardBack)
		v.aim(an.gap, 0, catchUp)
	}
	// Let go in another display's strip, it shows nothing on its way
	// there, rather than slide back first; dragged out of this one, it
	// shows on the flight layer (dragCard).
	if s.leaving(g) {
		v.jumpTo(an.dx, 0)
		v.jumpTo(an.dy, 0)
		v.jumpTo(an.shown, 0)
	} else if !st.dragging {
		v.jumpTo(an.shown, 1)
	}
	// Settled is read only while it returns: the card draws again as it
	// is back. Drawn as it was let go, the card is held no more.
	if st.returning && an.dx.Settled() && an.dy.Settled() {
		st.returning = false
	}

	// Where it takes the pointer: where it shows, as it slides and follows
	// a drag.
	t := v.target(tk, ui.Rect{})
	t.place = func() ui.Rect {
		x, y := an.offset()
		return ui.Rect{X: an.x.Peek() + x, Y: an.y.Peek() + y, W: box.W, H: box.H}
	}
	// eye is how far below the card's top the eye is that sees it turned.
	eye := func() float32 { return s.eye() - an.y.Peek() - an.dy.Peek() }
	// Turned, the card slants toward the middle of the display, off its
	// place by more than the gap to the next one near the display's ends.
	t.flat = func(p ui.Point) ui.Point {
		at := t.place()
		p.Y = at.Y + flatHeight(p.X-at.X, p.Y-at.Y, at.W, eye(), an.tilt.Peek(), s.sight(), right)
		return p
	}
	t.cursor = cursor
	t.slot = true
	t.click = click
	t.move = func() {
		if st.quiet && !a.busy() && strayed(v.at, st.quietAt, stirred) {
			v.redrawRegion(cardRegion(key))
		}
	}
	t.menu = func(m *ui.Menu) { s.cardMenu(m, g) }
	t.drag = func(dx, dy float32) { s.dragCard(g, st, an, box, dx, dy) }
	t.release = func(canceled bool) {
		if st.dragging || st.dx != 0 || st.dy != 0 {
			s.letGo(g, st, box, canceled)
			aimAt(an.dx, 0, cardBack)
			aimAt(an.dy, 0, cardBack)
			aimAt(an.gap, 0, catchUp)
			v.relayoutSoon()
		}
		v.redrawRegion(cardRegion(key))
	}

	// The card scales and turns about its outer edge, the one by the
	// display's edge.
	local := ui.Rect{W: box.W, H: box.H}
	stack := g.stack(local, right)
	originX := (1 - sign) / 2
	origin := style.Transform{OriginX: style.Frac(originX), OriginY: style.Frac(0.5)}
	lifted := func() style.Attr {
		return ui.LivePose(func() style.Transform {
			p := origin
			p.Scale = an.lift.Get()
			return p
		})
	}
	// The stage's own card fades to a ghost as its apps come on the stage,
	// and back as they leave it; the icons, which tell the app, stay more
	// plainly there than its windows.
	v.aim(an.ghost, b2f(g.staged), ghostFade)
	ghosted := g.staged || an.ghost.Peek() > 0
	fade, grayK := 1-float32(a.settings.StagedOpacity), float32(a.settings.StagedGray)
	// The flight covers the card as it lands, so the card shows at once
	// underneath; fading it in once the flight is gone would blink. The
	// icons come in on the flight layer, above the flights.
	shown := 1 - b2f(landing)
	// The windows fade as one picture: an element's opacity is that of
	// each shape it draws, so the stacked windows of a ghost would show
	// through each other. A cached layer is drawn as one image, at the
	// opacity of what holds it.
	ui.Box().Style(posRect(local), ui.LiveOpacity(func() float32 { return shown * (1 - an.ghost.Get()*fade) })).Children(func() {
		windows := ui.Box().Style(posRect(local), ui.LivePose(func() style.Transform {
			p := origin
			p.Scale, p.RotateY, p.Perspective = an.lift.Get(), an.tilt.Get()*sign, s.sight()
			p.SkewY = lean(s.eye()-an.y.Get()-an.dy.Get()-box.H/2, p.RotateY, p.Perspective)
			return p
		}))
		if ghosted {
			windows.Cache()
		}
		windows.Children(func() {
			s.previousMark(g, stack, an)
			s.mergeMark(stack, an, into)
			var gray func() float32
			if ghosted && grayK > 0 {
				gray = func() float32 { return an.ghost.Get() * grayK }
			}
			for i := len(stack) - 1; i >= 0; i-- {
				s.windowStill(g, i, stack[i], gray)
			}
			// While the pointer is on the card, a button on the top right
			// corner of its front window, half out of it, closes the card's
			// windows, every one of a set of several, as its menu's last
			// item does: out there, it hides little of the window. It is
			// drawn with the windows, so it turns and lifts as they do.
			closing := live && !st.dragging && !files
			v.aim(an.close, b2f(closing), fadeQuick)
			if !closing && an.close.Peek() == 0 {
				return
			}
			f := stack[0]
			label := a.tr().CloseWindow
			if len(g.windows) > 1 {
				label = a.tr().CloseWindows
			}
			half := float32(cardCloseSize) / 2
			// Where it shows, turned and lifted with the windows; it takes
			// the pointer only while it comes, not as it goes.
			var place func() ui.Rect
			if closing {
				place = func() ui.Rect {
					lift, tilt := an.lift.Peek(), an.tilt.Peek()
					cx, cy := f.X+f.W, f.Y
					ow := originX * box.W
					cx, cy = ow+(cx-ow)*lift, box.H/2+(cy-box.H/2)*lift
					cx, cy = turnedPoint(cx, cy, box.W, eye(), tilt, s.sight(), right)
					at := t.place()
					return ui.Rect{X: at.X + cx - half, Y: at.Y + cy - half, W: cardCloseSize, H: cardCloseSize}
				}
			}
			closeButton(v, part("close"), place, cardCloseSize, cardCloseRest, label, func() { a.request(actClose, d, g) },
				style.Of(pos(f.X+f.W-half, f.Y-half, cardCloseSize, cardCloseSize),
					style.Shadow(style.BoxShadow{Y: 1, Blur: 4, Color: style.RGBA(0, 0, 0, 0.3)}), ui.LiveOpacity(an.close)))
		})
	})
	// The icons of a set's apps overlap a little, the first on top.
	row := iconRow(stack[0], local, len(g.apps), float32(a.settings.IconScale), right)
	ir := row[len(row)-1]
	// The stage's card wears a green check, which is what makes the ghost
	// read as the one that is open, and is not faded with its windows. It
	// sits where the card's corner shows once the card is turned
	// (turnedPoint), and lifts with the card. A disc turned as far as the
	// card is squeezes to an oval that looks nothing like a button, and
	// one that lies flat beside a card at an angle looks pasted on: it
	// turns about itself by a share of the card's turn (badgeTurn), which
	// is not what the geometry says, and looks right. It pops in as the
	// ghost comes.
	if ghosted {
		ui.Box().Style(posRect(local), lifted(), ui.LiveOpacity(func() float32 { return shown * an.ghost.Get() })).Children(func() {
			b := badgeRect(stack, local, float32(a.settings.IconScale), right, ui.Rect{X: -box.X, W: d.viewW})
			cx, cy := b.X+b.W/2, b.Y+b.H/2
			stageBadge(b, func() style.Transform {
				tilt := an.tilt.Get()
				x, y := turnedPoint(cx, cy, box.W, s.eye()-an.y.Get()-an.dy.Get(), tilt, s.sight(), right)
				return style.Transform{X: x - cx, Y: y - cy, Scale: 0.5 + 0.5*an.ghost.Get(), RotateY: badgeTurn * tilt * sign, Perspective: badgePerspective}
			})
		})
	}
	// The overlay spans the card, above the windows.
	iconOp := 1 - b2f(landing)
	ui.Box().Style(posRect(local), lifted(), ui.LiveOpacity(func() float32 { return iconOp * (1 - an.ghost.Get()*fade/2) })).Children(func() {
		for i := len(row) - 1; i >= 0; i-- {
			if icon := a.media.cachedIcon(g.apps[i].front()); icon != nil {
				ui.Image(icon).Style(posRect(row[i]))
			}
		}
		// The name follows the icons toward the stage. Not there, it is not
		// made: a text made anew is shaped anew.
		shows := hovered && !st.dragging
		v.aim(an.label, b2f(shows), fadeQuick)
		if !shows && an.label.Peek() == 0 {
			return
		}
		side := style.Of(style.Left(ir.X+ir.W+4), style.MaxWidth(max(box.W-ir.X-ir.W, 60)))
		if right {
			side = style.Of(style.Right(box.W-ir.X+4), style.MaxWidth(max(ir.X, 60)))
		}
		ui.Text(g.title()).Style(style.Position(style.Absolute), style.Top(ir.Y+ir.H-24), side,
			style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(white), style.MaxLines(1),
			style.Background(pillColor), style.Padding(3, 9), style.Radius(11), ui.LiveOpacity(an.label))
	})
}

// cardMenu fills the context menu of the card of set g.
func (s *strip) cardMenu(m *ui.Menu, g *set) {
	a, d := s.a, s.d
	tr := a.tr()
	if !g.staged {
		m.Item(tr.PickStage).OnClick(func() { a.request(actPick, d, g) })
		if !d.model.Empty() {
			m.Item(tr.JoinStage).OnClick(func() { a.request(actJoin, d, g) })
		}
	}
	if len(g.apps) > 1 {
		m.Item(tr.SplitSet).OnClick(func() { a.request(actSplit, d, g) })
	}
	if !g.staged || len(g.apps) > 1 {
		m.Separator()
	}
	// With every window on a card of its own, an app whose windows
	// belong together is told so here, where its cards are.
	if a.settings.SplitWindows {
		keep := func(m *ui.Menu, label string, app *group) {
			if exe := app.front().Exe; exe != "" {
				m.Item(label).Checked(a.settings.KeptTogether(exe)).OnClick(func() {
					a.request(actKeepTogether, d, newSet([]*group{app}))
				})
			}
		}
		var apps []*group
		for _, app := range g.apps {
			if exe := app.front().Exe; exe != "" && !slices.ContainsFunc(apps, func(o *group) bool { return strings.EqualFold(o.front().Exe, exe) }) {
				apps = append(apps, app)
			}
		}
		if len(apps) == 1 {
			keep(m, tr.KeepTogetherLabel, apps[0])
		} else if len(apps) > 1 {
			m.Submenu(tr.KeepTogetherLabel, func(m *ui.Menu) {
				for _, app := range apps {
					keep(m, app.name, app)
				}
			})
		}
		if len(apps) > 0 {
			m.Separator()
		}
	}
	label := tr.CloseWindow
	if len(g.windows) > 1 {
		label = tr.CloseWindows
	}
	m.Item(label).OnClick(func() { a.request(actClose, d, g) })
}

// The button that closes a card's windows: grey and see-through, so that
// it shows over a window of any color without hiding much of it.
const cardCloseSize = 20

var cardCloseRest = style.RGBA(60, 60, 66, 0.6)

// previousStage returns the first app of the set the stage last left, as
// its card is marked (settings.MarkPrevious), or "" for none. Any way off
// the stage counts, a click on a card, Alt+Tab, the taskbar, the wallpaper or
// a minimize: whichever way the user went off on a detour, the mark shows
// the way back.
func (s *strip) previousStage() string {
	if !s.a.settings.MarkPrevious {
		return ""
	}
	if prev := s.d.model.LastLeft(); len(prev) > 0 {
		return prev[0]
	}
	return ""
}

// previousMark draws a dashed outline around a card's windows if its set
// is the stage last left, fading in and out as the mark moves to another
// card. It is drawn with the windows, so it turns and lifts as they do,
// and shows no sooner than they land.
func (s *strip) previousMark(g *set, stack []ui.Rect, an *cardAnims) {
	marked := s.marks(g)
	s.v.aim(an.mark, b2f(marked), markFade)
	if !marked && an.mark.Peek() == 0 {
		return
	}
	r, radius := markRect(stack)
	ui.Box().Style(posRect(r), style.Radius(radius), style.BorderWidth(markWidth), style.BorderColor(s.outline(markColor)),
		style.BorderStyle(style.Dashed), ui.LiveOpacity(an.mark))
}

// mergeMark outlines a card's windows while another is about to go into it.
func (s *strip) mergeMark(stack []ui.Rect, an *cardAnims, on bool) {
	s.v.aim(an.merge, b2f(on), fadeQuick)
	if !on && an.merge.Peek() == 0 {
		return
	}
	r, radius := markRect(stack)
	ui.Box().Style(posRect(r), style.Radius(radius), style.Background(mergeFill), style.BorderWidth(markWidth), style.BorderColor(s.outline(markColor)),
		ui.LiveOpacity(an.merge))
}

// marks reports whether the card of set g is marked as the stage last
// left.
func (s *strip) marks(g *set) bool {
	return s.previous != "" && slices.ContainsFunc(g.apps, func(app *group) bool { return app.app == s.previous })
}

// outline is the color of a thin line drawn on the strip: the accent the
// panel and the corner take, or fallback when the user turned the accent off.
func (s *strip) outline(fallback style.Color) style.Color {
	accent, on := s.a.accent()
	if !on {
		return fallback
	}
	// A saturated accent such as purple or blue is dark to the eye on the
	// strip's black, so a thin line of it nearly vanishes: lighten it.
	return accent.Mix(style.RGB(255, 255, 255), markLighten)
}

var (
	// markColor is the dashed outline of the stage last left when the user
	// has turned the accent off: white, as the cards' labels are. Otherwise
	// the outline takes the accent, like the panel and the corner do.
	markColor = style.RGBA(255, 255, 255, 0.85)
	// markWidth is the outline's width; MyGo sizes a dash at about three
	// times it, so a thicker line also has longer dashes.
	markWidth = float32(2)
	// markLighten is how far the accent is mixed toward white for the outline.
	markLighten = float32(0.4)
	markFade    = fadeOver(240 * time.Millisecond)
	// mergeFill fills the outline of a card another is about to go into.
	mergeFill = style.RGBA(255, 255, 255, 0.18)
)

// motion says what moves in the strip, for the debug log.
func (s *strip) motion() string {
	c := s.a.cardDrag
	switch {
	case s.dragging:
		return "card dragged"
	case c != nil && c.done && c.to == s.d:
		return "card let go"
	case c != nil && c.to == s.d:
		return "card dragged in"
	case s.d.inOverview:
		return "overview"
	case s.a.busy():
		return s.a.hold.String()
	}
	return "cards"
}

// dragPoses puts the stills of a dragged card's windows on the flight
// layer where the card shows, offset by the drag, and returns where.
func (s *strip) dragPoses(g *set, box ui.Rect, ox, oy, lift, tilt float32) map[winapi.HWND]pose {
	right := s.right()
	card := ui.Rect{X: box.X + ox, Y: box.Y + oy, W: box.W, H: box.H}
	stack := g.stack(card, right)
	poses := map[winapi.HWND]pose{}
	var list []flight
	for i := len(stack) - 1; i >= 0; i-- {
		w := g.windows[i]
		st := s.a.media.still(w.HWND)
		if st == nil {
			continue
		}
		x, y, pw, ph := s.toScreen(s.seated(card, stack[i], lift, tilt))
		p := pose{x: x, y: y, w: pw, h: ph, tilt: tilt * turnSign(right)}
		poses[w.HWND] = p
		// Held however long, it stays as sharp.
		st.used = time.Now()
		list = append(list, flight{still: st.fly, from: p})
	}
	if len(list) > 0 {
		s.a.flights.dragged(s.d, list)
	}
	return poses
}

// seated is where the flight layer has a window at r of a card, lifted and
// turned by tilt, for it to show as in the card.
func (s *strip) seated(card, r ui.Rect, lift, tilt float32) ui.Rect {
	right, axis := s.right(), card.X
	if right {
		axis += card.W
	}
	return seated(lifted(card, r, lift, right), axis, s.eye(), tilt, s.sight(), right)
}

// frostedLook is the look of a window that has no still yet, as its card
// and the overview both show it: a frosted pane its app's icon sits on.
var frostedLook = style.Of(style.Background(style.RGBA(250, 250, 252, 0.2)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, 0.3)))

// windowStill draws the i-th window of a card: its still, or while it has
// none, a frosted pane with its app's icon. Gray, from 0 to 1, is how far
// the still goes gray: the built-in grayscale is all or nothing, so a gray
// copy of it is drawn over it, that much opaque; nil for none.
func (s *strip) windowStill(g *set, i int, r ui.Rect, gray func() float32) {
	w := g.windows[i]
	// The shadow and corners are those of the flight landing in it
	// (cardShade, stillRadius), so that nothing jumps as it hands over.
	radius, sh := stillRadius(r.H), cardShade(r.H)
	if st := s.a.media.still(w.HWND); st != nil {
		ui.Image(st.card).Fit(ui.FillBox).Style(posRect(r), style.Radius(radius), sh.shadow())
		if gray != nil {
			ui.Image(st.card).Fit(ui.FillBox).Grayscale(true).Style(posRect(r), style.Radius(radius), ui.LiveOpacity(gray))
		}
		return
	}
	ui.Column().Style(posRect(r), style.Radius(radius), frostedLook, sh.shadow(),
		style.Align(style.Center), style.Justify(style.Center), style.Gap(4), style.Padding(6)).Children(func() {
		if icon := s.a.media.cachedIcon(w); icon != nil && i < len(g.apps) {
			sz := min(r.H*0.38, 48)
			ui.Image(icon).Style(style.Width(sz), style.Height(sz), style.Opacity(0.85))
		}
		if i < len(g.apps) && r.H > 60 {
			ui.Text(w.Title).Style(style.FontSize(10), style.TextColor(style.RGBA(255, 255, 255, 0.8)), style.MaxLines(1), style.TextAlign(style.Center))
		}
	})
}
