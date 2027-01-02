// Package settings loads, normalizes and saves Stage Manager's preferences.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/e1roy/stage_manager_for_windows/internal/i18n"
)

// Mode is how the strip shares the screen with windows.
type Mode string

const (
	// Fixed reserves a band of the work area, as the taskbar does:
	// maximized windows leave the strip alone.
	Fixed Mode = "fixed"
	// Floating keeps the strip over the desktop while it has room and
	// moves it aside when a window on the stage covers it.
	Floating Mode = "floating"
)

// Quality is how sharp the stills windows fly between the strip and the
// stage with are, against the memory they take.
type Quality string

const (
	// Low flies windows out of the stage with their card's still and keeps
	// few stills at the size windows show.
	Low Quality = "low"
	// Medium flies windows out at the size they show too.
	Medium Quality = "medium"
	// High keeps many more stills at the size windows show, so that apps
	// switched to without a hover over their card still come in sharp.
	High Quality = "high"
)

// Side is the edge of a display its strip keeps to.
type Side string

const (
	// Left is where macOS keeps the strip.
	Left Side = "left"
	// Right mirrors it, for a display whose neighbor is on its left or a
	// user who reaches for the right.
	Right Side = "right"
)

// Limits of the adjustable values.
const (
	MinWidth = 120
	MaxWidth = 360
	// WidthStep is what the width goes by: a strip a few DIPs wider is
	// not seen, and each change moves the work area and the windows in it.
	WidthStep    = 10
	MinIconScale = 0.6
	MaxIconScale = 1.6
	MaxTilt      = 10
	MaxSpacing   = 80
	// The cards sit from a little above the middle of a strip to well
	// below it, where the hand is: further up is a reach, and further down
	// leaves the cards no room to be anywhere but at the bottom.
	MinCardsAt = 0.3
	MaxCardsAt = 0.7
	// The overview's panel is a share of the cards' width, and so many
	// DIPs tall.
	MinPanelWidth  = 0.2
	MaxPanelWidth  = 1
	MinPanelHeight = 12
	MaxPanelHeight = 80
	// The panel lets what is behind it through, from barely to not at
	// all, and blurs it by up to MaxPanelBlur DIPs: past that, nothing of
	// it is made out anyway.
	MinPanelOpacity = 0.1
	MaxPanelOpacity = 1
	MaxPanelBlur    = 40
	// The card of the stage in a strip that lists it (AllStages) stays at
	// least a little there to be seen, and may be as opaque as any other.
	MinStagedOpacity = 0.1
	MaxStagedOpacity = 1
	// A click on the stage's card brings back the stage before within up to
	// half a minute of the switch: a look at another app takes seconds, and
	// past that the user is at work there, and has forgotten the click that
	// brought them.
	MaxStagedBack = 30
	// The button over a display's bottom-left corner is a taskbar's
	// height, and as wide as the user wants; narrower than tall would
	// crowd its mark.
	MinCornerWidth = 48
	MaxCornerWidth = 320
	// Windows fly between a card and the stage in about a second, at half
	// their first speed, to about a sixth of one, at three times it:
	// slower drags, and faster is hardly seen to fly.
	MinFlightSpeed = 0.5
	MaxFlightSpeed = 3
)

// Settings are the user's preferences.
type Settings struct {
	Mode Mode `json:"mode"`
	// Width of a strip in DIPs.
	Width float64 `json:"width"`
	// FlightSpeed is how fast windows fly from a card to the stage and
	// back, as a multiple of the speed they had before it was a setting.
	FlightSpeed float64 `json:"flightSpeed"`
	// HideInactive moves the windows of apps that are not on the stage
	// off the desktop; otherwise the strip only lists them.
	HideInactive bool `json:"hideInactive"`
	// AutoHideSidebar hides a floating strip on the display of a full-screen
	// app or an exception, so that it cannot cover the app or take its
	// clicks. It is on unless turned off, settings from before it included.
	AutoHideSidebar bool `json:"autoHideSidebar"`
	// EdgeOnly keeps a floating strip hidden, with or without room for it,
	// until the pointer comes to the screen's edge, as macOS does with its
	// recent applications turned off.
	EdgeOnly bool `json:"edgeOnly"`
	// ClickDesktopClears sends the stage to the strip when the wallpaper
	// is clicked.
	ClickDesktopClears bool `json:"clickDesktopClears"`
	// MinimizeToStrip sends the set on the stage to the strip when one of
	// its windows is minimized, and brings back the stage before it. Off, the
	// window goes to the taskbar as in Windows, and the stage before comes
	// back only when no other window is left on the stage.
	MinimizeToStrip bool `json:"minimizeToStrip"`
	// IconScale sizes the app icons on the cards.
	IconScale float64 `json:"iconScale"`
	// Spacing is the gap between the cards of a strip, in DIPs at their
	// full size.
	Spacing float64 `json:"spacing"`
	// Tilt is how far the cards turn in 3D, as the macOS strip's do, from
	// 0, flat, to MaxTilt.
	Tilt int `json:"tilt"`
	// CardsAt is where the middle of a strip's cards goes, as a share of the
	// way down it: 0.5, the middle, as on macOS, or lower, nearer to the
	// taskbar and the hand. Below the list of the stage's windows, it is a
	// share of the way down from the list instead, as far as the cards have
	// to keep away from it.
	CardsAt float64 `json:"cardsAt"`
	// PanelWidth and PanelHeight size the panel at the bottom of a strip
	// that opens the overview: its width a share of the cards', so it
	// follows the strip's width, and its height in DIPs.
	PanelWidth  float64 `json:"panelWidth"`
	PanelHeight float64 `json:"panelHeight"`
	// PanelOpacity is how opaque the panel, and the corner button joined
	// to it, are, 0 to 1, and PanelBlur how far, in DIPs, they blur what
	// is behind them, as frosted glass; 0 blurs nothing.
	PanelOpacity float64 `json:"panelOpacity"`
	PanelBlur    float64 `json:"panelBlur"`
	// CornerWidth is the width in DIPs of the button over the bottom-left
	// corner of a display, which opens the same overview; its height is a
	// taskbar's, which leaves that corner empty.
	CornerWidth float64 `json:"cornerWidth"`
	// WinTab takes Win+Tab from Task View for the same overview, of the
	// display the user is in. It is on unless turned off, settings from
	// before it included, as Load starts from Default.
	WinTab bool `json:"winTab"`
	// Accent is the color the overview's buttons take under the pointer:
	// AccentDefault, the blue of the overview's ring; AccentNone, which
	// keeps the borders they had; or a color, as "#rrggbb".
	Accent string `json:"accent"`
	// Quality sets how sharp flights are and how much memory they take.
	Quality Quality `json:"quality"`
	// LightFlights takes the stills windows fly with at the resolution of
	// their display at 100%, in DIPs, rather than in its pixels: on a
	// display scaled to 200%, a quarter of the pixels to upload and draw
	// each frame, for flights that keep up with the display. They blur a
	// little on the way; the window is sharp once it lands. It is on
	// unless turned off, settings from before it included.
	LightFlights bool `json:"lightFlights"`
	// LiveFlights has DWM show the real window in flight, as Alt+Tab shows
	// it, from where its card's still would begin to blur. Flights then
	// need no still larger than a card's, whatever Quality says.
	LiveFlights bool `json:"liveFlights"`
	// CheckUpdates asks GitHub now and then for a newer release, which a
	// red dot on the tray icon and on the about pane tells. It is on
	// unless turned off, settings from before it included.
	CheckUpdates bool `json:"checkUpdates"`
	// Companions lists the exceptions: apps whose windows Stage Manager
	// leaves alone, on the desktop whatever is on the stage, as games, or
	// tools used for a moment beside the app that opened them, as
	// TortoiseSVN's commit dialog is beside the file manager. An entry is an executable's name without ".exe", for every
	// copy of it, or its full path, for that one.
	Companions []string `json:"companions"`
	// ExceptionKey is the shortcut that makes the app in front an exception,
	// or no longer one, wherever the user is, as "Ctrl+Shift+D"; "" is none.
	// Settings from before it was one have DefaultExceptionKey.
	ExceptionKey string `json:"exceptionKey"`
	// SplitWindows gives every window a card and a stage of its own, rather
	// than every app: one click on a card brings back that window alone.
	SplitWindows bool `json:"splitWindows"`
	// KeepTogether lists the apps whose windows stay one card even with
	// SplitWindows on, as the file manager's do for most people. Its
	// entries are as the companions'.
	KeepTogether []string `json:"keepTogether"`
	// Displays turns the strip off on some displays, by device name
	// (\\.\DISPLAY2). Displays not listed have one.
	Displays map[string]bool `json:"displays,omitempty"`
	// Sides puts the strip of some displays on their right, by device
	// name. Displays not listed keep it on the left.
	Sides map[string]Side `json:"sides,omitempty"`
	// StageList lists the windows on a display's stage at the top of its
	// strip, as small live pictures, once the stage has more than one:
	// macOS shows only the app in front, and a window behind another is
	// out of sight and mind. It is on unless turned off, settings from
	// before it included.
	StageList bool `json:"stageList"`
	// MarkPrevious outlines in dashes the card of the stage last left:
	// back from a detour to another app, the user sees at once what they
	// were in the middle of. It is on unless turned off, settings from
	// before it included.
	MarkPrevious bool `json:"markPrevious"`
	// AllStages lists the apps on the stage in the strip too, as a card in
	// its slot, so that the cards stay where they are whichever app the stage
	// is on: on macOS the apps leaving the stage take the slot of the card
	// coming in, and the strip drifts with every switch. The stage's card
	// shows as a ghost, StagedOpacity opaque and StagedGray gray, 0 to 1. It
	// is off unless turned on.
	AllStages     bool    `json:"allStages"`
	StagedOpacity float64 `json:"stagedOpacity"`
	StagedGray    float64 `json:"stagedGray"`
	// StagedBack is how many seconds after a switch made from a card a click
	// on that card, now the stage's, brings back the stage before: a quick
	// look at another app is two clicks on one card, with the pointer left
	// where it was. 0 turns it off, and the card only shakes, as it does
	// once the time is up.
	StagedBack float64 `json:"stagedBack"`
	// Language of the words shown; Auto follows Windows.
	Language i18n.Lang `json:"language,omitempty"`
}

// DefaultExceptionKey is the shortcut for exceptions unless the user sets
// another.
const DefaultExceptionKey = "Ctrl+Shift+D"

// DefaultTilt turns the cards as far as the macOS strip does.
const DefaultTilt = 6

// The accent the overview's buttons take under the pointer, besides a color
// of the user's: AccentDefault is the blue the overview rings with, and
// AccentNone keeps the borders the buttons had.
const (
	AccentDefault = "default"
	AccentNone    = "none"
)

// accent keeps the accent the user picked: AccentDefault, AccentNone, or a
// color in lower case; anything else is the default, as settings written
// before the accent had a choice have none.
func accent(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == AccentNone || s == AccentDefault {
		return s
	}
	if len(s) == 7 && s[0] == '#' && strings.Trim(s[1:], "0123456789abcdef") == "" {
		return s
	}
	return AccentDefault
}

// Default returns the settings of a first launch.
func Default() Settings {
	return Settings{
		Mode:               Fixed,
		FlightSpeed:        1,
		Width:              200,
		HideInactive:       true,
		AutoHideSidebar:    true,
		ClickDesktopClears: true,
		IconScale:          1,
		Spacing:            20,
		Tilt:               DefaultTilt,
		CardsAt:            0.5,
		PanelWidth:         1,
		PanelHeight:        38,
		PanelOpacity:       0.55,
		PanelBlur:          16,
		CornerWidth:        MinCornerWidth,
		WinTab:             true,
		Accent:             AccentDefault,
		Quality:            Low,
		LightFlights:       true,
		CheckUpdates:       true,
		StageList:          true,
		MarkPrevious:       true,
		StagedOpacity:      0.4,
		StagedGray:         0.6,
		StagedBack:         10,
		// TortoiseSVN's and TortoiseGit's dialogs all come from these.
		Companions:   []string{"tortoiseproc", "tortoisegitproc"},
		ExceptionKey: DefaultExceptionKey,
		// File Explorer windows are most often used side by side, as
		// folders to copy between.
		KeepTogether: []string{"explorer"},
	}
}

// DisplayEnabled reports whether a display has a strip.
func (s Settings) DisplayEnabled(device string) bool {
	on, listed := s.Displays[device]
	return !listed || on
}

// SideOf returns the edge a display's strip keeps to.
func (s Settings) SideOf(device string) Side {
	if s.Sides[device] == Right {
		return Right
	}
	return Left
}

// Normalize clamps values into their ranges and fills what is missing.
func (s Settings) Normalize() Settings {
	if s.Mode != Fixed && s.Mode != Floating {
		s.Mode = Fixed
	}
	// It cannot be 0, so 0 is one missing from older settings.
	if s.FlightSpeed == 0 || math.IsNaN(s.FlightSpeed) {
		s.FlightSpeed = Default().FlightSpeed
	}
	s.FlightSpeed = math.Round(min(max(s.FlightSpeed, MinFlightSpeed), MaxFlightSpeed)*10) / 10
	if s.Width == 0 || math.IsNaN(s.Width) {
		s.Width = Default().Width
	}
	s.Width = math.Round(min(max(s.Width, MinWidth), MaxWidth)/WidthStep) * WidthStep
	if s.IconScale == 0 || math.IsNaN(s.IconScale) {
		s.IconScale = Default().IconScale
	}
	s.IconScale = min(max(s.IconScale, MinIconScale), MaxIconScale)
	if math.IsNaN(s.Spacing) {
		s.Spacing = Default().Spacing
	}
	s.Spacing = math.Round(min(max(s.Spacing, 0), MaxSpacing))
	s.Tilt = min(max(s.Tilt, 0), MaxTilt)
	// It cannot be 0, so 0 is one missing from older settings.
	if s.CardsAt == 0 || math.IsNaN(s.CardsAt) {
		s.CardsAt = Default().CardsAt
	}
	s.CardsAt = math.Round(min(max(s.CardsAt, MinCardsAt), MaxCardsAt)*100) / 100
	// Neither can be 0, so 0 is one missing from older settings.
	if s.PanelWidth == 0 || math.IsNaN(s.PanelWidth) {
		s.PanelWidth = Default().PanelWidth
	}
	s.PanelWidth = math.Round(min(max(s.PanelWidth, MinPanelWidth), MaxPanelWidth)*100) / 100
	if s.PanelHeight == 0 || math.IsNaN(s.PanelHeight) {
		s.PanelHeight = Default().PanelHeight
	}
	s.PanelHeight = math.Round(min(max(s.PanelHeight, MinPanelHeight), MaxPanelHeight))
	if math.IsNaN(s.PanelOpacity) {
		s.PanelOpacity = Default().PanelOpacity
	}
	s.PanelOpacity = math.Round(min(max(s.PanelOpacity, MinPanelOpacity), MaxPanelOpacity)*100) / 100
	if math.IsNaN(s.PanelBlur) {
		s.PanelBlur = Default().PanelBlur
	}
	s.PanelBlur = math.Round(min(max(s.PanelBlur, 0), MaxPanelBlur))
	if s.CornerWidth == 0 || math.IsNaN(s.CornerWidth) {
		s.CornerWidth = Default().CornerWidth
	}
	s.CornerWidth = math.Round(min(max(s.CornerWidth, MinCornerWidth), MaxCornerWidth))
	// A card that is not seen is no card, so 0 is one missing from older
	// settings; gray may be 0.
	if s.StagedOpacity == 0 || math.IsNaN(s.StagedOpacity) {
		s.StagedOpacity = Default().StagedOpacity
	}
	s.StagedOpacity = math.Round(min(max(s.StagedOpacity, MinStagedOpacity), MaxStagedOpacity)*100) / 100
	if math.IsNaN(s.StagedGray) {
		s.StagedGray = Default().StagedGray
	}
	s.StagedGray = math.Round(min(max(s.StagedGray, 0), 1)*100) / 100
	// 0 is off, so only what is no number is missing.
	if math.IsNaN(s.StagedBack) {
		s.StagedBack = Default().StagedBack
	}
	s.StagedBack = math.Round(min(max(s.StagedBack, 0), MaxStagedBack))
	s.Accent = accent(s.Accent)
	if !i18n.Known(s.Language) {
		s.Language = i18n.Auto
	}
	if s.Quality != Low && s.Quality != Medium && s.Quality != High {
		s.Quality = Low
	}
	s.ExceptionKey = strings.TrimSpace(s.ExceptionKey)
	s.Companions = normalizeApps(s.Companions)
	s.KeepTogether = normalizeApps(s.KeepTogether)
	// Only the right is kept, as the left is where an unlisted display's
	// strip is anyway: a strip moved there and back is as it was.
	var sides map[string]Side
	for k, v := range s.Sides {
		if v == Right {
			if sides == nil {
				sides = map[string]Side{}
			}
			sides[k] = v
		}
	}
	s.Sides = sides
	return s
}

// normalizeApps keeps a list of apps, as the companions are, in the form
// entry gives, without blanks or repeats.
func normalizeApps(list []string) []string {
	var out []string
	for _, e := range list {
		if e = entry(e); e != "" && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// listed reports whether a list of apps, as Normalize keeps it, has the
// app of an executable, by its path: by its name or by that path.
func listed(list []string, exe string) bool {
	return exe != "" && slices.ContainsFunc(list, func(e string) bool { return CompanionMatches(e, exe) })
}

// withApp adds the app of an executable to a list of apps, by its name, or
// takes it out, however it was listed.
func withApp(list []string, exe string, on bool) []string {
	path, name := entry(exe), ExeName(exe)
	list = slices.DeleteFunc(slices.Clone(list), func(e string) bool { return e == path || e == name })
	if on && name != "" {
		list = append(list, name)
	}
	return normalizeApps(list)
}

// Companion reports whether the app of an executable, by its path, is a
// companion: listed by its name or by that path.
func (s Settings) Companion(exe string) bool { return listed(s.Companions, exe) }

// CompanionMatches reports whether an entry of a list of apps, as Normalize
// keeps it, stands for the app of an executable, by its path.
func CompanionMatches(e, exe string) bool {
	return exe != "" && (e == entry(exe) || e == ExeName(exe))
}

// WithCompanion makes the app of an executable a companion, by its name,
// or no longer one, however it was listed.
func (s Settings) WithCompanion(exe string, on bool) Settings {
	s.Companions = withApp(s.Companions, exe, on)
	return s.Normalize()
}

// KeptTogether reports whether the windows of the app of an executable stay
// one card with SplitWindows on.
func (s Settings) KeptTogether(exe string) bool { return listed(s.KeepTogether, exe) }

// WithKeepTogether keeps the windows of the app of an executable together,
// by its name, or no longer, however it was listed.
func (s Settings) WithKeepTogether(exe string, on bool) Settings {
	s.KeepTogether = withApp(s.KeepTogether, exe, on)
	return s.Normalize()
}

// Splits reports whether each window of the app of an executable is a card
// of its own. Windows whose executable is unknown are.
func (s Settings) Splits(exe string) bool { return s.SplitWindows && !s.KeptTogether(exe) }

// entry returns an entry of a list of apps as it is kept: a path, told by
// its folder, in lower case with backslashes; else a name, as exeName
// returns it.
func entry(e string) string {
	n := strings.ToLower(strings.Trim(strings.TrimSpace(e), `"`))
	if !strings.ContainsAny(n, `\/`) {
		return ExeName(n)
	}
	return strings.ReplaceAll(n, "/", `\`)
}

// ExeName returns an executable's name as the companions list it: lower
// case, without its folder or ".exe", so "C:\...\TortoiseProc.exe" is
// "tortoiseproc". The filter of a debug run (STAGEMANAGER_APP_FILTER) and
// the catalog's window filter go by the same name, so that an app named
// either way is caught. Exported for the catalog, whose layer may use it.
func ExeName(path string) string {
	n := strings.ToLower(strings.TrimSpace(path))
	n = n[strings.LastIndexAny(n, `\/`)+1:]
	return strings.TrimSpace(strings.TrimSuffix(n, ".exe"))
}

// Equal reports whether two settings are the same.
func (s Settings) Equal(o Settings) bool {
	a, _ := json.Marshal(s.Normalize())
	b, _ := json.Marshal(o.Normalize())
	return string(a) == string(b)
}

// Clone returns a copy that shares no map with s.
func (s Settings) Clone() Settings {
	s.Displays = maps.Clone(s.Displays)
	s.Sides = maps.Clone(s.Sides)
	s.Companions = slices.Clone(s.Companions)
	s.KeepTogether = slices.Clone(s.KeepTogether)
	return s
}

// Store keeps the settings in a JSON file.
type Store struct{ Path string }

// NewStore keeps settings.json in dir.
func NewStore(dir string) Store { return Store{Path: filepath.Join(dir, "settings.json")} }

// aside keeps a settings file that cannot be read where the next save
// cannot take it: renamed aside when nothing holds it, copied when
// something does, as a scanner or backup may for a moment at startup —
// a rename over a file like that fails, and the copy is the one way the
// original's bytes outlive the defaults the app starts from. It reports
// whether the original is still in place.
func aside(path string) bool {
	bad := asideName(path)
	if err := os.Rename(path, bad); err == nil {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	if err := os.WriteFile(bad, data, 0o644); err != nil {
		log.Println("stagebar: keeping the settings aside:", err)
	}
	return true
}

// asideName is where a settings file that cannot be read is kept: itself
// with .bad, or, taken already by an earlier one, timestamped beside it,
// so that a second broken file does not take the first's place.
func asideName(path string) string {
	if _, err := os.Stat(path + ".bad"); err != nil {
		return path + ".bad"
	}
	return fmt.Sprintf("%s.bad.%d", path, time.Now().Unix())
}

// Load returns the saved settings, or the defaults when there are none or
// they cannot be read: broken settings must not keep the app from starting.
// A file that cannot be read is kept aside as settings.json.bad, rather than
// overwritten by the next change: it may be one the user edited by hand,
// or one a newer version wrote.
func (st Store) Load() Settings {
	s := Default()
	data, err := os.ReadFile(st.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return s
	}
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if err != nil {
		log.Printf("stagebar: the settings cannot be read, kept as %s; starting from the defaults: %v", asideName(st.Path), err)
		aside(st.Path)
		return Default()
	}
	// Settings from before the tilt had a switch for the perspective,
	// whose off is a tilt of 0.
	var old struct {
		Perspective *bool `json:"perspective"`
		Tilt        *int  `json:"tilt"`
	}
	if json.Unmarshal(data, &old) == nil && old.Tilt == nil && old.Perspective != nil && !*old.Perspective {
		s.Tilt = 0
	}
	return s.Normalize()
}

// Save writes the settings atomically: to a file beside and renamed over
// the settings, pushed to the disk first, so that power lost as it takes
// its place leaves the old settings rather than an empty file.
func (st Store) Save(s Settings) error {
	data, err := json.MarshalIndent(s.Normalize(), "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(st.Path), 0o755); err != nil {
		return err
	}
	tmp := st.Path + ".tmp"
	if err := writeSynced(tmp, data); err != nil {
		return err
	}
	return os.Rename(tmp, st.Path)
}

// writeSynced writes bytes to a new file and sees them to the disk.
func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
