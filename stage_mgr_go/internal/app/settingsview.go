package app

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/catalog"
	"github.com/e1roy/stage_manager_for_windows/internal/i18n"
	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/update"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// settingsWindow edits a copy of the settings and applies every change at
// once, as Windows' own Settings does.
//
// A pane is made once, as it is shown, and stays while its settings
// change: what in it follows a setting, as the rows a switch turns on, the
// tip that says which choice is chosen, or a list that gains an app, binds
// that setting's signal (mirror), so that a switch turned from the keyboard
// keeps the focus, and the pointer its hover, as in any other window. The
// panes are made anew (remake) only where everything in them changes: the
// settings replaced from elsewhere (load), or another language.
type settingsWindow struct {
	a   *App
	win *mygo.Window
	c   *ui.Context
	s   settings.Settings
	// tab is the pane shown, an index into settingsIcons, and scrolls
	// where each pane was left, kept as the pane is made anew.
	tab     *ui.Signal[int]
	scrolls [len(paneNames)]*ui.ScrollState
	// tick makes the panes anew (remake).
	tick *ui.Signal[uint64]
	// news wakes what shows the app's own state rather than the settings:
	// the check for updates, which comes back while the window is open
	// (redraw).
	news *ui.Signal[uint64]
	// mirrors are the signals of what the panes show of the copy of the
	// settings, by what each mirrors (mirrorOf), brought up to date as the
	// copy changes (sync). They outlive the panes, which bind them anew as
	// they are made.
	mirrors map[any]mirrored
	// save hands the copy to the app: App.applySettings, which reaches the
	// system, placing the strips and writing the file; tests keep it to
	// the App instead.
	save func(settings.Settings)
	// recordKey and keyFree are the App's, which reach the system too.
	recordKey func(on bool)
	keyFree   func(key string) bool
	// later runs what waits for a slider to rest: after, which needs the
	// main loop tests have not.
	later func(time.Duration, func()) *time.Timer
	// frame is where the window shows on the screen, empty while it does not.
	frame func() winapi.Rect

	login *ui.Signal[bool]
	icon0 *ui.Bitmap
	// fileIcons are the icons of the companions listed by path, by path.
	fileIcons map[string]*ui.Bitmap

	widthTimer *time.Timer
}

func (a *App) openSettings() {
	// The last check could not reach GitHub: the about pane tries again,
	// rather than wait hours for the next.
	if a.checkFailed {
		a.checkUpdate()
	}
	if sw := a.settingsUI; sw != nil {
		sw.win.Show()
		winapi.Activate(winapi.HWND(sw.win.NativeHandle()))
		return
	}
	sw := newSettingsWindow(a)
	sw.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     a.tr().SettingsTitle,
		Width:     760,
		Height:    580,
		MinWidth:  480,
		MinHeight: minSettingsHeight,
		Vibrancy:  mygo.VibrancyMica,
		// The panes moved from a toolbar to a sidebar, which wants a wider
		// window: the size remembered for the toolbar is left behind.
		StateKey: "settings-nav",
		Content:  ui.View(sw.view),
	})
	// The title bar and the taskbar show the icon the tray and the page
	// show, whether or not the build embedded it in the program.
	if a.trayIcon != nil {
		sw.win.SetIcon(a.trayIcon)
	}
	// The window keeps the size the user gives it, as StateKey remembers
	// it; one remembered from a build that fit it to its pane too short
	// starts over.
	if w, h := sw.win.ContentSize(); h < minSettingsHeight {
		sw.win.SetContentSize(w, 580)
	}
	sw.win.OnClosed(func() { a.settingsUI = nil })
	a.settingsUI = sw
	winapi.Activate(winapi.HWND(sw.win.NativeHandle()))
	go func() {
		on := mygo.App.OpenAtLogin()
		sw.win.Update(func() { sw.login.Set(on) })
	}()
}

func newSettingsWindow(a *App) *settingsWindow {
	sw := &settingsWindow{a: a, tab: ui.NewSignal(0), tick: ui.NewSignal(uint64(0)), news: ui.NewSignal(uint64(0)),
		mirrors: map[any]mirrored{}, save: a.applySettings, recordKey: a.recordKey, keyFree: a.keyFree, later: after, login: ui.NewSignal(false)}
	sw.frame = sw.onScreen
	sw.load()
	if a.trayIcon != nil {
		sw.icon0, _ = ui.DecodeBitmap(a.trayIcon)
	}
	return sw
}

func (sw *settingsWindow) onScreen() winapi.Rect {
	if sw.win == nil {
		return winapi.Rect{}
	}
	h := winapi.HWND(sw.win.NativeHandle())
	if !winapi.IsWindowVisible(h) || winapi.IsIconic(h) {
		return winapi.Rect{}
	}
	return winapi.FrameBounds(h)
}

// overSettings reports whether a point of the screen is in the settings
// window.
func (a *App) overSettings(p winapi.Point) bool {
	return a.settingsUI != nil && a.settingsUI.frame().Contains(p)
}

// load takes a copy of the settings, as they changed elsewhere, and shows
// it. Anything may have changed, a list as well as a switch, so the panes
// are made anew rather than followed piece by piece.
func (sw *settingsWindow) load() {
	sw.s = sw.a.settings.Clone()
	sw.sync()
	sw.remake()
}

// bump wakes what follows the counter c, in the next frame: at once
// without a window, as in tests, and through the window's Update with one,
// which wakes it to draw also from a timer or a goroutine's post.
func (sw *settingsWindow) bump(c *ui.Signal[uint64]) {
	if sw.win == nil {
		c.Set(c.Peek() + 1)
		return
	}
	sw.win.Update(func() { c.Set(c.Peek() + 1) })
}

// remake makes the panes anew from the copy of the settings, in the next
// frame.
func (sw *settingsWindow) remake() { sw.bump(sw.tick) }

// redraw shows again what the window shows of the app beside the settings,
// in the next frame: the check for updates (update.go), the red dot of a
// newer release. It leaves the panes as they are.
func (sw *settingsWindow) redraw() { sw.bump(sw.news) }

// mirrored is a signal of something of the copy of the settings, which
// sync sets from the copy.
type mirrored interface{ sync() }

type bound[T comparable] struct {
	sig *ui.Signal[T]
	get func() T
}

func (m bound[T]) sync() { m.sig.Set(m.get()) }

// mirrorOf returns the signal of what get reads of the copy of the
// settings, made as it is first asked for by key: a field's address, or a
// name for what is read from a map or a list. A control bound to it and
// rows that depend on it change together, and with it alone.
func mirrorOf[T comparable](sw *settingsWindow, key any, get func() T) *ui.Signal[T] {
	if m, ok := sw.mirrors[key].(bound[T]); ok {
		return m.sig
	}
	m := bound[T]{ui.NewSignal(get()), get}
	sw.mirrors[key] = m
	return m.sig
}

// flag is the signal of the switch setting *v, a field of sw.s.
func (sw *settingsWindow) flag(v *bool) *ui.Signal[bool] {
	return mirrorOf(sw, v, func() bool { return *v })
}

// sync sets the mirrors from the copy of the settings, which applying it
// may have changed, as Normalize does, and wakes what shows the app's
// state too: whether updates are checked is a setting. A Set that changes
// nothing wakes nothing, so a slider's every step costs only the compares.
func (sw *settingsWindow) sync() {
	for _, m := range sw.mirrors {
		m.sync()
	}
	sw.news.Set(sw.news.Peek() + 1)
}

// percent labels a share as a percentage.
func percent(v float64) string { return fmt.Sprintf("%.0f%%", v*100) }

// dips labels a length in DIPs, as the words of the language put it.
func dips(tr *i18n.Strings) func(float64) string {
	return func(v float64) string { return fmt.Sprintf(tr.WidthValue, v) }
}

// running returns the apps on the stages and in the strips, one per
// executable: those the companions can be picked from.
func (sw *settingsWindow) running() []*group {
	var out []*group
	seen := map[string]bool{}
	add := func(g *group) {
		if exe := strings.ToLower(g.front().Exe); exe != "" && !seen[exe] {
			seen[exe] = true
			out = append(out, g)
		}
	}
	for _, d := range sw.a.displays {
		for _, g := range d.onStage {
			add(g)
		}
		for _, s := range d.sets {
			for _, g := range s.apps {
				add(g)
			}
		}
	}
	for _, w := range sw.a.free {
		add(&group{app: w.App, name: sw.a.cat.Name(w), windows: []catalog.Window{w}})
	}
	return out
}

// minSettingsHeight keeps the window tall enough for the toolbar and a
// few rows.
const minSettingsHeight = 420

// qualities are the choices of the quality control, in its order.
var qualities = []settings.Quality{settings.Low, settings.Medium, settings.High}

const repo = update.Repo

// apply applies the copy of the settings, and shows what follows from it
// through the mirrors, leaving the pane as it is: the control just used
// keeps the focus and the pointer's hover, and a slider being dragged is
// not made anew under the pointer.
func (sw *settingsWindow) apply() {
	sw.save(sw.s)
	sw.s = sw.a.settings.Clone()
	sw.sync()
}

// The icons of the panes, beside their names in the window's sidebar as
// Windows' Settings and macOS' System Settings list theirs. They are drawn
// in the text color, so they follow the theme.
var settingsIcons = []*ui.SVG{
	lineIcon(`<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/>`),
	lineIcon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M9 4v16M5.5 8h1M5.5 12h1M5.5 16h1"/>`),
	lineIcon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><rect x="9" y="8" width="9" height="8" rx="1"/><path d="M5.5 9.5v1M5.5 13.5v1"/>`),
	lineIcon(`<rect x="3" y="4" width="8" height="7" rx="1.5"/><rect x="13" y="4" width="8" height="7" rx="1.5"/><rect x="3" y="13" width="8" height="7" rx="1.5"/><rect x="13" y="13" width="8" height="7" rx="1.5"/>`),
	lineIcon(`<path d="M15 9V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h4"/><rect x="9" y="9" width="12" height="12" rx="2"/>`),
	lineIcon(`<rect x="2.5" y="6" width="19" height="12.5" rx="2.5"/><path d="M6.5 10h.01M10 10h.01M14 10h.01M17.500 10h.01M8 14.500h8"/>`),
	lineIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 7.5v.01"/>`),
}

// paneNames name the panes, in the order of settingsIcons.
var paneNames = [...]func(*i18n.Strings) string{
	func(tr *i18n.Strings) string { return tr.TabGeneral },
	func(tr *i18n.Strings) string { return tr.TabStrip },
	func(tr *i18n.Strings) string { return tr.TabStage },
	func(tr *i18n.Strings) string { return tr.TabOverview },
	func(tr *i18n.Strings) string { return tr.TabCompanions },
	func(tr *i18n.Strings) string { return tr.TabShortcuts },
	func(tr *i18n.Strings) string { return tr.TabAbout },
}

// The panes' indexes in settingsIcons. The overview's has its own pane, as
// the three ways into it and the looks of its buttons made the strip's
// pane the longest by far.
const (
	overviewTab  = 3
	shortcutsTab = 5
	aboutTab     = 6
)

// The sidebar's width, and its width as icons alone in a window too
// narrow for both it and rows that read in a line or two.
const navWidth, navCompact, compactBelow = 184, 48, 700

// paneMaxWidth keeps a pane's rows from running so wide in a wide window
// that a row's title is far from its control.
const paneMaxWidth = 720

// uiDotColor is dotColor, the red dot of a newer release, as the panes
// paint it.
var uiDotColor = style.RGBA(dotColor.R, dotColor.G, dotColor.B, 1)

var (
	appIcon    = lineIcon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M3 9h18"/>`)
	removeIcon = lineIcon(`<path d="M6 6l12 12M18 6L6 18"/>`)
	infoIcon   = lineIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 7.5v.01"/>`)
	// refreshIcon asks again, now, rather than at the next check.
	refreshIcon = lineIcon(`<path d="M20.5 12a8.5 8.5 0 1 1-2.5-6"/><path d="M20.5 3.5V9H15"/>`)
)

// restoreIcon goes back to a default.
var restoreIcon = lineIcon(`<path d="M4 9h10a5.5 5.500 0 0 1 0 11H8"/><path d="M8 4.500L3.500 9L8 13.500"/>`)

// lineIcon makes a 24×24 outline icon of the shapes in body.
func lineIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var (
	muted     = style.TextColor(style.Palette.TextMuted)
	singleRow = style.Of(style.MaxLines(1), style.NoWrap(true))
)

// form lays out the rows of a pane as Windows' Settings does: groups of
// rows on cards, each row a title, a description and a control.
type form struct {
	sw   *settingsWindow
	tr   *i18n.Strings
	card style.Color
	// vibrant, if set, follows whether the window shows its material,
	// through which the cards show as frosted white rather than card.
	vibrant ui.Reader[bool]
	// needs is the switch a row only applies while it is on, as child
	// hands the form to its control: off while it is off.
	needs *ui.Signal[bool]
}

// off reports whether the row does not apply, the switch it needs off,
// and follows that switch in a binding.
func (f form) off() bool { return f.needs != nil && !f.needs.Get() }

// option is a line of a row's tip that explains one of its choices, set
// apart so that a row of several reads at a glance; on, if set, reports
// whether it is the one chosen. Without a label it is a line of its own.
type option struct {
	label, text string
	on          func() bool
}

// rowPadX is the inset of every row in a card, which lines up the text of
// all of them, and their controls.
const rowPadX = 14

// section is a card of rows. A pane's first card goes without a title,
// as the pane's name over it says it; trailing, if any, goes at the end of
// the title, as a button acting on the whole card.
func (f form) section(title string, rows func(), trailing ...func()) {
	f.group(title, nil, rows, trailing...)
}

// group is a section whose title has an info mark, for a thing the titles
// of its rows don't say what it is, such as a button the user may not have
// met yet.
func (f form) group(title string, tp *tip, rows func(), trailing ...func()) {
	if title == "" {
		ui.Box().Style(style.Height(8))
	} else {
		ui.Row().Style(style.Align(style.Center), style.Gap(12), style.MinHeight(28), style.Margin(14, 0, 6, 2)).Children(func() {
			ui.Row().Style(style.Grow(1), style.Shrink(1)).Children(func() { f.title(title, true, tp) })
			for _, fn := range trailing {
				fn()
			}
		})
	}
	bg := style.Background(f.card)
	if vibrant, card := f.vibrant, f.card; vibrant != nil {
		bg = style.Background(func() style.Color {
			if vibrant.Get() {
				return glassCard
			}
			return card
		})
	}
	ui.Column().Style(bg, style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.6))).
		Dividers(style.Rule{Width: 1, Color: style.Palette.Border.Alpha(0.5)}).Children(rows)
}

// glassCard is a card over the window's material: white enough to read on
// in the light theme, a shade lighter than what shows through in the dark.
var glassCard = style.LightDark(style.RGBA(255, 255, 255, 0.72), style.RGBA(255, 255, 255, 0.055))

// row is a setting: its title, and its control at the end. What it does,
// desc, and what each of its choices means, opts, go in the tip of an info
// mark after the title rather than under it: every row is one line, so a
// pane reads as a list of titles and controls in two even columns, and
// the words are there for one who wants them.
func (f form) row(title, desc string, control func(), opts ...option) {
	f.rowAt(title, "", explain(desc, opts), control)
}

// tip is what an info mark explains: a line saying what the setting is,
// then its points, each a label and what it means. unmet takes the lead's
// place while the row is off (form.off), to say why it does nothing then.
type tip struct {
	lead   string
	points []option
	unmet  string
}

// explain is the tip of a row of desc and opts, or nil without either.
func explain(desc string, opts []option) *tip {
	if desc == "" && len(opts) == 0 {
		return nil
	}
	return &tip{lead: desc, points: opts}
}

// child is a row of a setting that only applies while the switch setting
// *parent above it is on, dimmed while it is off, and its control is handed
// the form, disabled then; they follow the switch as it turns. unmet, if
// any, says in the tip why the row does nothing while it is off. It keeps
// the left edge every row's text shares rather than indent under it.
func (f form) child(parent *bool, title, desc, unmet string, control func(form)) {
	f.needs = f.sw.flag(parent)
	tp := explain(desc, nil)
	if unmet != "" {
		if tp == nil {
			tp = &tip{}
		}
		tp.unmet = unmet
	}
	f.rowAt(title, "", tp, func() { control(f) })
}

// rowH is the height of every row, which lines them all up whether their
// control is a switch, a slider or a list.
const rowH = 48

// rowAt lays out every row: dim while it does not apply (form.off), with
// sub, if any, a line under its title that tells which thing it is, such as
// a display's size, rather than what the setting does, and the info mark of
// tip.
func (f form) rowAt(title, sub string, tip *tip, control func()) {
	ui.Row().Style(style.Padding(6, rowPadX), style.Gap(16), style.Align(style.Center), style.MinHeight(rowH)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(1)).Children(func() {
			f.title(title, false, tip)
			if sub != "" {
				ui.Text(sub).Style(style.FontSize(12), muted, singleRow)
			}
		})
		control()
	})
}

// title is a row's or a section's title, with the info mark of tp after
// it, if any. The title and the mark show the tip alike while the pointer
// rests on them, as the title is the bigger target and where the eye is:
// below them, a card of the window's own look rather than the dark strip
// of a tooltip, as it is a few lines to read, with the labels of the
// points in a column of their own so they read at a glance, the one
// chosen in the accent. The title is muted while the row is off.
func (f form) title(title string, bold bool, tp *tip) {
	weight := style.FontWeight(style.Regular)
	if bold {
		weight = style.FontWeight(style.Bold)
	}
	fg := style.TextColor(style.Palette.Text)
	if f.needs != nil {
		fg = style.TextColor(func() style.Color {
			if f.off() {
				return style.Palette.TextMuted
			}
			return style.Palette.Text
		})
	}
	if tp == nil {
		ui.Text(title).Style(fg, style.Shrink(1), weight)
		return
	}
	over := ui.NewSignal(false)
	mark := ui.Row().Style(style.AlignSelf(style.Start), style.Align(style.Center), style.Gap(6), style.Shrink(1)).OnHover(over.Set)
	mark.Children(func() {
		ui.Text(title).Style(fg, style.Shrink(1), weight)
		ui.Icon(infoIcon).Style(style.FontSize(14), style.NoShrink(true), style.TextColor(func() style.Color {
			if over.Get() {
				return style.Palette.Accent
			}
			return style.Palette.TextMuted
		}))
	})
	// The lead follows the switch the row needs, as unmet takes its place.
	lead := func() string {
		if tp.unmet != "" && f.off() {
			return tp.unmet
		}
		return tp.lead
	}
	text := func() string {
		if s := lead(); s != "" {
			return s
		}
		return title
	}
	ui.TooltipBase(mark, text, func(el ui.Element) {
		el.Style(style.Width(340), style.Padding(10, 12), style.Radius(8), style.Background(style.Palette.Surface),
			style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Shadow(style.BoxShadow{Y: 4, Blur: 16, Color: style.RGBA(0, 0, 0, 0.18)}),
			style.TextColor(style.Palette.Text), style.FontSize(12))
		ui.Column().Style(style.Gap(8)).Children(func() {
			if tp.lead != "" || tp.unmet != "" {
				ui.Text(lead)
			}
			if len(tp.points) == 0 {
				return
			}
			ui.Box().Style(style.Columns(style.Tracks(style.FitContent(), style.Fr(1))), style.GapX(12), style.GapY(6)).Children(func() {
				for _, p := range tp.points {
					if p.label == "" {
						ui.Text(p.text).Style(muted, style.ColumnSpan(-1))
						continue
					}
					fg := style.TextColor(style.Palette.Text)
					if on := p.on; on != nil {
						fg = style.TextColor(func() style.Color {
							if on() {
								return style.Palette.Accent
							}
							return style.Palette.Text
						})
					}
					ui.Text(p.label).Style(style.FontWeight(style.Bold), fg)
					ui.Text(p.text).Style(muted)
				}
			})
		})
	})
}

// The sliders' width, and how far the built-in slider keeps the middle of
// its thumb, and its ticks, from its ends.
const sliderWidth, sliderInset = 160, 10

// slider sets *v between lo and hi, in steps of step when it is not 0,
// with the value beside it, where the eye already is, and a mark under
// the default, which tells it and goes back to it when clicked; label
// writes a value as the row shows it. changed runs as *v changes, which
// apply applies without making the pane anew under the pointer.
func (f form) slider(v *float64, lo, hi, step, def float64, label func(float64) string, changed func()) {
	value := ui.NewSignal(*v)
	set := func(x float64) {
		*v = x
		changed()
		// The settings round what they take (Normalize): the slider and its
		// label show what was applied.
		if *v != x {
			value.Set(*v)
		}
	}
	// Padded above as the mark, and the ticks of a slider in steps, are
	// tall below, the track stays in the middle of the row, beside the
	// value.
	pad := float32(8)
	if step > 0 {
		pad += 7
	}
	ui.Column().Style(style.NoShrink(true), style.Padding(pad, 0, 0, 0)).Children(func() {
		var s ui.Element
		if step > 0 {
			s = ui.StepSlider(value, lo, hi, step)
		} else {
			s = ui.Slider(value, lo, hi)
		}
		s.Disabled(f.off).OnChange(func() { set(value.Peek()) }).Style(style.Width(sliderWidth))
		ui.Box().Style(style.Width(sliderWidth), style.Height(8)).Children(func() {
			x := sliderInset + float32((def-lo)/(hi-lo))*(sliderWidth-2*sliderInset)
			at := func() bool { return math.Abs(value.Get()-def) < (hi-lo)/200 }
			hover := ui.NewSignal(false)
			var mark ui.Element
			mark = ui.Box().Style(pos(x-6, 0, 12, 8)).Tooltip(fmt.Sprintf(f.tr.DefaultValue, label(def))).
				OnHover(hover.Set).
				OnClick(func() {
					if !ui.Untrack(at) && !f.off() {
						value.Set(def)
						set(def)
					}
				}).
				Draw(func(p *ui.Painter, r ui.Rect) {
					fg := style.Palette.TextMuted
					switch {
					case hover.Peek():
						fg = style.Palette.Text
					case math.Abs(value.Peek()-def) < (hi-lo)/200:
						fg = style.Palette.Accent
					}
					cx := r.X + r.W/2
					p.FillPath(new(ui.Path).MoveTo(cx, r.Y+1).LineTo(cx+4, r.Y+7).LineTo(cx-4, r.Y+7).Close(), fg)
				})
			ui.Effect(func() {
				hover.Get()
				at()
				mark.Repaint()
			})
		})
	})
	// Right-aligned, the value ends where the switches of other rows do.
	ui.Text(func() string { return label(value.Get()) }).
		Style(style.FontSize(12), muted, style.Width(72), style.NoShrink(true), singleRow, style.TextAlign(style.End))
}

// toggle is a switch of the setting *v, a field of sw.s, labelled for
// assistive technology as its row is, applied as it turns. It turns the
// setting's mirror itself, so the rows that need it follow at once.
func (f form) toggle(v *bool, label string) { f.toggleThen(v, label, f.sw.apply) }

// toggleThen is a toggle that calls changed in place of applying the settings.
func (f form) toggleThen(v *bool, label string, changed func()) {
	on := f.sw.flag(v)
	ui.Switch(on, "").Label(label).Disabled(f.off).OnChange(func() {
		*v = on.Peek()
		changed()
	})
}

// segmented is a choice among labels, the one chosen held by chosen, a
// setting's mirror, that set applies.
func segmented(chosen *ui.Signal[int], set func(int), labels ...string) *ui.ChoiceElement {
	el := ui.Segmented(chosen, labels...)
	el.OnChange(func() { set(chosen.Peek()) })
	return el
}

// settingsThemes are the window's light and dark themes: smaller text and
// tighter controls than MyGo's defaults, as the window is a list of many
// rows to scan rather than a page to read.
func settingsThemes() (light, dark *ui.Theme) {
	light, dark = ui.LightTheme(), ui.DarkTheme()
	for _, th := range []*ui.Theme{light, dark} {
		th.FontSize, th.Spacing = 13, 3.5
	}
	return light, dark
}

func (sw *settingsWindow) view() {
	c := ui.Current()
	sw.c = c
	c.SetThemes(settingsThemes())
	vibrant := c.Vibrancy()
	c.Root().Style(style.Dynamic(func() style.Attr {
		if vibrant.Get() {
			return style.Background(style.Transparent)
		}
		return style.Of()
	}))
	for i := range sw.scrolls {
		sw.scrolls[i] = ui.NewScrollState()
	}
	size := c.Size()
	// The sidebar is made anew as the window gets too narrow for its
	// names, and the pane as another is chosen; both, too, as everything
	// they show changes (remake). Nothing else makes them anew: what in them
	// follows a setting binds it.
	type navKey struct {
		compact bool
		tick    uint64
	}
	type paneKey struct {
		tab  int
		tick uint64
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		ui.DynamicOn(func() navKey { return navKey{size.Get().Width < compactBelow, sw.tick.Get()} }, func(k navKey) {
			sw.nav(k.compact)
		})
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Justify(style.Start)).Children(func() {
			ui.DynamicOn(func() paneKey { return paneKey{sw.tab.Get(), sw.tick.Get()} }, func(k paneKey) {
				sw.pane(k.tab, vibrant)
			})
		})
	})
}

// pane shows pane tab under its name, which stays over it as it scrolls,
// tells where one is, and names its first card. Its cards follow vibrant,
// whether the window shows its material.
func (sw *settingsWindow) pane(tab int, vibrant ui.Reader[bool]) {
	tr := sw.a.tr()
	f := form{sw: sw, tr: tr, card: style.Palette.Surface, vibrant: vibrant}
	column := style.Of(style.Width(style.Percent(100)), style.MaxWidth(paneMaxWidth), style.Margin(0, style.AutoMargin))
	ui.Column().Style(column, style.Padding(14, 20, 0, 20)).Children(func() {
		ui.Text(paneNames[tab](tr)).Style(style.FontSize(18), style.FontWeight(style.Bold), singleRow)
	})
	// Each pane keeps its own scroll position.
	ui.ScrollView().TrackScroll(sw.scrolls[tab]).Style(style.Grow(1)).Children(func() {
		ui.Column().Style(column, style.Padding(0, 20, 20, 20), style.Gap(2)).Children(func() {
			switch tab {
			case 0:
				sw.generalPane(f, tr)
			case 1:
				sw.stripPane(f, tr)
			case 2:
				sw.stagePane(f, tr)
			case overviewTab:
				sw.overviewPane(f, tr)
			case 4:
				sw.companionsPane(f, tr)
			case shortcutsTab:
				sw.shortcutsPane(f, tr)
			case aboutTab:
				sw.aboutPane(f, tr)
			}
		})
	})
}

// nav lists the panes down the window's left side, as Windows' Settings
// does: an icon and a name each, the pane shown marked with the accent's
// bar. Every pane is a click away and the list stays put, rather than a
// toolbar that runs out of room; too narrow, it keeps the icons alone, with
// their names as tooltips.
func (sw *settingsWindow) nav(compact bool) {
	tr := sw.a.tr()
	width := float32(navWidth)
	if compact {
		width = navCompact
	}
	// The dot comes and goes with the check for updates and with the
	// setting that turns checks off, which leave the sidebar as it is.
	dot := func() bool {
		sw.news.Get()
		_, ok := sw.a.newer()
		return ok
	}
	tabs := ui.TabsBase(sw.tab)
	tabs.List.Style(style.Direction(style.Vertical), style.Justify(style.Start), style.Align(style.Stretch),
		style.Width(width), style.NoShrink(true), style.Gap(1), style.Padding(10, 6)).Children(func() {
		for i, name := range paneNames {
			name := name(tr)
			look := style.Of(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(10), style.Height(32),
				style.Padding(0, 10), style.Radius(5),
				style.Hover(style.Background(style.Palette.Text.Alpha(0.04))),
				style.Checked(style.Background(style.Palette.Text.Alpha(0.07))))
			if compact {
				look = style.Of(look, style.Justify(style.Center), style.Padding(0))
			}
			tab := tabs.Tab().Label(name).Style(look)
			if compact {
				tab.Tooltip(name)
			}
			tab.Children(func() {
				ui.Show(func() bool { return sw.tab.Get() == i }, func() {
					ui.Box().Style(pos(0, 9, 3, 14), style.Radius(1.5), style.Background(style.Palette.Accent))
				})
				ui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true)).Children(func() {
					ui.Icon(settingsIcons[i]).Style(style.FontSize(16), style.TextColor(style.Palette.Text))
					// A newer release puts the tray icon's red dot on the
					// about pane too.
					if i == aboutTab && compact {
						ui.Show(dot, func() {
							ui.Box().Style(style.Position(style.Absolute), style.Top(-2), style.Right(-3), style.Width(7), style.Height(7),
								style.Radius(3.5), style.Background(uiDotColor))
						})
					}
				})
				if compact {
					return
				}
				ui.Text(name).Style(singleRow, style.Grow(1), style.Shrink(1))
				if i == aboutTab {
					ui.Show(dot, func() {
						ui.Box().Style(style.Width(8), style.Height(8), style.NoShrink(true), style.Radius(4), style.Background(uiDotColor))
					})
				}
			})
		}
	})
}

func (sw *settingsWindow) generalPane(f form, tr *i18n.Strings) {
	f.section("", func() {
		f.row(tr.Language, "", func() {
			// The languages show in their own words, so that whoever
			// reads the list finds theirs; following Windows, in the words
			// of the language shown now.
			langs := append([]i18n.Lang{i18n.Auto}, i18n.Langs...)
			names := make([]string, len(langs))
			for i, l := range langs {
				names[i] = l.Name()
			}
			names[0] = tr.LanguageSystem
			cur := ui.NewSignal(names[max(slices.Index(langs, sw.s.Language), 0)])
			ui.Select(cur, names).Label(tr.Language).OnChange(func() {
				sw.s.Language = langs[max(slices.Index(names, cur.Peek()), 0)]
				sw.apply()
				// Every word of the window changes: it is made anew in the
				// new language.
				sw.remake()
			}).Style(style.Width(180))
		})
		f.row(tr.LaunchAtLogin, tr.LaunchAtLoginDesc, func() {
			ui.Switch(sw.login, "").Label(tr.LaunchAtLogin).OnChange(func() {
				on, format := sw.login.Peek(), tr.LaunchAtLoginError
				go func() {
					if err := mygo.App.SetOpenAtLogin(on); err != nil {
						msg := fmt.Sprintf(format, err)
						sw.win.Update(func() {
							sw.login.Set(!on)
							sw.c.Toast(msg)
						})
					}
				}()
			})
		})
	})

	f.section(tr.Displays, func() {
		for i, d := range sw.a.displays {
			m := d.mon
			desc := fmt.Sprintf(tr.DisplayDesc, m.Monitor.W(), m.Monitor.H(), m.Scale()*100)
			if m.Primary {
				desc += tr.DisplayPrimary
			}
			dev := m.Device
			shown := mirrorOf(sw, "display "+dev, func() bool { return sw.s.DisplayEnabled(dev) })
			// Which edge the strip keeps to, beside whether there is one: a
			// display whose neighbor is on its left may want it on the
			// right, away from where the pointer crosses over.
			side := mirrorOf(sw, "side "+dev, func() int {
				if sw.s.SideOf(dev) == settings.Right {
					return 1
				}
				return 0
			})
			// Under its title, the display's size tells it from its
			// neighbors without pointing at each.
			f.rowAt(fmt.Sprintf(tr.Display, i+1), desc, nil, func() {
				segmented(side, func(side int) {
					if sw.s.Sides == nil {
						sw.s.Sides = map[string]settings.Side{}
					}
					sw.s.Sides[m.Device] = settings.Left
					if side == 1 {
						sw.s.Sides[m.Device] = settings.Right
					}
					sw.apply()
				}, tr.SideLeft, tr.SideRight).Disabled(func() bool { return !shown.Get() })
				ui.Switch(shown, "").Label(fmt.Sprintf(tr.Display, i+1)).OnChange(func() {
					if sw.s.Displays == nil {
						sw.s.Displays = map[string]bool{}
					}
					sw.s.Displays[m.Device] = shown.Peek()
					sw.apply()
				})
			})
		}
	}, func() {
		ui.Button(tr.Identify).OnClick(sw.a.identifyDisplays)
	})

	f.section(tr.Troubleshooting, func() {
		f.row(tr.Rescue, tr.RescueDesc, func() {
			ui.Button(tr.RescueButton).OnClick(func() {
				if n := sw.a.rescueOffscreen(); n > 0 {
					sw.c.Toast(fmt.Sprintf(tr.RescueDone, n))
				} else {
					sw.c.Toast(tr.RescueNone)
				}
			})
		})
	})
}

// stripPane sets the strips up. A floating strip that is away comes out for a
// moment while what it looks like is set, as it would not be seen otherwise.
func (sw *settingsWindow) stripPane(f form, tr *i18n.Strings) {
	def := settings.Default()
	px := dips(tr)
	// What changes how the strips look shows them as it does.
	show := func() {
		sw.apply()
		sw.a.showStrips()
	}
	mode := mirrorOf(sw, &sw.s.Mode, func() int {
		if sw.s.Mode == settings.Floating {
			return 1
		}
		return 0
	})
	f.section("", func() {
		f.row(tr.Mode, tr.ModeDesc, func() {
			segmented(mode, func(mode int) {
				sw.s.Mode = settings.Fixed
				if mode == 1 {
					sw.s.Mode = settings.Floating
				}
				sw.apply()
			}, tr.Fixed, tr.Floating)
		}, option{tr.Fixed, tr.FixedDesc, func() bool { return mode.Get() == 0 }},
			option{tr.Floating, tr.FloatingDesc, func() bool { return mode.Get() == 1 }})
		// A fixed strip never hides: the row is dim then.
		floating := f
		floating.needs = mirrorOf(sw, "floating", func() bool { return sw.s.Mode == settings.Floating })
		floating.row(tr.AutoHideSidebar, tr.AutoHideSidebarDesc, func() {
			floating.toggle(&sw.s.AutoHideSidebar, tr.AutoHideSidebar)
		})
		floating.row(tr.EdgeOnly, tr.EdgeOnlyDesc, func() {
			floating.toggle(&sw.s.EdgeOnly, tr.EdgeOnly)
		})
		f.row(tr.Width, "", func() {
			f.slider(&sw.s.Width, settings.MinWidth, settings.MaxWidth, 0, def.Width, px, func() {
				// Rounded now, as it is applied only once it rests.
				sw.s = sw.s.Normalize()
				// Reserving the band on every step makes the shell
				// shuffle the desktop around; apply once it rests.
				if sw.widthTimer != nil {
					sw.widthTimer.Stop()
				}
				sw.widthTimer = sw.later(180*time.Millisecond, show)
			})
		})
	})
	f.section(tr.Cards, func() {
		f.row(tr.Spacing, "", func() {
			f.slider(&sw.s.Spacing, 0, settings.MaxSpacing, 0, def.Spacing, px, show)
		})
		f.row(tr.CardsAt, tr.CardsAtTip, func() {
			f.slider(&sw.s.CardsAt, settings.MinCardsAt, settings.MaxCardsAt, 0, def.CardsAt, percent, show)
		},
			option{label: tr.CardsAtMid, text: tr.CardsAtMidDesc},
			option{label: tr.CardsAtDown, text: tr.CardsAtDownDesc},
			option{label: tr.CardsAtUp, text: tr.CardsAtUpDesc},
			option{label: tr.CardsAtList, text: tr.CardsAtListDesc},
			option{label: tr.CardsAtCrowd, text: tr.CardsAtCrowdDesc})
		f.row(tr.IconSize, "", func() {
			f.slider(&sw.s.IconScale, settings.MinIconScale, settings.MaxIconScale, 0, def.IconScale, percent, show)
		})
		steps := func(v float64) string {
			if n := int(math.Round(v)); n > 0 {
				return fmt.Sprint(n)
			}
			return tr.TiltOff
		}
		f.row(tr.Tilt, tr.TiltDesc, func() {
			// A card as the strip turns it, which shows the setting even
			// where no strip has a card to show it. It is drawn turned by
			// hand: MyGo loses elements in perspective this far from the
			// left of a window.
			tilt := ui.NewSignal(sw.s.Tilt)
			deg := ui.AnimateTo(func() float32 {
				rest, _ := cardTilts(tilt.Get())
				return rest
			}, cardTurn)
			var preview ui.Element
			preview = ui.Box().Style(style.Width(40), style.Height(30), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
				rx, rh := turnedCard(r.W, r.H, deg.Peek(), 120)
				mid := r.Y + r.H/2
				band := float32(6)
				face := new(ui.Path).MoveTo(r.X, r.Y).LineTo(r.X+rx, mid-rh).LineTo(r.X+rx, mid+rh).LineTo(r.X, r.Y+r.H).Close()
				bar := new(ui.Path).MoveTo(r.X, r.Y).LineTo(r.X+rx, mid-rh).LineTo(r.X+rx, mid-rh+band*rh*2/r.H).LineTo(r.X, r.Y+band).Close()
				p.FillPath(face, style.Palette.Accent.Alpha(0.12))
				p.FillPath(bar, style.Palette.Accent.Alpha(0.45))
				p.StrokePath(face, 1, style.Palette.Accent.Alpha(0.7))
			})
			ui.Effect(func() {
				deg.Get()
				preview.Repaint()
			})
			// The slider slides between the whole steps of the setting.
			v := float64(sw.s.Tilt)
			f.slider(&v, 0, settings.MaxTilt, 1, settings.DefaultTilt, steps, func() {
				if n := int(math.Round(v)); n != sw.s.Tilt {
					sw.s.Tilt = n
					tilt.Set(n)
					show()
				}
			})
		})
	})
	// What the strip shows besides the cards: the windows on the stage,
	// which card is the stage last left, and the stage's own.
	f.section(tr.StripShows, func() {
		f.row(tr.StageList, tr.StageListDesc, func() { f.toggleThen(&sw.s.StageList, tr.StageList, show) })
		f.row(tr.MarkPrevious, tr.MarkPreviousDesc, func() { f.toggleThen(&sw.s.MarkPrevious, tr.MarkPrevious, show) })
		// The stage's own card, listed in its slot, as a ghost.
		f.row(tr.AllStages, "", func() { f.toggleThen(&sw.s.AllStages, tr.AllStages, show) })
		f.child(&sw.s.AllStages, tr.Opacity, "", "", func(f form) {
			f.slider(&sw.s.StagedOpacity, settings.MinStagedOpacity, settings.MaxStagedOpacity, 0, def.StagedOpacity, percent, show)
		})
		f.child(&sw.s.AllStages, tr.Grayscale, "", "", func(f form) {
			f.slider(&sw.s.StagedGray, 0, 1, 0, def.StagedGray, percent, show)
		})
		back := func(v float64) string {
			if math.Round(v) == 0 {
				return tr.StagedBackOff
			}
			return fmt.Sprintf(tr.Seconds, math.Round(v))
		}
		f.child(&sw.s.AllStages, tr.StagedBack, tr.StagedBackDesc, "", func(f form) {
			f.slider(&sw.s.StagedBack, 0, settings.MaxStagedBack, 0, def.StagedBack, back, sw.apply)
		})
	})
}

// overviewPane sets the three ways into the overview of every window: the
// keys first, as they need no button to be found, then the panel at the
// bottom of the strip and the button over the corner, and the color both
// buttons light up in.
func (sw *settingsWindow) overviewPane(f form, tr *i18n.Strings) {
	f.section("", func() {
		f.row(tr.WinTab, tr.WinTabDesc, func() { f.toggle(&sw.s.WinTab, tr.WinTab) })
	})
	sw.panelSection(f, tr)
	sw.cornerSection(f, tr)
	sw.highlightRow(f, tr)
}

// panelSection sizes the overview's panel. The strips show it while it is
// sized, as it is hidden till the pointer comes near.
func (sw *settingsWindow) panelSection(f form, tr *i18n.Strings) {
	def := settings.Default()
	show := func() {
		sw.a.showPanel()
		sw.apply()
	}
	f.group(tr.OverviewPanel, &tip{lead: tr.OverviewPanelDesc}, func() {
		f.row(tr.Width, "", func() {
			f.slider(&sw.s.PanelWidth, settings.MinPanelWidth, settings.MaxPanelWidth, 0, def.PanelWidth, percent, show)
		})
		f.row(tr.Height, "", func() {
			f.slider(&sw.s.PanelHeight, settings.MinPanelHeight, settings.MaxPanelHeight, 0, def.PanelHeight, dips(tr), show)
		})
		// How much of what is behind the panel shows through it, and how
		// blurred, as the corner button joined to it shows it too.
		f.row(tr.Opacity, "", func() {
			f.slider(&sw.s.PanelOpacity, settings.MinPanelOpacity, settings.MaxPanelOpacity, 0, def.PanelOpacity, percent, show)
		})
		blur := func(v float64) string {
			if v == 0 {
				return tr.BlurOff
			}
			return fmt.Sprintf(tr.WidthValue, v)
		}
		f.row(tr.Blur, "", func() {
			f.slider(&sw.s.PanelBlur, 0, settings.MaxPanelBlur, 0, def.PanelBlur, blur, show)
		})
	})
}

// cornerSection sizes the button over a display's bottom-left corner, which
// opens the same overview wherever a centered taskbar leaves the corner
// empty. The button shows while it is sized, as it is hidden till the
// pointer comes near.
func (sw *settingsWindow) cornerSection(f form, tr *i18n.Strings) {
	def := settings.Default()
	f.group(tr.OverviewCorner, &tip{lead: tr.OverviewCornerDesc}, func() {
		f.row(tr.Width, "", func() {
			f.slider(&sw.s.CornerWidth, settings.MinCornerWidth, settings.MaxCornerWidth, 0, def.CornerWidth, dips(tr), sw.apply)
		})
	})
}

// accents are the colors the overview's panel and corner button may take
// under the pointer, with their names. The first is the setting's default,
// the blue the overview rings with.
var accents = []struct {
	value string
	color style.Color
	name  func(*i18n.Strings) string
}{
	{settings.AccentDefault, style.RGBA(10, 132, 255, 1), func(tr *i18n.Strings) string { return tr.HighlightBlue }},
	{"#bf5af2", style.RGBA(191, 90, 242, 1), func(tr *i18n.Strings) string { return tr.HighlightPurple }},
	{"#ff375f", style.RGBA(255, 55, 95, 1), func(tr *i18n.Strings) string { return tr.HighlightPink }},
	{"#ff453a", style.RGBA(255, 69, 58, 1), func(tr *i18n.Strings) string { return tr.HighlightRed }},
	{"#ff9f0a", style.RGBA(255, 159, 10, 1), func(tr *i18n.Strings) string { return tr.HighlightOrange }},
	{"#30d158", style.RGBA(48, 209, 88, 1), func(tr *i18n.Strings) string { return tr.HighlightGreen }},
}

// highlightRow picks the color of the borders the buttons of the overview
// show under the pointer, or none, which keeps the borders they had.
func (sw *settingsWindow) highlightRow(f form, tr *i18n.Strings) {
	// A swatch is the color itself, ringed while it is the one chosen: the
	// ring moves as another is clicked, the swatches staying.
	accent := mirrorOf(sw, &sw.s.Accent, func() string { return sw.s.Accent })
	plain := style.Of(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	chosen := style.Of(style.BorderWidth(2), style.BorderColor(style.Palette.Text))
	swatch := func(value string, col style.Color, name string) ui.Element {
		ring := style.Dynamic(func() style.Attr {
			if accent.Get() == value {
				return chosen
			}
			return plain
		})
		return ui.Box().Style(style.Width(20), style.Height(20), style.Radius(5), style.Background(col),
			style.Cursor(style.CursorPointer), ring).Tooltip(name).Label(name).OnClick(func() {
			sw.s.Accent = value
			sw.apply()
		})
	}
	f.section("", func() {
		f.row(tr.Highlight, tr.HighlightDesc, func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				// None keeps the plain borders, which the mark says.
				swatch(settings.AccentNone, style.Palette.Surface, tr.HighlightNone).Draw(func(p *ui.Painter, r ui.Rect) {
					p.StrokePath(new(ui.Path).MoveTo(r.X+4, r.Y+4).LineTo(r.X+r.W-4, r.Y+r.H-4), 1.5, style.Palette.TextMuted)
				})
				for _, a := range accents {
					swatch(a.value, a.color, a.name(tr))
				}
			})
		})
	})
}

func (sw *settingsWindow) stagePane(f form, tr *i18n.Strings) {
	def := settings.Default()
	f.section("", func() {
		f.row(tr.HideInactive, tr.HideInactiveDesc, func() { f.toggle(&sw.s.HideInactive, tr.HideInactive) })
		// While windows are not hidden, the rows under it say so rather
		// than what they do.
		f.child(&sw.s.HideInactive, tr.ClickDesktop, tr.ClickDesktopDesc, tr.ClickDesktopNeedsHide, func(f form) {
			f.toggle(&sw.s.ClickDesktopClears, tr.ClickDesktop)
		})
		f.child(&sw.s.HideInactive, tr.MinimizeToStrip, tr.MinimizeToStripDesc, tr.ClickDesktopNeedsHide, func(f form) {
			f.toggle(&sw.s.MinimizeToStrip, tr.MinimizeToStrip)
		})
	})
	f.section(tr.Grouping, func() {
		f.row(tr.SplitWindows, tr.SplitWindowsDesc, func() { f.toggle(&sw.s.SplitWindows, tr.SplitWindows) })
	})
	// The apps whose windows share a card all the same.
	sw.apps(f, tr, appList{
		title: tr.KeepTogether,
		tip:   &tip{lead: tr.KeepTogetherTip},
		list:  &sw.s.KeepTogether,
		empty: tr.KeepTogetherEmpty,
		has:   func(exe string) bool { return sw.s.KeptTogether(exe) },
		add:   func(exe string) { sw.s = sw.s.WithKeepTogether(exe, true) },
	})
	quality := mirrorOf(sw, &sw.s.Quality, func() int { return slices.Index(qualities, sw.s.Quality) })
	chosen := func(q int) func() bool { return func() bool { return quality.Get() == q } }
	f.section(tr.Animation, func() {
		f.row(tr.FlightSpeed, tr.FlightSpeedDesc, func() {
			times := func(v float64) string { return fmt.Sprintf("%.1f×", v) }
			f.slider(&sw.s.FlightSpeed, settings.MinFlightSpeed, settings.MaxFlightSpeed, 0, def.FlightSpeed, times, sw.apply)
		})
		f.row(tr.Quality, tr.QualityDesc, func() {
			segmented(quality, func(q int) {
				sw.s.Quality = qualities[q]
				sw.apply()
			}, tr.Low, tr.Medium, tr.High)
		}, option{tr.Low, tr.LowDesc, chosen(0)}, option{tr.Medium, tr.MediumDesc, chosen(1)}, option{tr.High, tr.HighDesc, chosen(2)})
		f.row(tr.LightFlights, tr.LightFlightsDesc, func() { f.toggle(&sw.s.LightFlights, tr.LightFlights) })
		f.row(tr.LiveFlights, tr.LiveFlightsDesc, func() { f.toggle(&sw.s.LiveFlights, tr.LiveFlights) })
	})
}

// appItem is an entry of a list of apps, as the companions, as the list
// shows it: the app's name and icon when one of its windows is open, else
// what the entry says.
type appItem struct {
	entry, name, detail string
	icon                *ui.Bitmap
}

func (sw *settingsWindow) appItems(entries []string, tr *i18n.Strings) []appItem {
	running := sw.running()
	var out []appItem
	for _, e := range entries {
		it := appItem{entry: e}
		byPath := strings.ContainsAny(e, `\/`)
		if byPath {
			it.name, it.detail = strings.TrimSuffix(filepath.Base(e), ".exe"), e
			if sw.fileIcons == nil {
				sw.fileIcons = map[string]*ui.Bitmap{}
			}
			if b, ok := sw.fileIcons[e]; ok {
				it.icon = b
			} else if img := winapi.FileIcon(e, 64); img != nil {
				it.icon = ui.NewBitmap(trimIcon(img))
				sw.fileIcons[e] = it.icon
			} else {
				sw.fileIcons[e] = nil
			}
		} else {
			it.name, it.detail = e, fmt.Sprintf(tr.CompanionByName, e)
		}
		for _, g := range running {
			if w := g.front(); settings.CompanionMatches(e, w.Exe) {
				it.name, it.icon = g.name, sw.a.media.icon(w)
				break
			}
		}
		out = append(out, it)
	}
	return out
}

// appList is a list of apps the settings keep, as the companions.
type appList struct {
	title string
	tip   *tip
	list  *[]string             // the setting, a field of sw.s
	empty string                // shown when there are none
	has   func(exe string) bool // whether the app of an executable is listed
	add   func(exe string)
}

// apps shows a list of apps to remove them from, and adds to it from the
// apps at hand or from a file, rather than have their executables typed.
// The button that adds one is at the head of the list, where the eye is
// when the list is empty or long.
func (sw *settingsWindow) apps(f form, tr *i18n.Strings, l appList) {
	add := func() {
		ui.MenuButton(tr.AddCompanion, func(m *ui.Menu) {
			for _, g := range sw.running() {
				if exe := g.front().Exe; !l.has(exe) {
					m.Item(g.name).OnClick(func() {
						l.add(exe)
						sw.apply()
					})
				}
			}
			m.Separator()
			m.Item(tr.Browse).OnClick(func() { sw.browse(tr, l.add) })
		})
	}
	// The rows are made anew as the list changes, and only they: the
	// button that adds to it, at the head, stays.
	listed := mirrorOf(sw, l.list, func() string { return strings.Join(*l.list, "\x00") })
	f.group(l.title, l.tip, func() {
		ui.DynamicOn(listed.Get, func(string) { sw.appRows(l, tr) })
	}, add)
}

// appRows lists the apps of l, each with the button that removes it.
func (sw *settingsWindow) appRows(l appList, tr *i18n.Strings) {
	items := sw.appItems(*l.list, tr)
	if len(items) == 0 {
		ui.Text(l.empty).Style(style.FontSize(12), muted, style.Padding(14, rowPadX))
	}
	for _, it := range items {
		ui.Row().Style(style.Padding(7, rowPadX), style.Gap(10), style.Align(style.Center)).Children(func() {
			if it.icon != nil {
				ui.Image(it.icon).Style(style.Width(24), style.Height(24))
			} else {
				ui.Box().Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					ui.Icon(appIcon).Style(style.FontSize(20), muted)
				})
			}
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
				ui.Text(it.name).Style(singleRow)
				ui.Text(it.detail).Style(style.FontSize(12), muted, singleRow).Tooltip(it.detail)
			})
			ui.Button("").Label(tr.Remove).Tooltip(tr.Remove).OnClick(func() {
				*l.list = slices.DeleteFunc(slices.Clone(*l.list), func(x string) bool { return x == it.entry })
				sw.apply()
			}).Children(func() { ui.Icon(removeIcon).Style(style.FontSize(14)) })
		})
	}
}

// companionsPane lists the companions.
func (sw *settingsWindow) companionsPane(f form, tr *i18n.Strings) {
	lead := tr.CompanionTip
	if k := shortcutOf(sw.s.ExceptionKey); !k.IsZero() {
		lead += fmt.Sprintf(tr.CompanionKeyTip, k)
	}
	sw.apps(f, tr, appList{
		title: tr.CompanionLabel,
		tip:   &tip{lead: lead},
		list:  &sw.s.Companions,
		empty: tr.CompanionsEmpty,
		has:   func(exe string) bool { return sw.s.Companion(exe) },
		add:   func(exe string) { sw.s = sw.s.WithCompanion(exe, true) },
	})
}

// shortcutOf reads a shortcut as the settings keep it; one that cannot be
// read, as a file edited by hand may have, is none.
func shortcutOf(key string) ui.KeyShortcut {
	k, _ := ui.ParseKeyShortcut(key)
	return k
}

// everyday reports whether nearly every app has shortcut k for itself, as
// copying: taken from them all, the user would hardly know what broke.
func everyday(k ui.KeyShortcut) bool {
	switch k.Mods {
	case ui.Ctrl:
		return slices.Contains([]ui.Key{ui.KeyA, ui.KeyC, ui.KeyF, ui.KeyS, ui.KeyV, ui.KeyX, ui.KeyY, ui.KeyZ}, k.Key)
	case ui.Alt:
		return k.Key == ui.KeyF4
	}
	return false
}

// shortcutsPane sets the shortcuts that work whatever app is in front: a
// click on one records another, its button takes it away, and the one
// beside it brings back the default.
func (sw *settingsWindow) shortcutsPane(f form, tr *i18n.Strings) {
	f.section("", func() {
		f.row(tr.ExceptionKey, tr.ExceptionKeyDesc, func() {
			key := mirrorOf(sw, &sw.s.ExceptionKey, func() ui.KeyShortcut { return shortcutOf(sw.s.ExceptionKey) })
			set := func(k string) {
				sw.s.ExceptionKey = k
				sw.apply()
			}
			// Another program may have had it first, as the app started.
			taken := func() bool {
				sw.news.Get()
				return sw.a.exceptionKeyTaken
			}
			field := func() {
				rec := ui.ShortcutRecorder(key).Label(tr.ExceptionKey).Placeholder(tr.ShortcutNone).
					Validate(func(k ui.KeyShortcut) error {
						switch {
						case everyday(k):
							return errors.New(tr.ShortcutEveryday)
						case !sw.keyFree(k.Accelerator()):
							return errors.New(tr.ShortcutTaken)
						}
						return nil
					}).
					OnRecording(func(on bool) {
						sw.recordKey(on)
						sw.redraw()
					})
				rec.OnChange(func() { set(key.Peek().Accelerator()) })
				rec.Style(style.Width(200))
			}
			ui.Column().Style(style.NoShrink(true), style.Gap(4)).Children(func() {
				field()
				ui.Show(taken, func() {
					ui.Text(tr.ShortcutTaken).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.AlignSelf(style.Center), singleRow)
				})
			})
			// In a window too narrow for its words, the button is an icon.
			size := sw.c.Size()
			ui.DynamicOn(func() bool { return size.Get().Width < compactBelow }, func(narrow bool) {
				words := tr.RestoreDefault
				if narrow {
					words = ""
				}
				b := ui.Button(words).Label(tr.RestoreDefault).Disabled(func() bool { return key.Get() == shortcutOf(settings.DefaultExceptionKey) }).
					OnClick(func() { set(settings.DefaultExceptionKey) })
				b.Style(style.NoShrink(true))
				if narrow {
					b.Tooltip(tr.RestoreDefault).Children(func() { ui.Icon(restoreIcon).Style(style.FontSize(14)) })
				}
			})
		})
	})
}

// browse adds the program chosen in a file dialog, by its name, as the
// menus add apps: every copy of it is one.
func (sw *settingsWindow) browse(tr *i18n.Strings, add func(exe string)) {
	opts := mygo.OpenDialogOptions{Parent: sw.win, Title: tr.AddCompanion, Filters: []mygo.FileFilter{{Name: tr.Programs, Extensions: []string{"exe"}}}}
	go func() {
		paths, err := mygo.Dialog.Open(opts)
		if err != nil || len(paths) == 0 {
			return
		}
		sw.win.Update(func() {
			add(paths[0])
			sw.apply()
		})
	}()
}

// releaseLine is what the about pane says of the last check for updates:
// whether checks are on, the newer release if there is one, whether the
// last check could not tell, and the latest version it found.
type releaseLine struct {
	checks, unknown bool
	newer           update.Release
	published       string
}

// release is the about pane's line as the app's state has it now, and
// follows it (redraw, sync).
func (sw *settingsWindow) release() releaseLine {
	sw.news.Get()
	a := sw.a
	k := releaseLine{checks: a.settings.CheckUpdates, unknown: a.unchecked(), published: a.published.Version}
	if r, ok := a.newer(); ok {
		k.newer = r
	}
	return k
}

// aboutPane is the app's own page, as the About window of a Mac app: who
// it is, which version, and where it lives.
func (sw *settingsWindow) aboutPane(f form, tr *i18n.Strings) {
	small := style.FontSize(12)
	ui.Column().Style(style.Align(style.Center), style.Gap(4), style.Margin(20, 0, 8, 0)).Children(func() {
		if sw.icon0 != nil {
			ui.Image(sw.icon0).Style(style.Width(64), style.Height(64), style.Margin(0, 0, 6, 0))
		}
		ui.Text(tr.AppName).Style(style.FontSize(20), style.FontWeight(style.Bold))
		ui.Text(tr.Tagline).Style(muted, style.TextAlign(style.Center))
		ui.Textf(tr.Version, mygo.App.Version()).Style(small, muted, style.Margin(6, 0, 0, 0))
		// The version released last, as the last check found it: with a
		// red dot and the way to it when it is newer than the one running,
		// and with a way to ask again now rather than at the next check.
		// Nothing of it shows while checks are off. The line is made anew
		// as what it says changes, not as a check merely starts or ends.
		ui.DynamicOn(sw.release, func(k releaseLine) {
			if !k.checks {
				return
			}
			ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				if k.newer.Version != "" {
					ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(uiDotColor))
					ui.Textf(tr.LatestVersion, k.newer.Version).Style(small)
					ui.Link(tr.Download, k.newer.URL).Style(small, style.Margin(0, 0, 0, 4))
				} else if k.unknown {
					ui.Text(tr.UpdateUnknown).Style(small, muted)
					ui.Link(tr.SeeReleases, update.ReleasesURL).Style(small)
				} else if k.published != "" {
					ui.Textf(tr.LatestVersion, k.published).Style(small, muted)
				}
				// A check on its way is not asked for twice: the button
				// greys out until it comes back.
				checking := func() bool {
					sw.news.Get()
					return sw.a.checking
				}
				ui.Button("").Label(tr.CheckNow).Tooltip(tr.CheckNow).Disabled(checking).OnClick(sw.a.checkUpdate).Children(func() {
					ui.Icon(refreshIcon).Style(style.FontSize(14), muted)
				})
			})
		})
		ui.Row().Style(style.Gap(16), style.Margin(10, 0, 0, 0)).Children(func() {
			ui.Link(tr.Website, repo)
			ui.Link(tr.Issues, repo+"/issues")
		})
		ui.Text(tr.Privacy).Style(small, muted, style.Margin(16, 0, 0, 0))
		ui.Row().Style(style.Gap(6)).Children(func() {
			ui.Text(tr.Copyright).Style(small, muted)
			ui.Link(tr.License, repo+"/blob/main/LICENSE").Style(small)
		})
	})
	f.section("", func() {
		f.row(tr.CheckUpdates, tr.CheckUpdatesDesc, func() { f.toggle(&sw.s.CheckUpdates, tr.CheckUpdates) })
	})
}

// identifyDisplays shows each display's number in its middle for a moment,
// as Windows' display settings do, to tell "Display 2" from the others.
func (a *App) identifyDisplays() {
	const size, shown = 140, 2 * time.Second
	for i, d := range a.displays {
		n := fmt.Sprint(i + 1)
		win := mygo.NewFlyout(mygo.FlyoutOptions{Tray: a.tray, Hidden: true, Width: size, Height: size, Shadow: true, Content: ui.View(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(n).Style(style.FontSize(88), style.FontWeight(style.Bold))
			})
		})})
		// The flyout shows by its tray icon; then it goes to the middle of
		// its display, in the display's pixels.
		win.ShowInactive()
		m, px := d.mon.Monitor, int32(math.Round(size*d.mon.Scale()))
		winapi.SetWindowPos(winapi.HWND(win.NativeHandle()), winapi.HwndTopmost, m.Left+(m.W()-px)/2, m.Top+(m.H()-px)/2, px, px, winapi.SwpNoActivate)
		after(shown, win.Destroy)
	}
}
