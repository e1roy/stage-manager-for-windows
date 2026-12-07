package app

import (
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
	// ox is how far across the card showed moved in the last frame, and
	// follow how it followed the pointer then: not at all, kept in the
	// strip, or out of it.
	ox     float32
	follow follow
	// tilt and lift are how the card's windows showed in the last frame,
	// for windows flying out of it to start from.
	tilt, lift float32
	// arrive is where, on the screen, a card dragged in from another
	// display's strip was let go, for it to settle into its slot from
	// there rather than come in from the edge.
	arrive winapi.Rect
	// over is whether the pointer was on the card in the last frame, and
	// shook when the stage's card was last shaken (shakeGap).
	over  bool
	shook time.Time
}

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
var catchUp = ui.Animation{Spring: ui.SpringOptions{Duration: 200 * time.Millisecond, Velocity: 1e-6}}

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

// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
var (
	white     = style.RGB(255, 255, 255)
	pillColor = style.RGBA(18, 18, 22, 0.72)
	// Cards slide to their places and come in from the display's edge,
	// here the left one. They leave at once: a card that goes is either flying to the stage, where its
	// flight takes over, or an app that closed.
	cardMotion = ui.ElementTransition{
		Animation: &ui.Snappy,
		Enter:     &ui.Motion{X: -36, Scale: 0.86},
	}
	fadeQuick = ui.Animation{Duration: 160 * time.Millisecond}
	// ghostFade is how long the card of the apps on the stage takes to become
	// a ghost, or back to a card: as long as the windows take to leave it.
	ghostFade = ui.Animation{Duration: 320 * time.Millisecond}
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
	shakeSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 140 * time.Millisecond, Bounce: 0.8}}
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

// stageBadge draws the badge of the card of the stage in r, grown to its size
// by pop, from 0 to 1, and turned about its own middle by turn degrees. It
// turns itself, rather than ride in the layer of the card's windows and be
// turned back there: MyGo does not undo a turn inside a turned layer, it only
// squeezes by another. It is built of what MyGo has, which is linear
// gradients, inset shadows and the shadow below: a disc that goes from light
// at its upper left to green at its lower right, a light rim inside its top
// edge and a faint dark one inside its bottom, the gloss of a pill of white
// fading downward across its top half, and the check, white, over a copy of
// itself in green a little below, which makes it stand off the disc.
func stageBadge(r ui.Rect, pop, turn float32) {
	d := r.W
	// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(d / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(max(d*0.03, 0.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Shadow(d * 0.08) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .InsetShadow(d * 0.05) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.InsetShadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .InsetShadow(-d * 0.07) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.InsetShadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): 3D transforms are attributes in 1.0 (s.Perspective)
	// TODO(mygo 1.0): 3D transforms are attributes in 1.0 (s.RotateY), with s.Perspective
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	disc := ui.Box().Key("badge").Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Radius(d/2), ui.GradientFill(ui.LinearGradient{Angle: 155, Stops: []ui.GradientStop{{Color: badgeLight, At: 0}, {Color: badgeMid, At: 0.45}, {Color: badgeDeep, At: 1}}}), style.BorderWidth(max(d*0.03, 0.5)), style.BorderColor(badgeEdge), style.Shadow(style.BoxShadow{X: 0, Y: d * 0.08, Blur: d * 0.22, Spread: 0, Color: badgeCast}, style.BoxShadow{X: 0, Y: d * 0.05, Blur: d * 0.07, Spread: 0, Color: style.RGBA(255, 255, 255, 0.5), Inset: true}, style.BoxShadow{X: 0, Y: -d * 0.07, Blur: d * 0.12, Spread: 0, Color: style.RGBA(20, 140, 60, 0.22), Inset: true})).Size(d, d).Scale(pop, pop).RotateY(turn).Perspective(badgePerspective).
		PassThrough(true)
	disc.Children(func() {
		// TODO(mygo 1.0): .Left(d * 0.13) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Top(d * 0.05) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(d * 0.22) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Key("gloss").Style(style.Position(style.Absolute), style.Left(d*0.13), style.Top(d*0.05), style.Radius(d*0.22), ui.GradientFill(ui.LinearGradient{From: badgeGloss, To: style.RGBA(255, 255, 255, 0), Angle: 180})).Size(d*0.74, d*0.44).
			PassThrough(true)
		// The check sits a little above the middle, where the eye puts it on a
		// lit disc, and its copy a little below it.
		mark := d * 0.6
		x, y := (d-mark)/2, (d-mark)/2+d*0.02
		// TODO(mygo 1.0): .Left(x) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Top(y + d*0.05) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .FontSize(mark) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(checkIcon).Key("emboss").Style(style.Position(style.Absolute), style.Left(x), style.Top(y+d*0.05), style.FontSize(mark), style.TextColor(badgeEmboss)).PassThrough(true)
		// TODO(mygo 1.0): .Left(x) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Top(y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .FontSize(mark) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(checkIcon).Key("check").Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.FontSize(mark), style.TextColor(badgeCheck)).PassThrough(true)
	})
}

// view draws a strip: the cards of the apps off the stage, over nothing.
func (s *strip) view() {
	c := ui.Current()
	a, d := s.a, s.d
	c.Root().Style(style.Background(style.Transparent))
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, h := c.Size()
	d.viewW, d.viewH = w, h
	if debugOn {
		t0 := time.Now()
		s.frames.frame(c.Now(), s.motion())
		s.frames.burst("strip " + d.mon.Device)
		defer func() { s.frames.built(time.Since(t0)) }()
	}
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

	root := ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0)).Size(w, h)
	out := float32(0)
	if !s.shown {
		// A floating strip slides out over its display's edge.
		out = -(w + 32) * turnSign(right)
	}
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	x := root.AnimateTo("reveal", out, ui.Snappy)
	// Past where it goes, a strip sliding out is out of sight: it stops
	// there rather than bounce back out of sight for a second more, and
	// its window hides once a frame finds it stopped (strip.poll). The
	// frame that stops it has already asked for the next.
	stopped := false
	if !s.shown && x != out && x*out >= out*out {
		// TODO(mygo 1.0): animations keyed on an element are gone: Jump, Velocity and Settled are methods of the *ui.Animated made once (see docs/ui/migration.md#animation)
		x, stopped = root.Jump("reveal", out), true
	}
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	root.Translate(x, 0)
	s.away = !s.shown && !stopped && root.Settled("reveal")
	// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
	root.HandleInput(func(ev ui.InputEvent) bool {
		// TODO(mygo 1.0): this ui.InputKind is gone: use OnPointer (ui.PointerEvent), OnPointerMove, OnKey (ui.KeyEvent), OnScroll, OnPinch and OnTouch
		if ev.Kind != ui.InputScroll {
			return false
		}
		d.scroll = min(max(d.scroll+ev.DY, 0), d.layout.maxScroll(d.viewH))
		return true
	})
	hits := s.hits[:0]
	footer, list := ui.Rect{}, ui.Rect{}
	s.previous = s.previousStage()
	root.Children(func() {
		if n == 0 && a.ready {
			emptyHint(a.tr(), w, h)
		}
		for _, i := range order {
			if b := s.card(d.sets[i], shown.cards[slots[i]]); b.W > 0 {
				hits = append(hits, b)
			}
		}
		if a.ready && !d.inOverview {
			footer = s.footer(w, h)
		} else {
			s.footState(false, false)
		}
		// Over the cards, should they scroll up to it. DWM draws the
		// pictures over the window, so they slide with it by hand.
		list = s.lineupView(line, staged, x)
	})
	s.hits, s.footerHit, s.lineupHit = hits, footer, list
}

// footer draws the panel at the bottom of the strip that opens the
// overview. It comes in as the pointer nears it (strip.approach), or for a
// moment as the settings size it, so the strip looks as it does on macOS
// until it is wanted. It returns where it takes the pointer, for hit
// testing. Joined to the corner button below it, it draws the top of the
// one button the two make.
func (s *strip) footer(w, h float32) ui.Rect {
	c := ui.Current()
	a, d := s.a, s.d
	p := a.panel()
	joined := s.joined
	band := footerBand(w, h, p, s.right())
	r := footerButton(w, h, p, s.right())
	if joined {
		band, r = jointBand(w, h, p), jointButton(w, h, p)
	}
	// TODO(mygo 1.0): .Left(band.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(band.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	el := ui.Box().Key("overview").Style(style.Position(style.Absolute), style.Left(band.X), style.Top(band.Y), style.Cursor(style.CursorPointer)).Size(band.W, band.H)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	hovered, pressed := el.Hovered(), el.Pressed()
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
	// TODO(mygo 1.0): this handler changes d.flashAt, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	el.OnClick(func() {
		debugf("overview panel clicked on %s", d.mon.Device)
		a.requestOverview(d)
		d.flashAt = now
		if hint := s.joint(); hint != nil {
			hint.redraw()
		}
	})
	flash := d.flash(now)
	if flash > 0 {
		// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
		c.AnimationFrame()
	}
	near := s.near
	if hovered || pressed || peek {
		near = 1
	}
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	op := max(el.AnimateTo("shown", near, fadeQuick), flash)
	// The glass is taken as the panel comes in, while nothing of it
	// shows yet to be taken with what is behind it.
	if near > 0 && !s.frosted {
		s.frosted = true
		s.frost(s.buttonScreen(r))
	} else if near == 0 && op == 0 {
		s.frosted = false
	}
	hot := el.AnimateTo("hot", b2f(hovered), fadeQuick)
	down := el.AnimateTo("down", b2f(pressed), panelPress)
	press := el.AnimateTo("press", 1-0.08*b2f(pressed), ui.Snappy)
	lit := max(down, flash)
	accent, outlined := a.accent()
	// Under the pointer the border takes the accent, as the corner
	// button's does; otherwise the panel keeps the faint edge it rests
	// with.
	edge := panelEdge(hot, lit, accent, outlined)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if joined {
		s.jointFooter(el, band, r, op, hot, lit, accent, edge)
	} else {
		// It grows into place as it comes in.
		scale := (0.9 + 0.1*op) * press * (1 + 0.04*flash)
		bg := panelFill(float32(a.settings.PanelOpacity), hot).Mix(accent, lit)
		// Its corners round as a window's do on Windows 11, less on a
		// thin panel.
		radius := min(8, r.H/4)
		el.Children(func() {
			if b := s.glass.bmp; b != nil {
				// TODO(mygo 1.0): .Left(r.X - band.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Top(r.Y - band.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Opacity(op) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
				ui.Image(b).Fit(ui.FillBox).Style(style.Position(style.Absolute), style.Left(r.X-band.X), style.Top(r.Y-band.Y), style.Radius(radius), style.Opacity(op)).Size(r.W, r.H).
					Scale(scale, scale)
			}
			// TODO(mygo 1.0): .Left(r.X - band.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Top(r.Y - band.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(edge) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Opacity(op) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			pane := ui.Row().Style(style.Position(style.Absolute), style.Left(r.X-band.X), style.Top(r.Y-band.Y), style.Align(style.Center), style.Justify(style.Center), style.Radius(radius), style.Background(bg), style.BorderWidth(1), style.BorderColor(edge), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: style.RGBA(0, 0, 0, 0.28)}), style.Opacity(op)).Size(r.W, r.H).
				Scale(scale, scale)
			pane.Children(func() {
				if g := min(16, r.H*0.42, r.W*0.6); g >= 8 {
					overviewGlyph(g, white)
				}
			})
		})
	}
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
func (s *strip) jointFooter(el ui.Element, band, r ui.Rect, op, hot, lit float32, accent, edge style.Color) {
	bg := panelFill(float32(s.a.settings.PanelOpacity), hot).Mix(accent, lit)
	below := s.cornerHeight()
	g, gh, y := jointGlyphBox(r.H, below, r.W)
	x0, y0 := r.X-band.X, r.Y-band.Y
	el.Children(func() {
		// The glass is the whole button's: the panel shows its top.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if b := s.glass.bmp; b != nil {
			// TODO(mygo 1.0): .Left(x0) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Top(y0) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Position(style.Absolute), style.Left(x0), style.Top(y0), style.Overflow(style.Clip), style.Opacity(op), style.Radius(jointRadius, jointRadius, 0, 0)).Size(r.W, r.H).Children(func() {
				ui.Image(b).Fit(ui.FillBox).Style(style.Position(style.Absolute), style.Left(0), style.Top(0)).Size(r.W, r.H+below)
			})
		}
		// TODO(mygo 1.0): .Left(x0) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Top(y0) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(bg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Position(style.Absolute), style.Left(x0), style.Top(y0), style.Background(bg), style.BorderColor(edge), style.Opacity(op), style.BorderWidth(1, 1, 0, 1), style.Radius(jointRadius, jointRadius, 0, 0)).Size(r.W, r.H)

		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if y+gh <= r.H && g >= 8 {
			// TODO(mygo 1.0): .Left(r.X - band.X + (r.W-g)/2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Top(r.Y - band.Y + y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Position(style.Absolute), style.Left(r.X-band.X+(r.W-g)/2), style.Top(r.Y-band.Y+y), style.Opacity(op)).Children(func() {
				overviewGlyph(g, white)
			})
		}
	})
}

var (
	// The press shows at once; the flash of a click fades as the overview
	// opens.
	panelPress = ui.Animation{Duration: 70 * time.Millisecond}
	panelFlash = ui.Animation{Duration: 420 * time.Millisecond}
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
// settings size it, though the pointer is not there.
const panelPeek = 1500 * time.Millisecond

// showPanel shows the overview's panel on every strip for a moment, as the
// settings size it, and puts it away after.
func (a *App) showPanel() {
	a.panelUntil = time.Now().Add(panelPeek)
	a.redraw()
	after(panelPeek+20*time.Millisecond, a.redraw)
}

// overviewGlyph draws the mark of the overview: four windows side by side.
func overviewGlyph(size float32, color style.Color) {
	h, g := size*glyphAspect, size*0.14
	cw, ch := (size-g)/2, (h-g)/2
	ui.Box().Size(size, h).Children(func() {
		for i := 0; i < 4; i++ {
			x, y := float32(i%2)*(cw+g), float32(i/2)*(ch+g)
			// TODO(mygo 1.0): .Left(x) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Top(y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Key(i).Style(style.Position(style.Absolute), style.Left(x), style.Top(y), style.Radius(1.6), style.Background(color)).Size(cw, ch)
		}
	})
}

func emptyHint(tr *i18n.Strings, w, h float32) {
	ui.Column().Style(style.Position(style.Absolute), style.Left(0), style.Top(h/2-30), style.Align(style.Center), style.Justify(style.Center), style.Gap(4)).Size(w, 60).Children(func() {
		ui.Text(tr.EmptyStrip).Style(style.FontSize(13), style.TextColor(style.RGBA(255, 255, 255, 0.78)), style.FontWeight(style.Bold))
		ui.Text(tr.EmptyStripHint).Style(style.FontSize(11), style.TextColor(style.RGBA(255, 255, 255, 0.55)))
	})
}

// card draws the card of a set of apps and handles its input. It returns
// where the card showed, in DIPs of the window, for hit testing.
func (s *strip) card(g *set, box ui.Rect) ui.Rect {
	c := ui.Current()
	a, d := s.a, s.d
	st := d.card(g.key)
	// A card that windows are flying into shows nothing until they land.
	// It enters where it lands rather than sliding in, so that it is in
	// place when they get there.
	landing := d.landingOf(g)
	right := s.right()
	sign := turnSign(right)
	motion := cardMotion
	if !st.arrive.Empty() {
		// It comes in where its windows were let go, at their size.
		// Enter motions move and scale about the card's middle.
		r := s.rectToLocal(st.arrive)
		st.arrive = winapi.Rect{}
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		motion.Enter = &ui.Motion{
			X: r.X + r.W/2 - (box.X + box.W/2), Y: r.Y + r.H/2 - (box.Y + box.H/2),
			Opacity: 1, Scale: r.W / box.W,
		}
	} else if landing {
		motion.Enter = nil
	} else if right {
		enter := *motion.Enter
		enter.X = -enter.X
		motion.Enter = &enter
	}
	// The stage's own card, in a strip that lists every stage, is a ghost
	// holding the stage's slot: nothing comes of a click on it, but for a
	// while after the click on it that brought the stage, when the next
	// takes the user back where they came from (backTo), as a look at
	// another app is two clicks with the pointer left where it was.
	var back *set
	if g.staged {
		if back = a.backTo(d, c.Now()); back != nil {
			// A frame when the time is up, for the cursor to follow with the
			// pointer resting where it clicked.
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(d.pickedAt.Add(a.backWithin()).Sub(c.Now()))
		}
	}
	cursor := style.CursorPointer
	if g.staged && back == nil {
		cursor = style.CursorDefault
	}
	// TODO(mygo 1.0): .Left(box.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(box.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	el := ui.Box().Key(g.key).Style(style.Position(style.Absolute), style.Left(box.X), style.Top(box.Y), style.Cursor(cursor)).Size(box.W, box.H).
		Transition(motion)

	// A card dragged goes where it is let go (carddrag.go): back, up or
	// down the strip, onto the stage or into another display's strip.
	// Dragged tells whether the card is held, wherever the pointer is;
	// Pressed only while it is over the card.
	// TODO(mygo 1.0): Dragged is gone: .OnPointer gets the moves of a press on the element (Kind ui.PointerMove, X and Y in its box) wherever the pointer goes; .Draggable(offset, ui.DraggableOptions{…}) moves it with a *ui.Signal[ui.Point]
	dx, dy, held := el.Dragged()
	if held {
		s.drag(g, st, dx, dy)
	} else if st.dragging || st.dx != 0 || st.dy != 0 {
		s.letGo(g, st, box)
	}
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if el.Clicked() && !st.moved {
		debugf("card %q clicked", g.title())
		// TODO(mygo 1.0): ClickModifiers is gone: in the element's .OnClick, ui.Current().Modifiers() returns the keys its click was made with
		switch {
		case back != nil:
			debugf("card %q clicked again: back to %q", g.title(), back.title())
			a.request(actPick, d, back)
		case g.staged:
			// Nothing to switch to, and a click that does nothing looks like
			// one that was missed: the card shakes its head, as the login
			// box of macOS does for a wrong password.
			// TODO(mygo 1.0): animations keyed on an element are gone: Jump, Velocity and Settled are methods of the *ui.Animated made once (see docs/ui/migration.md#animation)
			el.Jump("shake", shakeSize)
			st.shook = c.Now()
		case el.ClickModifiers()&ui.Shift != 0 && !d.model.Empty():
			// Shift-click adds the card to the stage, as on macOS.
			a.request(actJoin, d, g)
		default:
			a.request(actPick, d, g)
		}
	}
	if !held {
		st.moved = false
	}

	// A card being landed in holds still for its flights, but takes clicks:
	// one turns them back. While a card is dragged, the others take no
	// notice of the pointer passing over them as they make room: they
	// would lift, and capture their windows at full size for a switch that
	// will not come, holding the main thread up mid-drag.
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hovered := (st.dragging || el.Hovered() && a.cardDrag == nil) && !landing
	// The pointer coming onto the stage's card shakes it too, as a click
	// does: it has nothing to bring, and it says so before the click that
	// would ask. The shake moves the card from under the pointer and back, so
	// that it comes on it again: not within shakeGap of the last, or it would
	// shake on forever at the card's edge.
	over := hovered && !st.dragging
	if g.staged && back == nil && over && !st.over && c.Now().Sub(st.shook) > shakeGap {
		el.Jump("shake", shakeSize)
		st.shook = c.Now()
	}
	st.over = over
	// No switch follows a click on the stage's own card, so the pointer over
	// it neither turns nor lifts it, nor takes the pictures of its windows,
	// which the user is in; held and moved, it is a card like the others.
	live := hovered && (!g.staged || st.dragging)
	if live && !st.dragging {
		// A switch may follow: take the pictures its flights need now, at
		// the size the card cannot show.
		a.media.preview(g.windows)
	}
	tilt, hoverTilt := cardTilts(a.settings.Tilt)
	if live {
		tilt = hoverTilt
	}
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	tilt = el.AnimateTo("tilt", tilt, ui.Snappy)
	lift := float32(1)
	switch {
	case held && !st.moved && !g.staged:
		lift = 0.96
	case st.dragging:
		lift = 1.08
	case live:
		lift = 1.045
	}
	lift = el.AnimateTo("lift", lift, ui.Snappy)
	st.tilt, st.lift = tilt, lift
	var ox, oy float32
	// Moved up or down the strip, the card stays in it, whatever way the
	// pointer strays across: the strip is hardly wider than the card. Once
	// it heads for the stage or another display, it follows the pointer
	// out. Either way it moves with the pointer, frame for frame: a spring
	// chasing it would trail behind as long as it moves. Only the gap the
	// strip's edge made between them, as the card leaves or comes back, a
	// spring takes up.
	sorting := st.dragging && a.cardDrag.sorts()
	if st.dragging {
		tx, ty := st.dx, st.dy
		mode := followOut
		if sorting {
			tx, ty = s.keepIn(box, tx, ty, lift)
			mode = followIn
		}
		if mode != st.follow {
			st.follow = mode
			el.Jump("gap", st.ox-tx)
		}
		ox, oy = el.Jump("dx", tx+el.AnimateTo("gap", 0, catchUp)), el.Jump("dy", ty)
	} else {
		st.follow = followNone
		ox, oy = el.AnimateTo("dx", 0, ui.Smooth), el.AnimateTo("dy", 0, ui.Smooth)
	}
	st.ox = ox
	// The flight covers the card as it lands, so the card shows at once
	// underneath; fading it in once the flight is gone would blink. The
	// icons come in on the flight layer, above the flights.
	shown, iconOp := float32(1), float32(1)
	if landing {
		shown, iconOp = 0, 0
	}
	op := float32(1)
	if st.dragging && a.flights != nil {
		if sorting && s.holds(box, ox, oy, lift) {
			// Moved up or down the strip, the card shows here, in the same
			// frames as the cards making way for it: on the flight layer,
			// a window of its own drawn at its own times, it would lag
			// behind them and the pointer.
			if st.poses != nil {
				st.poses = nil
				a.flights.endDrag(d, 0)
			}
		} else if st.poses = s.dragPoses(g, box, ox, oy, lift, tilt); len(st.poses) > 0 {
			// Out of it, toward the stage or another display, it shows
			// on the flight layer, which reaches beyond the strip; here
			// it leaves its place empty.
			op = 0
		}
	}
	if s.leaving(g) {
		ox, oy, op = el.Jump("dx", 0), el.Jump("dy", 0), 0
	}
	if st.returning && el.Settled("dx") && el.Settled("dy") {
		st.returning = false
	}
	// The shake runs along the strip's width, to and fro about where the card is.
	// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
	el.Translate(ox+el.AnimateTo("shake", 0, shakeSpring), oy).Style(ui.LiveOpacity(op))

	el.ContextMenu(func(m *ui.Menu) {
		tr := a.tr()
		if !g.staged {
			if m.Item(tr.PickStage).Chosen() {
				a.request(actPick, d, g)
			}
			if !d.model.Empty() && m.Item(tr.JoinStage).Chosen() {
				a.request(actJoin, d, g)
			}
		}
		if len(g.apps) > 1 && m.Item(tr.SplitSet).Chosen() {
			a.request(actSplit, d, g)
		}
		if !g.staged || len(g.apps) > 1 {
			m.Separator()
		}
		// With every window on a card of its own, an app whose windows
		// belong together is told so here, where its cards are.
		if a.settings.SplitWindows {
			keep := func(m *ui.Menu, label string, app *group) {
				if exe := app.front().Exe; exe != "" && m.Item(label).Checked(a.settings.KeptTogether(exe)).Chosen() {
					a.request(actKeepTogether, d, newSet([]*group{app}))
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
		if m.Item(label).Chosen() {
			a.request(actClose, d, g)
		}
	})

	// The card scales and turns about its outer edge, the one by the
	// display's edge.
	local := ui.Rect{W: box.W, H: box.H}
	stack := g.stack(local, right)
	originX := (1 - sign) / 2
	// The stage's own card fades to a ghost as its apps come on the stage,
	// and back as they leave it; the icons, which tell the app, stay more
	// plainly there than its windows.
	ghost := el.AnimateTo("ghost", b2f(g.staged), ghostFade)
	fade := 1 - ghost*(1-float32(a.settings.StagedOpacity))
	gray := ghost * float32(a.settings.StagedGray)
	iconOp *= 1 - ghost*(1-float32(a.settings.StagedOpacity))/2
	el.Children(func() {
		// The windows fade as one picture: an element's opacity is that of
		// each shape it draws, so the stacked windows of a ghost would show
		// through each other. A cached layer is drawn as one image, at the
		// opacity of what holds it.
		// TODO(mygo 1.0): .Opacity(shown * fade) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		shell := ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Opacity(shown*fade)).Size(box.W, box.H)
		shell.Children(func() {
			// TODO(mygo 1.0): 3D transforms are attributes in 1.0 (s.Perspective)
			// TODO(mygo 1.0): 3D transforms are attributes in 1.0 (s.RotateY), with s.Perspective
			// TODO(mygo 1.0): a transform's origin is an attribute in 1.0 (s.Origin(x, y), fractions of the box, its center when not set)
			windows := ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0)).Size(box.W, box.H).
				TransformOrigin(originX, 0.5).Scale(lift, lift).RotateY(tilt * sign).Perspective(cardPerspective)
			if ghost > 0 {
				windows.Cache()
			}
			windows.Children(func() {
				s.previousMark(g, stack)
				for i := len(stack) - 1; i >= 0; i-- {
					s.windowStill(g, i, stack[i], gray)
				}
				// While the pointer is on the card, a button on the top right
				// corner of its front window, half out of it, closes the card's
				// windows, every one of a set of several, as its menu's last
				// item does: out there, it hides little of the window. It is
				// drawn with the windows, so it turns and lifts as they do.
				closing := el.AnimateTo("close", b2f(live && !st.dragging), fadeQuick)
				if closing > 0 {
					f := stack[0]
					label := a.tr().CloseWindow
					if len(g.windows) > 1 {
						label = a.tr().CloseWindows
					}
					b := closeButton(cardCloseSize, cardCloseRest, label, func() { a.request(actClose, d, g) })
					// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Top is an attribute now: put s.Top(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Absolute is an attribute now: put s.Absolute(…) in the element's Style, given a signal or a function of the state
					b.Absolute().Left(f.X+f.W-cardCloseSize/2).Top(f.Y-cardCloseSize/2).
						Shadow(0, 1, 4, 0, style.RGBA(0, 0, 0, 0.3)).Style(ui.LiveOpacity(closing))
				}
			})
		})
		// The icons of a set's apps overlap a little, the first on top.
		row := iconRow(stack[0], local, len(g.apps), float32(a.settings.IconScale), right)
		ir := row[len(row)-1]
		// The overlay spans the card, above the windows: it lets the
		// pointer through to them, or the button that closes them would
		// not know it is under the pointer, nor take its click.
		// The stage's card wears a green check, which is what makes the ghost
		// read as the one that is open, and is not faded with its windows. It
		// sits where the card's corner shows once the card is turned
		// (turnedPoint), and lifts with the card. A disc turned as far as the
		// card is squeezes to an oval that looks nothing like a button, and
		// one that lies flat beside a card at an angle looks pasted on: it
		// turns about itself by a share of the card's turn (badgeTurn), which
		// is not what the geometry says, and looks right. It pops in as the
		// ghost comes. Built for every card, so that the ones after it keep
		// their place in the tree as the stage comes and goes.
		// TODO(mygo 1.0): .Opacity(shown * ghost) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		badge := ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Opacity(shown*ghost)).Size(box.W, box.H).
			TransformOrigin(originX, 0.5).Scale(lift, lift).PassThrough(true)
		badge.Children(func() {
			b := badgeRect(stack, local, float32(a.settings.IconScale), right, ui.Rect{X: -box.X, W: d.viewW})
			x, y := turnedPoint(b.X+b.W/2, b.Y+b.H/2, box.W, box.H, tilt, cardPerspective, right)
			stageBadge(ui.Rect{X: x - b.W/2, Y: y - b.H/2, W: b.W, H: b.H}, 0.5+0.5*ghost, badgeTurn*tilt*sign)
		})
		overlay := ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Opacity(iconOp)).Size(box.W, box.H).TransformOrigin(originX, 0.5).Scale(lift, lift).PassThrough(true)
		overlay.Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i := len(row) - 1; i >= 0; i-- {
				if icon := a.media.cachedIcon(g.apps[i].front()); icon != nil {
					r := row[i]
					// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Image(icon).Key(g.apps[i].app).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y)).Size(r.W, r.H)
				}
			}
			// The name follows the icons toward the stage.
			// TODO(mygo 1.0): .Top(ir.Y + ir.H - 24) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			label := ui.Text(g.title()).Style(style.FontSize(12), style.FontWeight(style.Bold), style.TextColor(white), style.MaxLines(1), style.Position(style.Absolute), style.Top(ir.Y+ir.H-24), style.Background(pillColor), style.Padding(3, 9), style.Radius(11))
			if right {
				// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
				label.Right(box.W - ir.X + 4).MaxWidth(max(ir.X, 60))
			} else {
				end := ir.X + ir.W
				// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
				label.Left(end + 4).MaxWidth(max(box.W-end, 60))
			}
			op := float32(0)
			if hovered && !st.dragging {
				op = 1
			}
			// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
			label.Style(ui.LiveOpacity(label.AnimateTo("label", op, fadeQuick)))
		})
	})
	if !s.shown {
		return ui.Rect{}
	}
	return el.Bounds()
}

// The button that closes a card's windows: grey and see-through, so that
// it shows over a window of any color without hiding much of it.
const cardCloseSize = 20

var cardCloseRest = style.RGBA(60, 60, 66, 0.6)

// previousStage returns the first app of the set the stage last left, as
// its card is marked (settings.MarkPrevious), or "" for none. Any way off
// the stage counts, a click on a card, Alt+Tab, the taskbar or the
// wallpaper: whichever way the user went off on a detour, the mark shows
// the way back.
func (s *strip) previousStage() string {
	if !s.a.settings.MarkPrevious {
		return ""
	}
	if prev := s.d.model.Previous(); len(prev) > 0 {
		return prev[0]
	}
	return ""
}

// previousMark draws a dashed outline around a card's windows if its set
// is the stage last left, fading in and out as the mark moves to another
// card. It is drawn with the windows, so it turns and lifts as they do,
// and shows no sooner than they land.
func (s *strip) previousMark(g *set, stack []ui.Rect) {
	marked := s.previous != "" && slices.ContainsFunc(g.apps, func(app *group) bool { return app.app == s.previous })
	r, radius := markRect(stack)
	color := s.outline(markColor)
	// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	el := ui.Box().Key("previous").Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Radius(radius), style.BorderWidth(markWidth), style.BorderColor(color), style.BorderStyle(style.Dashed)).Size(r.W, r.H)

	// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
	el.Style(ui.LiveOpacity(el.AnimateTo("shown", b2f(marked), markFade)))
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
	markFade    = ui.Animation{Duration: 240 * time.Millisecond}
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
		x, y, pw, ph := s.toScreen(lifted(card, stack[i], lift, right))
		p := pose{x: x, y: y, w: pw, h: ph, tilt: tilt * turnSign(right)}
		poses[w.HWND] = p
		list = append(list, flight{still: st.fly, from: p})
	}
	if len(list) > 0 {
		s.a.flights.dragged(s.d, list)
	}
	return poses
}

// frosted gives el the look of a window that has no still yet, as its
// card and the overview both show it: a frosted pane its app's icon sits on.
func frosted(el ui.Element) ui.Element {
	return el.Background(style.RGBA(250, 250, 252, 0.2)).Border(1, style.RGBA(255, 255, 255, 0.3))
}

// grayOver keys the gray copy of a window's still, drawn over it.
type grayOver struct{ h winapi.HWND }

// windowStill draws the i-th window of a card: its still, or while it has
// none, a frosted pane with its app's icon. Gray, from 0 to 1, is how far
// the still goes gray: the built-in grayscale is all or nothing, so a gray
// copy of it is drawn over it, that much opaque.
func (s *strip) windowStill(g *set, i int, r ui.Rect, gray float32) {
	w := g.windows[i]
	// The shadow and corners are those of the flight landing in it
	// (cardShade, stillRadius), so that nothing jumps as it hands over.
	radius, sh := stillRadius(r.H), cardShade(r.H)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if st := s.a.media.still(w.HWND); st != nil {
		// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		sh.cast(ui.Image(st.card).
			Fit(ui.FillBox).Key(w.HWND).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Radius(radius)).Size(r.W, r.H))
		if gray > 0.005 {
			// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Image(st.card).
				Fit(ui.FillBox).Grayscale(true).Key(grayOver{w.HWND}).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Radius(radius), style.Opacity(gray)).Size(r.W, r.H)

		}
		return
	}
	// TODO(mygo 1.0): .Left(r.X) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(r.Y) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	pane := sh.cast(frosted(ui.Column().Key(w.HWND).Style(style.Position(style.Absolute), style.Left(r.X), style.Top(r.Y), style.Radius(radius)).Size(r.W, r.H))).
		Style(style.Align(style.Center), style.Justify(style.Center), style.Gap(4), style.Padding(6))
	pane.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if icon := s.a.media.cachedIcon(w); icon != nil && i < len(g.apps) {
			sz := min(r.H*0.38, 48)
			ui.Image(icon).Size(sz, sz).Style(style.Opacity(0.85))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if i < len(g.apps) && r.H > 60 {
			ui.Text(w.Title).Style(style.FontSize(10), style.TextColor(style.RGBA(255, 255, 255, 0.8)), style.MaxLines(1), style.TextAlign(style.Center))
		}
	})
}
