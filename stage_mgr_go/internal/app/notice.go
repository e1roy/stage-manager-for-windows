package app

import (
	"math"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/i18n"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The shortcut for exceptions often changes nothing on the screen: an app
// taken out of Stage Manager stays right where it is. The notice tells that
// it worked: a ring around the window says which one, and a pill at the
// bottom of its display what became of its app. Green is for an app that
// joined Stage Manager, red for one that left it.

const (
	// noticeFor is how long the notice stays: time to read a few words.
	noticeFor = 1600 * time.Millisecond
	// noticeGone is how long after that its windows hide: the fade is over.
	noticeGone = 400 * time.Millisecond
	// ringPulse is how long the ring takes to close in on the window, from
	// ringFrom DIPs farther out, which draws the eye to it.
	ringPulse = 320 * time.Millisecond
	ringFrom  = 6
	// ringWidth is the ring's width, ringGlow how far it glows, and ringPad
	// what its window leaves around it for both the glow and the pulse.
	ringWidth = 3
	ringGlow  = 10
	ringPad   = ringFrom + ringGlow + 2
	// ringBadge is the diameter of the badge on the ring's corner.
	ringBadge = 30
	// The pill's window is wide enough for a long name in any language; the
	// pill itself is as wide as its words, in the middle.
	pillWidth, pillHeight = 640, 76
	// pillAbove is how far the pill's window is above the taskbar.
	pillAbove = 28
	// pillName is how wide an app's name may be before it is cut.
	pillName = 260
)

// tone is the colors of a notice: bright for the ring and the words, and
// deep under the badge's white mark.
type tone struct{ bright, deep style.Color }

var (
	joinedTone = tone{style.RGB(48, 209, 88), style.RGB(26, 137, 58)}
	leftTone   = tone{style.RGB(255, 92, 82), style.RGB(200, 38, 30)}

	// stageIcon is a window beside the strip, for an app that joined, and
	// pinIcon a pin, for one that stays on the desktop.
	stageIcon = lineIcon(`<rect x="9" y="5" width="12" height="14" rx="2"/><path d="M4 6.5v2M4 11v2M4 15.5v2"/>`)
	pinIcon   = lineIcon(`<path d="M8.500 3.500h7l-1 6 3.500 4H6l3.500-4zM12 13.500V21"/>`)
)

// notice is what the shortcut for exceptions shows (toggleException). One
// serves every display, and a new one takes the place of the last. Its
// windows take neither the keyboard nor the pointer. Main thread.
type notice struct {
	a          *App
	ring, pill *noticeWindow
	// h is the window ringed, and frame where it was then.
	h     winapi.HWND
	frame winapi.Rect
	// joined tells whether the app joined Stage Manager or left it.
	joined bool
	name   string
	icon   *ui.Bitmap
	at     time.Time // when it came, for the pulse
	timer  *time.Timer

	// around is the ring's outer edge in its window, and round its
	// corners' radius, in DIPs.
	around ui.Rect
	round  float32
}

// noticeWindow is one of the notice's two windows.
type noticeWindow struct {
	win  *mygo.Window
	hwnd winapi.HWND
	v    *surface
	idle *idleWindow
	// on is whether it is to be seen: off, it fades. out is whether the
	// window is out, and timer hides it once it faded.
	on, out bool
	timer   *time.Timer
}

func newNotice(a *App) *notice {
	n := &notice{a: a}
	n.ring = n.window("notice ring", n.ringView)
	n.pill = n.window("notice pill", n.pillView)
	return n
}

func (n *notice) window(name string, view func()) *noticeWindow {
	w := &noticeWindow{v: newSurface()}
	w.win = mygo.NewFlyout(mygo.FlyoutOptions{Tray: n.a.tray, Hidden: true, Width: pillWidth, Height: pillHeight, Content: ui.View(view)})
	w.hwnd = winapi.HWND(w.win.NativeHandle())
	w.win.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
		}
	})
	winapi.SetLayered(w.hwnd)
	winapi.SetExStyleBits(w.hwnd, winapi.WsExTransparent, 0)
	winapi.SetTransitionsDisabled(w.hwnd, true)
	// The ring's window is as large as the one it is around.
	w.idle = &idleWindow{name: name, win: w.win, hwnd: w.hwnd, v: w.v,
		hidden: func() bool { return !w.out && !n.a.quitting }}
	return w
}

// show brings the window out at r, in pixels, above all others.
func (w *noticeWindow) show(r winapi.Rect) {
	w.idle.stop()
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	place := func() {
		winapi.SetWindowPos(w.hwnd, winapi.HwndTopmost, r.Left, r.Top, r.W(), r.H(), winapi.SwpNoActivate)
	}
	// Placed again once shown: moving onto a display of another scale, the
	// window is resized for it.
	place()
	if !w.out {
		w.win.ShowInactive()
		w.out = true
	}
	place()
	w.on = true
	w.v.redraw()
}

// fade lets the window fade, and hides it then.
func (w *noticeWindow) fade() {
	if !w.on {
		return
	}
	w.on = false
	w.v.redraw()
	w.timer = after(noticeGone, func() {
		// Shown again just as the timer fired, it stays.
		if w.on || !w.out {
			return
		}
		w.win.Hide()
		w.out, w.timer = false, nil
		w.idle.hid()
	})
}

// tellException tells that the app of w joined Stage Manager, or left it.
func (a *App) tellException(w catalog.Window, joined bool) {
	frame := winapi.FrameBounds(w.HWND)
	d := a.displayByHandle(winapi.MonitorFromRect(frame))
	if d == nil || frame.Empty() {
		return
	}
	n := a.notice
	if n == nil {
		n = newNotice(a)
		a.notice = n
	}
	mon, scale := winapi.MonitorInfo(d.mon.Handle), d.mon.Scale()
	n.h, n.frame, n.joined = w.HWND, frame, joined
	n.name, n.icon, n.at = a.cat.Name(w), a.media.icon(w), time.Now()
	win, around := ringBounds(frame, mon.Monitor, mon.Work, scale)
	in := func(v int32) float32 { return float32(float64(v) / scale) }
	n.around = ui.Rect{X: in(around.Left - win.Left), Y: in(around.Top - win.Top), W: in(around.W()), H: in(around.H())}
	n.round = winapi.CornerRadius(w.HWND)
	if n.round > 0 {
		n.round += ringWidth
	}
	n.ring.show(win)
	n.pill.show(pillBounds(mon.Work, scale))
	if n.timer != nil {
		n.timer.Stop()
	}
	n.timer = after(noticeFor, func() {
		// One that came as the timer fired has its own.
		if time.Since(n.at) >= noticeFor {
			n.ring.fade()
			n.pill.fade()
		}
	})
}

// ringBounds is where the ring around a window at frame goes, in pixels: its
// outer edge, and the window that draws it, on a display of bounds mon and
// work area work. Where the frame reaches the edge of the display, as a
// maximized window's does, the ring is over it rather than out of sight.
func ringBounds(frame, mon, work winapi.Rect, scale float64) (win, around winapi.Rect) {
	area := mon
	if clipped(frame, work) == frame {
		area = work
	}
	px := func(dip float64) int32 { return int32(math.Round(dip * scale)) }
	around = clipped(frame.Inset(-px(ringWidth)), area)
	win = clipped(around.Inset(-px(ringPad)), area)
	if win == mon {
		// Windows would take it for an app in full screen.
		win.Bottom--
	}
	return win, around
}

// clipped is the part of r within o.
func clipped(r, o winapi.Rect) winapi.Rect {
	return winapi.Rect{Left: max(r.Left, o.Left), Top: max(r.Top, o.Top), Right: min(r.Right, o.Right), Bottom: min(r.Bottom, o.Bottom)}
}

// pillBounds is where the pill's window goes on a display of work area work,
// in pixels: at the bottom, in the middle. Not by the window, for the stage
// may be changing around that.
func pillBounds(work winapi.Rect, scale float64) winapi.Rect {
	w := min(int32(math.Round(pillWidth*scale)), work.W())
	h := int32(math.Round(pillHeight * scale))
	x := work.Left + (work.W()-w)/2
	y := work.Bottom - int32(math.Round(pillAbove*scale)) - h
	return winapi.Rect{Left: x, Top: y, Right: x + w, Bottom: y + h}
}

// follow lets the ring go once its window moves, closes or is no longer the
// one in front: it would be around nothing, or over another window. The
// words stay, being true still. Main thread, from the poll.
func (n *notice) follow() {
	if n == nil || !n.ring.on {
		return
	}
	fg := winapi.Foreground()
	// There is no foreground for a moment as it changes hands.
	if winapi.FrameBounds(n.h) != n.frame || !winapi.IsWindowVisible(n.h) || fg != 0 && catalog.RootOwner(fg) != n.h {
		n.ring.fade()
	}
}

func (n *notice) tone() tone {
	if n.joined {
		return joinedTone
	}
	return leftTone
}

// words say what became of the app, after its name.
func (n *notice) words(tr *i18n.Strings) string {
	if n.joined {
		return tr.StageJoined
	}
	return tr.StageLeft
}

// shown is how much of the window shows: it fades in even as it is first
// drawn, where a value animated by key would begin at its end.
func (w *noticeWindow) shown() float32 {
	if w.v.tweens["shown"] == nil {
		w.v.jump("shown", 0)
	}
	return w.v.to("shown", b2f(w.on), fadeQuick)
}

func (n *notice) ringView() {
	ui.Current().Root().Style(style.Background(style.Transparent))
	n.ring.v.drawing(n.drawRing)
}

func (n *notice) drawRing() {
	v, t, r := n.ring.v, n.tone(), n.around
	op := n.ring.shown()
	var out float32
	if p := float32(time.Since(n.at)) / float32(ringPulse); p < 1 && !v.reduce {
		out = ringFrom * (1 - fadeEase(max(p, 0)))
		v.redraw()
	}
	// line draws a line of the given width, its outer edge by DIPs out of
	// the ring's.
	line := func(by, width float32, c style.Color) {
		round := n.round
		if round > 0 {
			round += by
		}
		ui.Box().Style(pos(r.X-by, r.Y-by, r.W+2*by, r.H+2*by), style.Radius(round), style.BorderWidth(width), style.BorderColor(c))
	}
	ui.Box().Style(fillWindow, style.Opacity(op)).Children(func() {
		// Lines rather than a shadow, which would show inside the ring too,
		// over the window.
		for i := range ringGlow {
			k := 1 - float32(i+1)/(ringGlow+1)
			line(out+float32(i+1), 1, t.bright.Alpha(0.4*k*k))
		}
		line(out, ringWidth, t.bright)
		// On the corner where no window keeps its buttons.
		const off = ringBadge/2 - 8
		x, y := max(r.X-off, 4), max(r.Y-off, 4)
		icon := pinIcon
		if n.joined {
			icon = stageIcon
		}
		ui.Row().Style(pos(x, y, ringBadge, ringBadge), style.Radius(ringBadge/2), style.Background(t.deep),
			style.BorderWidth(2), style.BorderColor(t.bright), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(icon).Style(style.FontSize(17), style.TextColor(white))
		})
	})
}

func (n *notice) pillView() {
	ui.Current().Root().Style(style.Background(style.Transparent))
	n.pill.v.drawing(n.drawPill)
}

func (n *notice) drawPill() {
	v, t := n.pill.v, n.tone()
	op := n.pill.shown()
	if v.tweens["scale"] == nil {
		v.jump("scale", 0.94)
	}
	target := float32(0.94)
	if n.pill.on {
		target = 1
	}
	scale := v.to("scale", target, precise(springFeedback, 0.0005))
	ui.Row().Style(fillWindow, style.Align(style.Center), style.Justify(style.Center), style.Opacity(op), style.Scale(scale)).Children(func() {
		ui.Row().Style(style.Height(48), style.Padding(0, 20, 0, 14), style.Gap(10), style.Align(style.Center), style.Radius(12),
			style.Background(style.RGBA(18, 18, 22, 0.94)), style.BorderWidth(1), style.BorderColor(t.bright.Alpha(0.7)),
			style.Shadow(style.BoxShadow{Y: 4, Blur: 12, Color: style.RGBA(0, 0, 0, 0.35)})).Children(func() {
			if n.icon != nil {
				ui.Image(n.icon).Fit(ui.FillBox).Style(style.Width(24), style.Height(24), style.NoShrink(true))
			}
			ui.Text(n.name).Style(style.FontSize(14), style.TextColor(white), style.MaxWidth(pillName), singleRow)
			ui.Text(n.words(n.a.tr())).Style(style.FontSize(14), style.FontWeight(style.Bold), style.TextColor(t.bright), style.NoShrink(true), singleRow)
		})
	})
}
