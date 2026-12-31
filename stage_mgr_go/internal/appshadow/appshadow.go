// Package appshadow knows the shadows of apps that draw their own instead of
// having Windows draw one, app by app, as measured on the screen: flights and
// the overview draw them, so that a window lands with the shadow it has.
//
// Most apps do not belong here. One whose window has the standard frame has
// the shadow of every other window, whatever it draws inside: WeChat
// (Weixin.exe) was measured to differ from a plain window in no pixel. An app
// that is not listed still gets its shadow in flight, copied live from the
// window it draws it in (catalog.ShadowWindow); listed, it is drawn, so it
// also shows in the overview and turns smoothly into that of a card.
//
// To add an app, capture its window over plain white, active and not, and
// away from other windows. The backdrop goes behind the window the app draws
// its shadow in, not just behind its main one. With s the darkness, 1 -
// value/255, at a distance d from the frame, fit
//
//	s(d) = Key × Q((d - Grow ∓ Y) / (Blur/2))
//
// where Q is the upper tail of the normal distribution and Y counts toward
// the shadow below the window and against it above; to the sides it is 0. Then
// add the entry to the table, and what was measured to the test.
package appshadow

import "strings"

// Look is a shadow in one state of the window, in DIPs.
type Look struct {
	Key  float32 // how opaque it is, from 0 to 1
	Blur float32 // a CSS blur: twice the standard deviation
	Y    float32 // how far it is dropped
	Grow float32 // how far it is spread past the frame
	// Rim is how opaque the black line is that the app draws right around
	// the outside of its frame, 1 DIP wide; 0 for none.
	Rim float32
}

// Shadow is the shadow of an app's windows.
type Shadow struct {
	Exe   string // its executable's name, lowercase and without .exe
	Class string // the window class it was measured on; others may differ
	// Active is its look while the window is in the foreground.
	Active, Inactive Look
}

// Of is its look, with the window in the foreground or not.
func (s *Shadow) Of(active bool) Look {
	if active {
		return s.Active
	}
	return s.Inactive
}

var table = []Shadow{
	{
		// WeCom 5.0.16.6019, at 200%: within 1 of 255 of what it draws.
		Exe: "wxwork", Class: "WeWorkWindow",
		Active:   Look{Key: 0.166, Blur: 9.25, Y: 5.9, Grow: 0.5, Rim: 0.2},
		Inactive: Look{Key: 0.112, Blur: 6.25, Y: 3.9, Grow: 0.25, Rim: 0.2},
	},
}

// For returns the shadow of a window of class of the program exe, a path or
// a name, or nil when the app has no entry.
func For(exe, class string) *Shadow {
	name := strings.ToLower(exe[strings.LastIndexAny(exe, `\/`)+1:])
	name = strings.TrimSuffix(name, ".exe")
	for i := range table {
		if s := &table[i]; s.Exe == name && s.Class == class {
			return s
		}
	}
	return nil
}
