// Package i18n holds the words Stage Manager shows, in each language it
// speaks. It knows nothing of Windows: the app asks the system for its
// language and passes it in.
package i18n

// Lang is a language, by its BCP 47 tag.
type Lang string

const (
	// Auto follows the language of Windows.
	Auto               Lang = ""
	SimplifiedChinese  Lang = "zh-Hans"
	TraditionalChinese Lang = "zh-Hant"
	English            Lang = "en"
	Japanese           Lang = "ja"
)

// languages is every language there are words for, each in one place:
// its tag, its words and what it calls itself. Everything else (the list
// the settings show, the lookup, the name) is derived from it, so a
// language added by hand in one of those alone cannot be half there.
var languages = []struct {
	tag  Lang
	str  *Strings
	name string
}{
	{SimplifiedChinese, &zhHans, "简体中文"},
	{TraditionalChinese, &zhHant, "繁體中文"},
	{English, &en, "English"},
	{Japanese, &ja, "日本語"},
}

// Langs are the languages there are words for, in the order the settings
// list them.
var Langs = func() []Lang {
	var ls []Lang
	for _, lg := range languages {
		ls = append(ls, lg.tag)
	}
	return ls
}()

var tables = func() map[Lang]*Strings {
	ts := make(map[Lang]*Strings, len(languages))
	for _, lg := range languages {
		ts[lg.tag] = lg.str
	}
	return ts
}()

// Name is what a language calls itself, as language menus show it so that
// whoever reads it finds their own.
func (l Lang) Name() string {
	for _, lg := range languages {
		if lg.tag == l {
			return lg.name
		}
	}
	return string(l)
}

// Known reports whether there are words for l, or l is Auto.
func Known(l Lang) bool {
	_, ok := tables[l]
	return ok || l == Auto
}

// For returns the words of a language, English for one there are none for.
func For(l Lang) *Strings {
	if s, ok := tables[l]; ok {
		return s
	}
	return &en
}

// FromLANGID returns the language of a Windows language identifier, as
// GetUserDefaultUILanguage gives it, or English when there are no words
// for it.
func FromLANGID(id uint16) Lang {
	primary, sub := id&0x3ff, id>>10
	switch primary {
	case 0x04: // Chinese
		switch sub {
		case 0x01, 0x03, 0x05, 0x1f: // Taiwan, Hong Kong, Macao, Traditional
			return TraditionalChinese
		}
		return SimplifiedChinese
	case 0x09:
		return English
	case 0x11:
		return Japanese
	}
	return English
}

// Strings are the words of one language. A field whose comment names
// verbs is a format, which every language fills with the same values in
// the same order.
type Strings struct {
	// The settings window.
	SettingsTitle                               string
	TabGeneral, TabStrip, TabStage, TabOverview string
	TabCompanions, TabShortcuts, TabAbout       string
	// Cards and StripShows head the strip pane's groups: how its cards
	// look, and what it lists besides them.
	Cards, StripShows string

	Language, LanguageSystem         string
	LaunchAtLogin, LaunchAtLoginDesc string
	LaunchAtLoginError               string // %s: why
	Displays, Identify               string
	Display                          string // %d: its number
	DisplayDesc                      string // %d × %d: its pixels; %.0f%%: its scale
	DisplayPrimary                   string
	SideLeft, SideRight              string // the edge of a display its strip keeps to
	Troubleshooting                  string
	Rescue, RescueDesc, RescueButton string
	RescueDone                       string // %d: how many windows
	RescueNone                       string

	Mode, ModeDesc                           string
	Fixed, FixedDesc, Floating, FloatingDesc string
	Width                                    string
	WidthValue                               string // %.0f: DIPs
	IconSize, Spacing                        string
	CardsAt                                  string // how far down the strip the cards sit, as a share
	Tilt, TiltDesc, TiltOff                  string
	DefaultValue                             string // %s: the default value

	// CardsAtTip opens the tip of the info mark beside CardsAt, which says
	// what the setting is; the pairs after it are its points, a label and
	// what it means.
	CardsAtTip                     string
	CardsAtMid, CardsAtMidDesc     string
	CardsAtDown, CardsAtDownDesc   string
	CardsAtUp, CardsAtUpDesc       string
	CardsAtList, CardsAtListDesc   string
	CardsAtCrowd, CardsAtCrowdDesc string

	// OverviewPanel names the panel at the bottom of the strip that
	// spreads out every window of the display, as Mission Control does;
	// OverviewPanelDesc says where it is and how it is sized.
	OverviewPanel, OverviewPanelDesc, Height string
	// Opacity names how opaque the panel is, as it does the card of the
	// stage in the strip (AllStages), and Blur how much it blurs
	// what is behind it, as frosted glass; BlurOff is no blur.
	Opacity, Blur, BlurOff string
	// OverviewCorner names the button over a display's bottom-left
	// corner, which opens the same overview; OverviewCornerDesc says
	// where it is and how it is sized.
	OverviewCorner, OverviewCornerDesc string
	// WinTab names Win+Tab opening the same overview in place of Task
	// View, which WinTabDesc explains.
	WinTab, WinTabDesc string
	// Highlight names the color of the borders the overview's panel and
	// corner button take under the pointer, which HighlightDesc
	// describes; HighlightNone keeps the plain ones, and the rest name
	// the colors the settings offer.
	Highlight, HighlightDesc                      string
	HighlightNone, HighlightBlue, HighlightPurple string
	HighlightPink, HighlightRed                   string
	HighlightOrange, HighlightGreen               string

	HideInactive, HideInactiveDesc                        string
	AutoHideSidebar, AutoHideSidebarDesc                  string
	EdgeOnly, EdgeOnlyDesc                                string
	ClickDesktop, ClickDesktopDesc, ClickDesktopNeedsHide string
	// MinimizeToStrip names what minimizing a window on the stage does,
	// which MinimizeToStripDesc explains.
	MinimizeToStrip, MinimizeToStripDesc             string
	Animation, Quality, QualityDesc                  string
	Low, LowDesc, Medium, MediumDesc, High, HighDesc string
	// LightFlights names flying windows at a lower resolution, which
	// LightFlightsDesc explains.
	LightFlights, LightFlightsDesc string
	// LiveFlights names flying the windows themselves rather than stills
	// of them, which LiveFlightsDesc explains.
	LiveFlights, LiveFlightsDesc string
	// FlightSpeed names how fast windows fly between the cards and the
	// stage, which FlightSpeedDesc explains.
	FlightSpeed, FlightSpeedDesc string
	// SplitWindows gives each window of an app a card of its own.
	// KeepTogether lists the apps whose windows share one all the same,
	// and KeepTogetherLabel turns that on for an app on the cards' menus.
	Grouping, SplitWindows, SplitWindowsDesc         string
	KeepTogether, KeepTogetherTip, KeepTogetherEmpty string
	KeepTogetherLabel                                string

	// CompanionLabel heads the list of companions in the exceptions pane,
	// from where the user is: the app they are using stays when one of these
	// opens. CompanionTip says what they do.
	// CompanionKeyTip goes on from there while there is a shortcut for it.
	CompanionLabel, CompanionTip string
	CompanionKeyTip              string // %s: the shortcut
	CompanionsEmpty              string
	// StageJoined and StageLeft follow an app's name as the shortcut for
	// exceptions gives the app to Stage Manager, or takes it from it.
	StageJoined, StageLeft       string
	AddCompanion, Browse, Remove string
	// ExceptionKey names the shortcut for exceptions, which ExceptionKeyDesc
	// explains. ShortcutNone shows in place of one removed; ShortcutTaken
	// says another program has it, and ShortcutEveryday that it is one
	// nearly every app uses. RestoreDefault brings back the default.
	ExceptionKey, ExceptionKeyDesc                string
	ShortcutNone, ShortcutTaken, ShortcutEveryday string
	RestoreDefault                                string
	// PressShortcut asks for the keys while a shortcut is recorded, and
	// Cancel ends that.
	PressShortcut, Cancel string
	// Programs names executables in the file dialog that adds one.
	Programs        string
	CompanionByName string // %s: the executable's name

	// AppName is the app as the about pane and the tray tooltip name it, in
	// the words each language uses for the feature macOS calls Stage
	// Manager: 台前调度, 幕前調度, ステージマネージャ.
	AppName       string
	Tagline       string
	Version       string // %s: the version running, as "Local version %s"
	LatestVersion string // %s: the newest published version
	// CheckNow asks for the latest version at once, on the about pane,
	// rather than wait for the next check.
	CheckNow         string
	Privacy, License string
	Website, Issues  string
	// NewVersion tells a release newer than the one running, in the tray's
	// menu; Download opens its page, beside LatestVersion on the about pane. CheckUpdates
	// names looking for one, which CheckUpdatesDesc explains.
	NewVersion string // %s: the newer version
	// NewVersionMenu is NewVersion as the tray's menu item says it, which
	// ends where its ellipsis can follow.
	NewVersionMenu string
	Download       string
	// Copyright is the line the about pane ends with.
	Copyright string
	// UpdateUnknown says the last check could not reach GitHub, and
	// SeeReleases links to its releases to look by hand.
	UpdateUnknown, SeeReleases     string
	CheckUpdates, CheckUpdatesDesc string

	// The strip.
	EmptyStrip, EmptyStripHint                                string
	PickStage, JoinStage, SplitSet, CloseWindow, CloseWindows string
	// StageList names the list of the stage's windows at the top of the
	// strip, which StageListDesc explains. StageListMore counts the
	// windows it has no room for, and BringToFront and SendToStrip are its
	// menu's.
	StageList, StageListDesc  string
	StageListMore             string // %d: how many more
	BringToFront, SendToStrip string
	// MarkPrevious names the dashed outline on the card of the stage last
	// left, which MarkPreviousDesc explains.
	MarkPrevious, MarkPreviousDesc string
	// AllStages names the strip listing the stage's own card as well, which
	// keeps the cards in their places; its card shows with the Opacity above
	// and Grayscale.
	AllStages, Grayscale string
	// StagedBack names how long after a switch from a card a click on that
	// card brings back the stage before, which StagedBackDesc explains;
	// Seconds writes the time, and StagedBackOff is none.
	StagedBack, StagedBackDesc, StagedBackOff string
	Seconds                                   string // %.0f: seconds

	// The tray.
	Settings, Restart, Quit string
}
