//go:build windows

// Package catalog finds the application windows Stage Manager arranges and
// tells which app each belongs to.
package catalog

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/e1roy/stage_manager_for_windows/internal/settings"
	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

// Window is one application window as it was when listed.
type Window struct {
	HWND  winapi.HWND
	Title string
	// App identifies what goes on and off the stage together: the
	// application, or this window alone when the catalog splits its app.
	App string
	// Program identifies the application, whether or not App does.
	Program string
	Exe     string
	PID     uint32
	// Rect is the window rectangle, invisible resize borders included,
	// and Frame the visible frame DWM draws.
	// Those of a minimized window are where it goes back to.
	Rect, Frame winapi.Rect
	Foreground  bool
	// Iconic tells a minimized window, and Floating an always-on-top one:
	// only All lists them.
	Iconic, Floating bool
	// Z is where the window is in the z-order among those listed with it,
	// 0 in front.
	Z int
}

// Split reports whether a window has an App of its own rather than its
// application's.
func (w Window) Split() bool { return w.App != w.Program }

// Unit is what App is for a window of the program prog that has one of
// its own.
func Unit(prog string, h winapi.HWND) string {
	return prog + "#" + strconv.FormatUint(uint64(h), 16)
}

// Aspect is the window's width over its height.
func (w Window) Aspect() float64 {
	if w.Frame.Empty() {
		return 16.0 / 10
	}
	return float64(w.Frame.W()) / float64(w.Frame.H())
}

const (
	applicationFrameClass = "ApplicationFrameWindow"
	coreWindowClass       = "Windows.UI.Core.CoreWindow"
)

var excludedClasses = map[string]bool{
	"Progman":                true,
	"WorkerW":                true,
	"Shell_TrayWnd":          true,
	"Shell_SecondaryTrayWnd": true,
	coreWindowClass:          true,
	// The Start menu, search and the notification center of Windows 11.
	"Windows.UI.Composition.DesktopWindowContentBridge": true,
	"XamlExplorerHostIslandWindow":                      true,
}

// IsShell reports whether a window is the shell's own: the wallpaper, the
// taskbar, Task View and the like.
func IsShell(h winapi.HWND) bool { return excludedClasses[winapi.ClassName(h)] }

// IsDesktop reports whether a window is the wallpaper.
func IsDesktop(h winapi.HWND) bool {
	c := winapi.ClassName(h)
	return c == "Progman" || c == "WorkerW"
}

type identity struct {
	key, exe string
	pid      uint32
}

// Catalog lists windows and remembers which app each process is.
type Catalog struct {
	self   uint32
	apps   map[uint32]identity
	filter map[string]bool
	names  map[string]string
	// Splits, when set, tells by its executable whether each window of an
	// app goes on and off the stage on its own.
	Splits func(exe string) bool
}

// New returns a catalog. STAGEMANAGER_APP_FILTER, a comma-separated list of
// executable names, limits it to those apps, so that a test run leaves
// the developer's own windows alone.
func New() *Catalog {
	c := &Catalog{self: uint32(os.Getpid()), apps: map[uint32]identity{}, names: map[string]string{}}
	if f := os.Getenv("STAGEMANAGER_APP_FILTER"); f != "" {
		c.filter = map[string]bool{}
		for _, name := range strings.Split(f, ",") {
			if name = settings.ExeName(name); name != "" {
				c.filter[name] = true
			}
		}
	}
	return c
}

// Windows lists application windows front-most first. Owned windows such
// as dialogs are left out: they go wherever their owner goes.
func (c *Catalog) Windows() []Window {
	out := c.list(false, false)
	seen := map[uint32]bool{}
	for _, w := range out {
		seen[w.PID] = true
	}
	for pid := range c.apps {
		if !seen[pid] {
			delete(c.apps, pid)
		}
	}
	return unowned(out)
}

// All lists every window a person may go to, as Task View does: those
// Windows lists, and the always-on-top and the minimized ones, which are
// none of the stage's business.
func (c *Catalog) All() []Window { return unowned(c.list(true, true)) }

func (c *Catalog) list(floating, iconic bool) []Window {
	fg := winapi.Foreground()
	var out []Window
	winapi.EnumWindows(func(h winapi.HWND) bool {
		if w, ok := c.inspect(h, fg, floating, iconic); ok {
			out = append(out, w)
		}
		return true
	})
	return out
}

// unowned leaves out the windows owned by others listed, and numbers the
// rest by their place in the z-order.
func unowned(out []Window) []Window {
	listed := make(map[winapi.HWND]bool, len(out))
	for _, w := range out {
		listed[w.HWND] = true
	}
	kept := out[:0]
	for _, w := range out {
		if !ownedByListed(w.HWND, listed) {
			w.Z = len(kept)
			kept = append(kept, w)
		}
	}
	return kept
}

// Movable lists the windows a person moves around: those Windows lists, the
// always-on-top ones the stage leaves floating, and the dialogs they own,
// but no overlays. Bringing windows lost off the desktop back looks here.
func (c *Catalog) Movable() []winapi.HWND {
	fg := winapi.Foreground()
	var out []winapi.HWND
	winapi.EnumWindows(func(h winapi.HWND) bool {
		if _, ok := c.inspect(h, fg, true, false); ok {
			out = append(out, h)
		}
		return true
	})
	return out
}

func ownedByListed(h winapi.HWND, listed map[winapi.HWND]bool) bool {
	o := winapi.Owner(h)
	for i := 0; o != 0 && i < 16; i++ {
		if listed[o] {
			return true
		}
		o = winapi.Owner(o)
	}
	return false
}

// inspect tells whether a window is an application window, and floating
// and iconic whether an always-on-top and a minimized one count.
func (c *Catalog) inspect(h, fg winapi.HWND, floating, iconic bool) (Window, bool) {
	if !winapi.IsWindowVisible(h) || winapi.Root(h) != h {
		return Window{}, false
	}
	// A minimized window belongs to the taskbar: leaving it out keeps an
	// app the user minimized off the strip as well as off the stage.
	minimized := winapi.IsIconic(h)
	if minimized && !iconic {
		return Window{}, false
	}
	pid, _ := winapi.ProcessID(h)
	if pid == 0 || pid == c.self {
		return Window{}, false
	}
	ex := winapi.ExStyle(h)
	appWindow := ex&winapi.WsExAppWindow != 0
	// Some apps show their main window as an owned tool window and opt in
	// with WS_EX_APPWINDOW; genuine tool windows stay out.
	if ex&winapi.WsExToolWindow != 0 && !appWindow {
		return Window{}, false
	}
	// Always-on-top utilities float above the stage. Overlays that take no
	// focus never count, nor, floating, ones clicks go through: apps keep
	// some of them off the desktop on purpose.
	overlay := ex&winapi.WsExNoActivate != 0 && !appWindow || floating && ex&winapi.WsExTransparent != 0
	if overlay || !floating && ex&winapi.WsExTopmost != 0 {
		return Window{}, false
	}
	if winapi.IsCloaked(h) {
		return Window{}, false
	}
	class := winapi.ClassName(h)
	if excludedClasses[class] {
		return Window{}, false
	}
	title := strings.TrimSpace(winapi.Title(h))
	if title == "" {
		return Window{}, false
	}
	w := Window{HWND: h, Title: title, Foreground: h == fg, Iconic: minimized, Floating: ex&winapi.WsExTopmost != 0}
	if minimized {
		var ok bool
		if w.Rect, w.Frame, ok = winapi.RestoredFrame(h); !ok {
			return Window{}, false
		}
	} else {
		w.Rect, w.Frame = winapi.WindowRect(h), winapi.FrameBounds(h)
	}
	if w.Frame.W() < 40 || w.Frame.H() < 30 {
		return Window{}, false
	}
	id := c.resolve(h, class, pid)
	if c.filter != nil && !c.filter[settings.ExeName(id.exe)] {
		return Window{}, false
	}
	w.App, w.Program, w.Exe, w.PID = id.key, id.key, id.exe, id.pid
	if c.Splits != nil && c.Splits(id.exe) {
		w.App = Unit(id.key, h)
	}
	return w, true
}

// resolve finds the app of a window. UWP windows are hosted by
// ApplicationFrameHost, and the app is the process of the CoreWindow
// inside; a suspended app has detached it and stays apart.
func (c *Catalog) resolve(h winapi.HWND, class string, pid uint32) identity {
	if class == applicationFrameClass {
		hosted := uint32(0)
		winapi.EnumChildWindows(h, func(child winapi.HWND) bool {
			if winapi.ClassName(child) != coreWindowClass {
				return true
			}
			if p, _ := winapi.ProcessID(child); p != 0 && p != pid {
				hosted = p
				return false
			}
			return true
		})
		if hosted == 0 {
			return identity{key: "frame:" + strings.ToUpper(winapi.Title(h)), pid: pid}
		}
		pid = hosted
	}
	if id, ok := c.apps[pid]; ok {
		return id
	}
	exe := winapi.ProcessPath(pid)
	id := identity{key: strings.ToUpper(exe), exe: exe, pid: pid}
	if exe == "" {
		id.key = "pid:" + itoa(pid)
	}
	c.apps[pid] = id
	return id
}

// Exe returns the executable of the app a window belongs to, listed or not,
// or "" when it cannot be told.
func (c *Catalog) Exe(h winapi.HWND) string {
	pid, _ := winapi.ProcessID(h)
	if pid == 0 {
		return ""
	}
	return c.resolve(h, winapi.ClassName(h), pid).exe
}

// Name returns the name to show for an app: the product name of its
// executable, else the executable's name, else a window's title.
func (c *Catalog) Name(w Window) string {
	if w.Exe == "" {
		return w.Title
	}
	if n, ok := c.names[w.Exe]; ok {
		return n
	}
	n := winapi.FileDescription(w.Exe)
	// Packaged apps often describe themselves by their file name; their
	// windows end their titles with the name the user knows ("… - 画图").
	if n == "" || strings.HasSuffix(strings.ToLower(n), ".exe") {
		n = ""
		if i := strings.LastIndex(w.Title, " - "); i >= 0 {
			if t := strings.TrimSpace(w.Title[i+3:]); t != "" && len([]rune(t)) <= 32 {
				n = t
			}
		}
	}
	if n == "" {
		n = strings.TrimSuffix(filepath.Base(w.Exe), filepath.Ext(w.Exe))
	}
	c.names[w.Exe] = n
	return n
}

// OwnedWindows lists the visible windows whose owner chain leads to owner.
func OwnedWindows(owner winapi.HWND) []winapi.HWND {
	var out []winapi.HWND
	winapi.EnumWindows(func(h winapi.HWND) bool {
		if h == owner || !winapi.IsWindowVisible(h) {
			return true
		}
		o := winapi.Owner(h)
		for i := 0; o != 0 && i < 16; i++ {
			if o == owner {
				out = append(out, h)
				break
			}
			o = winapi.Owner(o)
		}
		return true
	})
	return out
}

// ShadowWindow finds the window an app draws owner's shadow in, as apps that
// shape their windows with a region and so get none from DWM do: a layered
// window owned by it, lying around its frame and reaching past each edge by
// the margins in insets. It goes wherever owner goes, parked or not.
func ShadowWindow(owner winapi.HWND) (h winapi.HWND, insets winapi.Rect, ok bool) {
	const reach = 128
	frame := winapi.FrameBounds(owner)
	for _, w := range OwnedWindows(owner) {
		if winapi.Owner(w) != owner || winapi.ExStyle(w)&winapi.WsExLayered == 0 {
			continue
		}
		r := winapi.WindowRect(w)
		in := winapi.Rect{Left: frame.Left - r.Left, Top: frame.Top - r.Top, Right: r.Right - frame.Right, Bottom: r.Bottom - frame.Bottom}
		if min(in.Left, in.Top, in.Right, in.Bottom) >= 1 && max(in.Left, in.Top, in.Right, in.Bottom) <= reach {
			return w, in, true
		}
	}
	return 0, winapi.Rect{}, false
}

// RootOwner walks up visible owners to the window that stands for the app.
func RootOwner(h winapi.HWND) winapi.HWND {
	r := winapi.Root(h)
	if r == 0 {
		r = h
	}
	for i := 0; i < 16; i++ {
		o := winapi.Owner(r)
		if o == 0 || !winapi.IsWindowVisible(o) {
			break
		}
		r = o
	}
	return r
}

func itoa(v uint32) string {
	if v == 0 {
		return "0"
	}
	var b [10]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}
