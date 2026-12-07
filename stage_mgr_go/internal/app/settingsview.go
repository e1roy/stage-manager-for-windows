package app

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
type settingsWindow struct {
	a       *App
	win     *mygo.Window
	s       settings.Settings
	mode    int
	quality int
	// tab is the pane shown, an index into settingsIcons.
	tab int
	// tilt is the tilt as its slider sets it, which slides between the
	// whole steps of the setting. The other sliders set their settings
	// in s, which apply rounds as the settings keep them.
	tilt  float64
	login bool
	icon0 *ui.Bitmap
	// fileIcons are the icons of the companions listed by path, by path.
	fileIcons map[string]*ui.Bitmap
	// notice is shown as a toast in the next frame.
	notice string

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
	sw := &settingsWindow{a: a}
	sw.load()
	if a.trayIcon != nil {
		sw.icon0, _ = ui.DecodeBitmap(a.trayIcon)
	}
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
		sw.win.Update(func() { sw.login = on })
	}()
}

func (sw *settingsWindow) load() {
	sw.s = sw.a.settings.Clone()
	sw.mode = 0
	if sw.s.Mode == settings.Floating {
		sw.mode = 1
	}
	sw.quality = slices.Index(qualities, sw.s.Quality)
	sw.tilt = float64(sw.s.Tilt)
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
	return out
}

// minSettingsHeight keeps the window tall enough for the toolbar and a
// few rows.
const minSettingsHeight = 420

// qualities are the choices of the quality control, in its order.
var qualities = []settings.Quality{settings.Low, settings.Medium, settings.High}

const repo = update.Repo

func (sw *settingsWindow) apply() {
	sw.a.applySettings(sw.s)
	sw.s = sw.a.settings.Clone()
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
	lineIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 7.5v.01"/>`),
}

// The panes' indexes in settingsIcons. The overview's has its own pane, as
// the three ways into it and the looks of its buttons made the strip's
// pane the longest by far.
const (
	overviewTab = 3
	aboutTab    = 5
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

// lineIcon makes a 24×24 outline icon of the shapes in body.
func lineIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

// form lays out the rows of a pane as Windows' Settings does: groups of
// rows on cards, each row a title, a description and a control.
type form struct {
	t    *ui.Theme
	card style.Color
	// disabled turns off the controls of a row that only applies while a
	// switch above it is on, as child hands the form to them.
	disabled bool
}

// option is a line of a row's tip that explains one of its choices, set
// apart so that a row of several reads at a glance; on marks the one
// chosen. Without a label it is a line of its own.
type option struct {
	label, text string
	on          bool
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
			ui.Row().Style(style.Grow(1), style.Shrink(1)).Children(func() { f.title(title, f.t.Text, true, tp) })
			for _, fn := range trailing {
				fn()
			}
		})
	}
	// TODO(mygo 1.0): .Background(f.card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(f.t.Border.Alpha(0.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Background(f.card), style.Radius(8), style.BorderWidth(1), style.BorderColor(f.t.Border.Alpha(0.6))).Dividers(style.Rule{Width: 1, Color: f.t.Border.Alpha(0.5)}).Children(rows)
}

// row is a setting: its title, and its control at the end. What it does,
// desc, and what each of its choices means, opts, go in the tip of an info
// mark after the title rather than under it: every row is one line, so a
// pane reads as a list of titles and controls in two even columns, and
// the words are there for one who wants them.
func (f form) row(title, desc string, control func(), opts ...option) {
	f.rowAt(false, title, "", explain(desc, opts), control)
}

// tip is what an info mark explains: a line saying what the setting is,
// then its points, each a label and what it means.
type tip struct {
	lead   string
	points []option
}

// explain is the tip of a row of desc and opts, or nil without either.
func explain(desc string, opts []option) *tip {
	if desc == "" && len(opts) == 0 {
		return nil
	}
	return &tip{desc, opts}
}

// child is a row of a setting that only applies while the one above it is
// on, dimmed while it is off, and its control is handed the form, disabled
// then. It keeps the left edge every row's text shares rather than indent
// under it.
func (f form) child(on bool, title, desc string, control func(form)) {
	f.disabled = !on
	f.rowAt(!on, title, "", explain(desc, nil), func() { control(f) })
}

// rowH is the height of every row, which lines them all up whether their
// control is a switch, a slider or a list.
const rowH = 48

// rowAt lays out every row: dim while it does not apply, with sub, if any, a
// line under its title that tells which thing it is, such as a display's
// size, rather than what the setting does, and the info mark of tip.
func (f form) rowAt(dim bool, title, sub string, tip *tip, control func()) {
	t := f.t
	fg := t.Text
	if dim {
		fg = t.TextMuted
	}
	ui.Row().Style(style.Padding(6, rowPadX), style.Gap(16), style.Align(style.Center), style.MinHeight(rowH)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(1)).Children(func() {
			f.title(title, fg, false, tip)
			if sub != "" {
				// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(sub).Style(style.FontSize(12), style.TextColor(t.TextMuted), style.SingleLine(true))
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
// chosen in the accent.
func (f form) title(title string, fg style.Color, bold bool, tp *tip) {
	t := f.t
	mark := ui.Row().Style(style.AlignSelf(style.Start), style.Align(style.Center), style.Gap(6), style.Shrink(1))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	over := tp != nil && mark.Hovered()
	mark.Children(func() {
		txt := ui.Text(title).Style(style.TextColor(fg), style.Shrink(1))
		if bold {
			// TODO(mygo 1.0): .Bold is an attribute now: put s.Bold(…) in the element's Style, given a signal or a function of the state
			txt.Bold()
		}
		if tp == nil {
			return
		}
		ic := t.TextMuted
		if over {
			ic = t.Accent
		}
		// TODO(mygo 1.0): .TextColor(ic) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(infoIcon).Style(style.FontSize(14), style.TextColor(ic), style.NoShrink(true))
	})
	if tp == nil {
		return
	}
	// TODO(mygo 1.0): ui.TooltipBase takes the tip's text in 1.0, which also names the anchor for assistive technology: ui.TooltipBase(anchor, text, fn)
	ui.TooltipBase(mark, func(el ui.Element) {
		el.AttachTo(mark, style.AnchorTopLeft, style.AnchorBottomLeft).Margin(6, 0, 0, -8)
		el.Width(340).Padding(10, 12).Radius(8).Background(t.Surface).Border(1, t.Border).
			Shadow(0, 4, 16, 0, style.RGBA(0, 0, 0, 0.18)).TextColor(t.Text).FontSize(12)
		el.Children(func() {
			ui.Column().Style(style.Gap(8)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if tp.lead != "" {
					ui.Text(tp.lead)
				}
				if len(tp.points) == 0 {
					return
				}
				ui.Box().Style(style.Columns(style.Tracks(style.FitContent(), style.Fr(1))), style.GapX(12), style.GapY(6)).Children(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, p := range tp.points {
						if p.label == "" {
							// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(p.text).Style(style.TextColor(t.TextMuted), style.ColumnSpan(-1))
							continue
						}
						fg := t.Text
						if p.on {
							fg = t.Accent
						}
						// TODO(mygo 1.0): .TextColor(fg) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(p.label).Style(style.FontWeight(style.Bold), style.TextColor(fg))
						// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(p.text).Style(style.TextColor(t.TextMuted))
					}
				})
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
// writes a value as the row shows it. It reports a change of *v.
func (f form) slider(tr *i18n.Strings, v *float64, lo, hi, step, def float64, label func(float64) string) bool {
	t := f.t
	changed := false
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
			s = ui.StepSlider(v, lo, hi, step)
		} else {
			s = ui.Slider(v, lo, hi)
		}
		changed = s.Width(sliderWidth).Disabled(f.disabled).Changed()
		ui.Box().Style(style.Width(sliderWidth), style.Height(8)).Children(func() {
			x := sliderInset + float32((def-lo)/(hi-lo))*(sliderWidth-2*sliderInset)
			// TODO(mygo 1.0): .Left(x - 6) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			mark := ui.Box().Style(style.Position(style.Absolute), style.Left(x-6), style.Top(0)).Size(12, 8).Tooltip(fmt.Sprintf(tr.DefaultValue, label(def)))
			at := math.Abs(*v-def) < (hi-lo)/200
			fg := t.TextMuted
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			switch {
			case mark.Hovered():
				fg = t.Text
			case at:
				fg = t.Accent
			}
			mark.Draw(func(p *ui.Painter, r ui.Rect) {
				cx := r.X + r.W/2
				p.FillPath(new(ui.Path).MoveTo(cx, r.Y+1).LineTo(cx+4, r.Y+7).LineTo(cx-4, r.Y+7).Close(), fg)
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if mark.Clicked() && !at && !f.disabled {
				*v, changed = def, true
			}
		})
	})
	// Right-aligned, the value ends where the switches of other rows do.
	// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(label(*v)).Style(style.FontSize(12), style.TextColor(t.TextMuted), style.Width(72), style.NoShrink(true), style.SingleLine(true), style.TextAlign(style.End))
	return changed
}

func (sw *settingsWindow) view() {
	// Smaller text and tighter controls than MyGo's defaults, as the
	// window is a list of many rows to scan rather than a page to read.
	c := ui.Current()
	th := *c.Theme()
	th.FontSize, th.Spacing = 13, 3.5
	c.SetTheme(&th)
	t, tr := c.Theme(), sw.a.tr()
	if sw.notice != "" {
		c.Toast(sw.notice)
		sw.notice = ""
	}
	// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if c.Vibrancy() {
		c.Root().Style(style.Background(style.Transparent))
	}
	f := form{t: t, card: style.Palette.Surface}
	// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if c.Vibrancy() {
		f.card = style.RGBA(255, 255, 255, 0.72)
		if t.Dark {
			f.card = style.RGBA(255, 255, 255, 0.055)
		}
	}

	names := []string{tr.TabGeneral, tr.TabStrip, tr.TabStage, tr.TabOverview, tr.TabCompanions, tr.TabAbout}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, _ := c.Size()
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch)).Children(func() {
		sw.nav(t, names, w < compactBelow)
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Justify(style.Start)).Children(func() {
			// The pane's name stays over it as it scrolls, which tells where
			// one is, and names its first card.
			ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(paneMaxWidth), style.Margin(0, style.AutoMargin), style.Padding(14, 20, 0, 20)).Children(func() {
				ui.Text(names[sw.tab]).Style(style.FontSize(18), style.FontWeight(style.Bold), style.SingleLine(true))
			})
			// Each pane keeps its own scroll position.
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(sw.tab)
			ui.ScrollView().Style(style.Grow(1)).Children(func() {
				ui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(paneMaxWidth), style.Margin(0, style.AutoMargin), style.Padding(0, 20, 20, 20), style.Gap(2)).Children(func() {
					switch sw.tab {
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
					case aboutTab:
						sw.aboutPane(f, tr)
					}
				})
			})
		})
	})
}

// nav lists the panes down the window's left side, as Windows' Settings
// does: an icon and a name each, the pane shown marked with the accent's
// bar. Every pane is a click away and the list stays put, rather than a
// toolbar that runs out of room; too narrow, it keeps the icons alone, with
// their names as tooltips.
func (sw *settingsWindow) nav(t *ui.Theme, names []string, compact bool) {
	width := float32(navWidth)
	if compact {
		width = navCompact
	}
	_, dot := sw.a.newer()
	// TODO(mygo 1.0): ui.TabsBase takes a signal in 1.0, not a pointer: keep sw.tab in a *ui.Signal and pass it
	tabs := ui.TabsBase(&sw.tab)
	tabs.List.Column().Justify(style.Start).AlignItems(style.Stretch).Width(width).Shrink(0).Gap(1).Padding(10, 6).Children(func() {
		for i, name := range names {
			// TODO(mygo 1.0): .Tab() takes no index in 1.0: the first call makes tab 0, the next tab 1, so call it in their order (it was i)
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .AlignItems is an attribute now: put s.AlignItems(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Row is an attribute now: put s.Row(…) in the element's Style, given a signal or a function of the state
			tab := tabs.Tab().Row().AlignItems(style.Center).Gap(10).Height(32).Padding(0, 10).Radius(5)
			if compact {
				tab.Justify(style.Center).Padding(0).Tooltip(name)
			}
			switch {
			case i == sw.tab:
				tab.Background(t.Text.Alpha(0.07))
			case tab.Hovered():
				tab.Background(t.Text.Alpha(0.04))
			}
			tab.Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if i == sw.tab {
					// TODO(mygo 1.0): .Background(t.Accent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(9), style.Radius(1.5), style.Background(t.Accent)).Size(3, 14)
				}
				ui.Box().Size(16, 16).Style(style.NoShrink(true)).Children(func() {
					// TODO(mygo 1.0): .TextColor(t.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(settingsIcons[i]).Style(style.FontSize(16), style.TextColor(t.Text))
					// A newer release puts the tray icon's red dot on the
					// about pane too.
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if dot && i == aboutTab && compact {
						ui.Box().Style(style.Position(style.Absolute), style.Top(-2), style.Right(-3), style.Radius(3.5), style.Background(uiDotColor)).Size(7, 7)
					}
				})
				if compact {
					return
				}
				ui.Text(name).Style(style.SingleLine(true), style.Grow(1), style.Shrink(1))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if dot && i == aboutTab {
					ui.Box().Size(8, 8).Style(style.NoShrink(true), style.Radius(4), style.Background(uiDotColor))
				}
			})
		}
	})
}

func (sw *settingsWindow) generalPane(f form, tr *i18n.Strings) {
	c := ui.Current()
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
			cur := names[max(slices.Index(langs, sw.s.Language), 0)]
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep cur in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Select(&cur, names).Style(style.Width(180)).Changed() {
				sw.s.Language = langs[max(slices.Index(names, cur), 0)]
				sw.apply()
			}
		})
		f.row(tr.LaunchAtLogin, tr.LaunchAtLoginDesc, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.login in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.login).Changed() {
				on, format := sw.login, tr.LaunchAtLoginError
				go func() {
					if err := mygo.App.SetOpenAtLogin(on); err != nil {
						msg := fmt.Sprintf(format, err)
						sw.win.Update(func() { sw.login, sw.notice = !on, msg })
					}
				}()
			}
		})
	})

	f.section(tr.Displays, func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, d := range sw.a.displays {
			m := d.mon
			desc := fmt.Sprintf(tr.DisplayDesc, m.Monitor.W(), m.Monitor.H(), m.Scale()*100)
			if m.Primary {
				desc += tr.DisplayPrimary
			}
			on := sw.s.DisplayEnabled(m.Device)
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key(m.Device)
			// Under its title, the display's size tells it from its
			// neighbors without pointing at each.
			f.rowAt(false, fmt.Sprintf(tr.Display, i+1), desc, nil, func() {
				// Which edge the strip keeps to, beside whether there is
				// one: a display whose neighbor is on its left may want it
				// on the right, away from where the pointer crosses over.
				side := 0
				if sw.s.SideOf(m.Device) == settings.Right {
					side = 1
				}
				// TODO(mygo 1.0): ui.Segmented takes a signal in 1.0, not a pointer: keep side in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Segmented(&side, tr.SideLeft, tr.SideRight).Key(m.Device + "/side").Disabled(!on).Changed() {
					if sw.s.Sides == nil {
						sw.s.Sides = map[string]settings.Side{}
					}
					sw.s.Sides[m.Device] = settings.Left
					if side == 1 {
						sw.s.Sides[m.Device] = settings.Right
					}
					sw.apply()
				}
				// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep on in a *ui.Signal and pass it
				// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if ui.Switch(&on).Key(m.Device).Changed() {
					if sw.s.Displays == nil {
						sw.s.Displays = map[string]bool{}
					}
					sw.s.Displays[m.Device] = on
					sw.apply()
				}
			})
		}
	}, func() {
		ui.Button(tr.Identify).OnClick(func() {
			sw.a.identifyDisplays()
		})
	})

	f.section(tr.Troubleshooting, func() {
		f.row(tr.Rescue, tr.RescueDesc, func() {
			ui.Button(tr.RescueButton).OnClick(func() {
				if n := sw.a.rescueOffscreen(); n > 0 {
					c.Toast(fmt.Sprintf(tr.RescueDone, n))
				} else {
					c.Toast(tr.RescueNone)
				}
			})
		})
	})
}

func (sw *settingsWindow) stripPane(f form, tr *i18n.Strings) {
	t, def := f.t, settings.Default()
	px := dips(tr)
	f.section("", func() {
		f.row(tr.Mode, tr.ModeDesc, func() {
			// TODO(mygo 1.0): ui.Segmented takes a signal in 1.0, not a pointer: keep sw.mode in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Segmented(&sw.mode, tr.Fixed, tr.Floating).Changed() {
				sw.s.Mode = settings.Fixed
				if sw.mode == 1 {
					sw.s.Mode = settings.Floating
				}
				sw.apply()
			}
		}, option{tr.Fixed, tr.FixedDesc, sw.mode == 0}, option{tr.Floating, tr.FloatingDesc, sw.mode == 1})
		f.row(tr.Width, "", func() {
			if f.slider(tr, &sw.s.Width, settings.MinWidth, settings.MaxWidth, 0, def.Width, px) {
				// Rounded now, as it is applied only once it rests.
				sw.s = sw.s.Normalize()
				// Reserving the band on every step makes the shell
				// shuffle the desktop around; apply once it rests.
				if sw.widthTimer != nil {
					sw.widthTimer.Stop()
				}
				sw.widthTimer = after(180*time.Millisecond, sw.apply)
			}
		})
	})
	f.section(tr.Cards, func() {
		f.row(tr.Spacing, "", func() {
			if f.slider(tr, &sw.s.Spacing, 0, settings.MaxSpacing, 0, def.Spacing, px) {
				sw.apply()
			}
		})
		f.row(tr.CardsAt, tr.CardsAtTip, func() {
			if f.slider(tr, &sw.s.CardsAt, settings.MinCardsAt, settings.MaxCardsAt, 0, def.CardsAt, percent) {
				sw.apply()
			}
		},
			option{label: tr.CardsAtMid, text: tr.CardsAtMidDesc},
			option{label: tr.CardsAtDown, text: tr.CardsAtDownDesc},
			option{label: tr.CardsAtUp, text: tr.CardsAtUpDesc},
			option{label: tr.CardsAtList, text: tr.CardsAtListDesc},
			option{label: tr.CardsAtCrowd, text: tr.CardsAtCrowdDesc})
		f.row(tr.IconSize, "", func() {
			if f.slider(tr, &sw.s.IconScale, settings.MinIconScale, settings.MaxIconScale, 0, def.IconScale, percent) {
				sw.apply()
			}
		})
		steps := func(v float64) string {
			if n := int(math.Round(v)); n > 0 {
				return fmt.Sprint(n)
			}
			return tr.TiltOff
		}
		f.row(tr.Tilt, tr.TiltDesc, func() {
			// A card as the strip turns it, which shows the setting even
			// while the strip is behind this window. It is drawn turned by
			// hand: MyGo loses elements in perspective this far from the
			// left of a window.
			rest, _ := cardTilts(sw.s.Tilt)
			preview := ui.Box().Size(40, 30).Style(style.NoShrink(true))
			// TODO(mygo 1.0): animations keyed on an element are gone: make an animated value once (ui.AnimateTo, ui.Spring) or animate the element's style with ui.Animate(…)
			deg := preview.AnimateTo("tilt", rest, ui.Snappy)
			preview.Draw(func(p *ui.Painter, r ui.Rect) {
				rx, rh := turnedCard(r.W, r.H, deg, 120)
				mid := r.Y + r.H/2
				band := float32(6)
				face := new(ui.Path).MoveTo(r.X, r.Y).LineTo(r.X+rx, mid-rh).LineTo(r.X+rx, mid+rh).LineTo(r.X, r.Y+r.H).Close()
				bar := new(ui.Path).MoveTo(r.X, r.Y).LineTo(r.X+rx, mid-rh).LineTo(r.X+rx, mid-rh+band*rh*2/r.H).LineTo(r.X, r.Y+band).Close()
				p.FillPath(face, t.Accent.Alpha(0.12))
				p.FillPath(bar, t.Accent.Alpha(0.45))
				p.StrokePath(face, 1, t.Accent.Alpha(0.7))
			})
			if f.slider(tr, &sw.tilt, 0, settings.MaxTilt, 1, settings.DefaultTilt, steps) {
				if n := int(math.Round(sw.tilt)); n != sw.s.Tilt {
					sw.s.Tilt = n
					sw.apply()
				}
			}
		})
	})
	// What the strip shows besides the cards: the windows on the stage,
	// which card is the stage last left, and the stage's own.
	f.section(tr.StripShows, func() {
		f.row(tr.StageList, tr.StageListDesc, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.StageList in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.StageList).Changed() {
				sw.apply()
			}
		})
		f.row(tr.MarkPrevious, tr.MarkPreviousDesc, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.MarkPrevious in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.MarkPrevious).Changed() {
				sw.apply()
			}
		})
		// The stage's own card, listed in its slot, as a ghost.
		f.row(tr.AllStages, "", func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.AllStages in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.AllStages).Changed() {
				sw.apply()
			}
		})
		f.child(sw.s.AllStages, tr.Opacity, "", func(f form) {
			if f.slider(tr, &sw.s.StagedOpacity, settings.MinStagedOpacity, settings.MaxStagedOpacity, 0, def.StagedOpacity, percent) {
				sw.apply()
			}
		})
		f.child(sw.s.AllStages, tr.Grayscale, "", func(f form) {
			if f.slider(tr, &sw.s.StagedGray, 0, 1, 0, def.StagedGray, percent) {
				sw.apply()
			}
		})
		back := func(v float64) string {
			if math.Round(v) == 0 {
				return tr.StagedBackOff
			}
			return fmt.Sprintf(tr.Seconds, math.Round(v))
		}
		f.child(sw.s.AllStages, tr.StagedBack, tr.StagedBackDesc, func(f form) {
			if f.slider(tr, &sw.s.StagedBack, 0, settings.MaxStagedBack, 0, def.StagedBack, back) {
				sw.apply()
			}
		})
	})
}

// overviewPane sets the three ways into the overview of every window: the
// keys first, as they need no button to be found, then the panel at the
// bottom of the strip and the button over the corner, and the color both
// buttons light up in.
func (sw *settingsWindow) overviewPane(f form, tr *i18n.Strings) {
	f.section("", func() {
		f.row(tr.WinTab, tr.WinTabDesc, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.WinTab in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.WinTab).Changed() {
				sw.apply()
			}
		})
	})
	sw.panelSection(f, tr)
	sw.cornerSection(f, tr)
	sw.highlightRow(f, tr)
}

// panelSection sizes the overview's panel. The strips show it while it is
// sized, as it is hidden till the pointer comes near.
func (sw *settingsWindow) panelSection(f form, tr *i18n.Strings) {
	def := settings.Default()
	f.group(tr.OverviewPanel, &tip{lead: tr.OverviewPanelDesc}, func() {
		f.row(tr.Width, "", func() {
			if f.slider(tr, &sw.s.PanelWidth, settings.MinPanelWidth, settings.MaxPanelWidth, 0, def.PanelWidth, percent) {
				sw.a.showPanel()
				sw.apply()
			}
		})
		f.row(tr.Height, "", func() {
			if f.slider(tr, &sw.s.PanelHeight, settings.MinPanelHeight, settings.MaxPanelHeight, 0, def.PanelHeight, dips(tr)) {
				sw.a.showPanel()
				sw.apply()
			}
		})
		// How much of what is behind the panel shows through it, and how
		// blurred, as the corner button joined to it shows it too.
		f.row(tr.Opacity, "", func() {
			if f.slider(tr, &sw.s.PanelOpacity, settings.MinPanelOpacity, settings.MaxPanelOpacity, 0, def.PanelOpacity, percent) {
				sw.a.showPanel()
				sw.apply()
			}
		})
		blur := func(v float64) string {
			if v == 0 {
				return tr.BlurOff
			}
			return fmt.Sprintf(tr.WidthValue, v)
		}
		f.row(tr.Blur, "", func() {
			if f.slider(tr, &sw.s.PanelBlur, 0, settings.MaxPanelBlur, 0, def.PanelBlur, blur) {
				sw.a.showPanel()
				sw.apply()
			}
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
			if f.slider(tr, &sw.s.CornerWidth, settings.MinCornerWidth, settings.MaxCornerWidth, 0, def.CornerWidth, dips(tr)) {
				sw.apply()
			}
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
	t := f.t
	// A swatch is the color itself, ringed while it is the one chosen.
	swatch := func(key string, col style.Color, on bool) ui.Element {
		el := ui.Box().Key(key).Size(20, 20).Style(style.Radius(5), style.Background(col), style.Cursor(style.CursorPointer))
		if on {
			// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
			el.Border(2, t.Text)
		} else {
			// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
			el.Border(1, t.Border)
		}
		return el
	}
	f.section("", func() {
		f.row(tr.Highlight, tr.HighlightDesc, func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				// None keeps the plain borders, which the mark says.
				// TODO(mygo 1.0): .Background(t.Surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				none := ui.Box().Key(settings.AccentNone).Size(20, 20).Style(style.Radius(5), style.Background(t.Surface), style.Cursor(style.CursorPointer)).Tooltip(tr.HighlightNone)
				if sw.s.Accent == settings.AccentNone {
					// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
					none.Border(2, t.Text)
				} else {
					// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
					none.Border(1, t.Border)
				}
				none.Draw(func(p *ui.Painter, r ui.Rect) {
					p.StrokePath(new(ui.Path).MoveTo(r.X+4, r.Y+4).LineTo(r.X+r.W-4, r.Y+r.H-4), 1.5, t.TextMuted)
				})
				// TODO(mygo 1.0): this handler changes sw.s.Accent, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				none.OnClick(func() {
					sw.s.Accent = settings.AccentNone
					sw.apply()
				})
				for _, a := range accents {
					el := swatch(a.value, a.color, sw.s.Accent == a.value)
					if el.Tooltip(a.name(tr)).Clicked() {
						sw.s.Accent = a.value
						sw.apply()
					}
				}
			})
		})
	})
}

func (sw *settingsWindow) stagePane(f form, tr *i18n.Strings) {
	def := settings.Default()
	f.section("", func() {
		f.row(tr.HideInactive, tr.HideInactiveDesc, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.HideInactive in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.HideInactive).Changed() {
				sw.apply()
			}
		})
		desc := tr.ClickDesktopDesc
		if !sw.s.HideInactive {
			desc = tr.ClickDesktopNeedsHide
		}
		f.child(sw.s.HideInactive, tr.ClickDesktop, desc, func(f form) {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.ClickDesktopClears in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.ClickDesktopClears).Disabled(f.disabled).Changed() {
				sw.apply()
			}
		})
		desc = tr.MinimizeToStripDesc
		if !sw.s.HideInactive {
			desc = tr.ClickDesktopNeedsHide
		}
		f.child(sw.s.HideInactive, tr.MinimizeToStrip, desc, func(f form) {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.MinimizeToStrip in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.MinimizeToStrip).Disabled(f.disabled).Changed() {
				sw.apply()
			}
		})
	})
	f.section(tr.Grouping, func() {
		f.row(tr.SplitWindows, tr.SplitWindowsDesc, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.SplitWindows in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.SplitWindows).Changed() {
				sw.apply()
			}
		})
	})
	// The apps whose windows share a card all the same.
	sw.apps(f, tr, appList{
		title:   tr.KeepTogether,
		tip:     &tip{lead: tr.KeepTogetherTip},
		entries: sw.s.KeepTogether,
		empty:   tr.KeepTogetherEmpty,
		has:     sw.s.KeptTogether,
		add:     func(exe string) { sw.s = sw.s.WithKeepTogether(exe, true) },
		remove: func(e string) {
			sw.s.KeepTogether = slices.DeleteFunc(slices.Clone(sw.s.KeepTogether), func(x string) bool { return x == e })
		},
	})
	f.section(tr.Animation, func() {
		f.row(tr.FlightSpeed, tr.FlightSpeedDesc, func() {
			times := func(v float64) string { return fmt.Sprintf("%.1f×", v) }
			if f.slider(tr, &sw.s.FlightSpeed, settings.MinFlightSpeed, settings.MaxFlightSpeed, 0, def.FlightSpeed, times) {
				sw.apply()
			}
		})
		f.row(tr.Quality, tr.QualityDesc, func() {
			// TODO(mygo 1.0): ui.Segmented takes a signal in 1.0, not a pointer: keep sw.quality in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Segmented(&sw.quality, tr.Low, tr.Medium, tr.High).Changed() {
				sw.s.Quality = qualities[sw.quality]
				sw.apply()
			}
		}, option{tr.Low, tr.LowDesc, sw.quality == 0}, option{tr.Medium, tr.MediumDesc, sw.quality == 1}, option{tr.High, tr.HighDesc, sw.quality == 2})
		f.row(tr.LightFlights, tr.LightFlightsDesc, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.LightFlights in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.LightFlights).Changed() {
				sw.apply()
			}
		})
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
	title   string
	tip     *tip
	entries []string
	empty   string                // shown when there are none
	has     func(exe string) bool // whether the app of an executable is listed
	add     func(exe string)
	remove  func(entry string)
}

// apps shows a list of apps to remove them from, and adds to it from the
// apps at hand or from a file, rather than have their executables typed.
// The button that adds one is at the head of the list, where the eye is
// when the list is empty or long.
func (sw *settingsWindow) apps(f form, tr *i18n.Strings, l appList) {
	c := ui.Current()
	t := f.t
	add := func() {
		ui.MenuButton(tr.AddCompanion, func(m *ui.Menu) {
			for _, g := range sw.running() {
				if exe := g.front().Exe; !l.has(exe) && m.Item(g.name).Chosen() {
					l.add(exe)
					sw.apply()
				}
			}
			m.Separator()
			if m.Item(tr.Browse).Chosen() {
				sw.browse(tr, l.add)
			}
		})
	}
	f.group(l.title, l.tip, func() {
		items := sw.appItems(l.entries, tr)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(items) == 0 {
			// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(l.empty).Style(style.FontSize(12), style.TextColor(t.TextMuted), style.Padding(14, rowPadX))
		}
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, it := range items {
			ui.Row().Key(it.entry).Style(style.Padding(7, rowPadX), style.Gap(10), style.Align(style.Center)).Children(func() {
				if it.icon != nil {
					ui.Image(it.icon).Size(24, 24)
				} else {
					ui.Box().Size(24, 24).Style(style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Icon(appIcon).Style(style.FontSize(20), style.TextColor(t.TextMuted))
					})
				}
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
					ui.Text(it.name).Style(style.SingleLine(true))
					// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(it.detail).Style(style.FontSize(12), style.TextColor(t.TextMuted), style.SingleLine(true)).Tooltip(it.detail)
				})
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				c.Key(it.entry)
				ui.Button("").Label(tr.Remove).Tooltip(tr.Remove).Children(func() { ui.Icon(removeIcon).Style(style.FontSize(14)) }).OnClick(func() {
					l.remove(it.entry)
					sw.apply()
				})
			})
		}
	}, add)
}

// companionsPane lists the companions.
func (sw *settingsWindow) companionsPane(f form, tr *i18n.Strings) {
	sw.apps(f, tr, appList{
		title:   tr.CompanionLabel,
		tip:     &tip{lead: tr.CompanionTip},
		entries: sw.s.Companions,
		empty:   tr.CompanionsEmpty,
		has:     sw.s.Companion,
		add:     func(exe string) { sw.s = sw.s.WithCompanion(exe, true) },
		remove: func(e string) {
			sw.s.Companions = slices.DeleteFunc(slices.Clone(sw.s.Companions), func(x string) bool { return x == e })
		},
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

// aboutPane is the app's own page, as the About window of a Mac app: who
// it is, which version, and where it lives.
func (sw *settingsWindow) aboutPane(f form, tr *i18n.Strings) {
	t := f.t
	ui.Column().Style(style.Align(style.Center), style.Gap(4), style.Margin(20, 0, 8, 0)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if sw.icon0 != nil {
			ui.Image(sw.icon0).Size(64, 64).Style(style.Margin(0, 0, 6, 0))
		}
		ui.Text(tr.AppName).Style(style.FontSize(20), style.FontWeight(style.Bold))
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr.Tagline).Style(style.TextColor(t.TextMuted), style.TextAlign(style.Center))
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Textf(tr.Version, mygo.App.Version()).Style(style.FontSize(12), style.TextColor(t.TextMuted), style.Margin(6, 0, 0, 0))
		// The version released last, as the last check found it: with a
		// red dot and the way to it when it is newer than the one running,
		// and with a way to ask again now rather than at the next check.
		// Nothing of it shows while checks are off.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if sw.a.settings.CheckUpdates {
			ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				if r, ok := sw.a.newer(); ok {
					ui.Box().Size(8, 8).Style(style.Radius(4), style.Background(uiDotColor))
					ui.Textf(tr.LatestVersion, r.Version).Style(style.FontSize(12))
					ui.Link(tr.Download, r.URL).Style(style.FontSize(12), style.Margin(0, 0, 0, 4))
				} else if sw.a.unchecked() {
					// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr.UpdateUnknown).Style(style.FontSize(12), style.TextColor(t.TextMuted))
					ui.Link(tr.SeeReleases, update.ReleasesURL).Style(style.FontSize(12))
				} else if v := sw.a.published.Version; v != "" {
					// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Textf(tr.LatestVersion, v).Style(style.FontSize(12), style.TextColor(t.TextMuted))
				}
				// A check on its way is not asked for twice: the button
				// greys out until it comes back.
				ui.Button("").Label(tr.CheckNow).Tooltip(tr.CheckNow).Disabled(sw.a.checking).Children(func() {
					// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(refreshIcon).Style(style.FontSize(14), style.TextColor(t.TextMuted))
				}).OnClick(func() {
					sw.a.checkUpdate()
				})
			})
		}
		ui.Row().Style(style.Gap(16), style.Margin(10, 0, 0, 0)).Children(func() {
			ui.Link(tr.Website, repo)
			ui.Link(tr.Issues, repo+"/issues")
		})
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr.Privacy).Style(style.FontSize(12), style.TextColor(t.TextMuted), style.Margin(16, 0, 0, 0))
		ui.Row().Style(style.Gap(6)).Children(func() {
			// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr.Copyright).Style(style.FontSize(12), style.TextColor(t.TextMuted))
			ui.Link(tr.License, repo+"/blob/main/LICENSE").Style(style.FontSize(12))
		})
	})
	f.section("", func() {
		f.row(tr.CheckUpdates, tr.CheckUpdatesDesc, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep sw.s.CheckUpdates in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&sw.s.CheckUpdates).Changed() {
				sw.apply()
			}
		})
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
