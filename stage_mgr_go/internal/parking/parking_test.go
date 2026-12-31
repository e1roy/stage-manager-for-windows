//go:build windows

package parking

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/e1roy/stage_manager_for_windows/internal/winapi"
)

// TestJournalFormat reads a journal as every version so far has written
// it. A field renamed would decode with zeros and send windows to the
// corner of the desktop without any error.
func TestJournalFormat(t *testing.T) {
	const old = `[{"Handle":1311234,"HomeX":120,"HomeY":-40,"SpotX":5280,"SpotY":-40}]`
	path := filepath.Join(t.TempDir(), journalName)
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []entry{{Handle: 1311234, HomeX: 120, HomeY: -40, SpotX: 5280, SpotY: -40}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	// And it is written back the same way.
	data, _ := json.Marshal(want)
	if string(data) != old {
		t.Errorf("written as %s, want %s", data, old)
	}
}

func TestWriteJournalReplacesWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", journalName)
	first := []entry{{Handle: 1, HomeX: 10}}
	second := []entry{{Handle: 2, HomeX: 20}, {Handle: 3, HomeX: 30}}
	for _, es := range [][]entry{first, second} {
		if err := writeJournal(path, es); err != nil {
			t.Fatal(err)
		}
	}
	got, err := readJournal(path)
	if err != nil || len(got) != 2 || got[1] != second[1] {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("the file written beside the journal is left over: %v", err)
	}
}

// TestRecoverKeepsBrokenJournal: a journal cut short by a crash is all
// that knows where its windows belong, so it must not be deleted.
func TestRecoverKeepsBrokenJournal(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	broken := []byte(`[{"Handle":1311234,"HomeX":12`)
	if err := os.WriteFile(s.journal, broken, 0o644); err != nil {
		t.Fatal(err)
	}
	s.Recover()
	kept, err := os.ReadFile(s.journal + ".bad")
	if err != nil || string(kept) != string(broken) {
		t.Fatalf("the broken journal was not kept: %q, %v", kept, err)
	}
}

func TestRecoverRemovesJournalItRead(t *testing.T) {
	s := New(t.TempDir())
	// No such window: nothing to move, and the journal is done with.
	if err := writeJournal(s.journal, []entry{{Handle: 0x7ffffff0}}); err != nil {
		t.Fatal(err)
	}
	s.Recover()
	if _, err := os.Stat(s.journal); !os.IsNotExist(err) {
		t.Errorf("journal still there: %v", err)
	}
}

// TestRecoverSendsParkedHome: the journal's own spot tells that a window
// still sits where it was parked — only that window goes home, and one a
// user has since moved back on their own stays where they put it. Getting
// either way round would strand a window or move a user's window.
func TestRecoverSendsParkedHome(t *testing.T) {
	// The windows answer on the thread that made them, which pumps no
	// messages: everything must stay on that thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := New(t.TempDir())
	home := winapi.Point{X: 100, Y: 100}
	still := hiddenWindow(t)
	defer destroyWindow(still)
	moved := hiddenWindow(t)
	defer destroyWindow(moved)
	// Where they were parked, far off the desktop. The first still sits
	// there; the second its app has since brought back onto the desktop,
	// where it was made, so the journal must leave it be.
	spot := winapi.Point{X: winapi.WindowRect(moved).Right + 5000, Y: 100}
	winapi.Move(still, spot.X, spot.Y)
	entries := []entry{
		{Handle: uint64(still), HomeX: home.X, HomeY: home.Y, SpotX: spot.X, SpotY: spot.Y},
		{Handle: uint64(moved), HomeX: home.X, HomeY: home.Y, SpotX: spot.X, SpotY: spot.Y},
	}
	if err := writeJournal(s.journal, entries); err != nil {
		t.Fatal(err)
	}
	before := winapi.WindowRect(moved)
	s.Recover()
	// land sends the move without waiting: give the window a moment to
	// take it before judging where it ended up.
	for i := 0; i < 50 && at(still).Left != home.X; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if r := at(still); r.Left != home.X || r.Top != home.Y {
		t.Errorf("window still parked stayed at %v, want %v", r, home)
	}
	if r := winapi.WindowRect(moved); r != before {
		t.Errorf("window moved back by its app was sent to %v, want left at %v", r, before)
	}
}

// TestSecondBrokenJournalDoesNotTakeTheFirst: an unreadable journal kept
// aside is all that knows where its windows belong; a second one must
// not take its place, or the first is lost with them.
func TestSecondBrokenJournalDoesNotTakeTheFirst(t *testing.T) {
	s := New(t.TempDir())
	first := []byte(`[{"Handle":1,"HomeX":10`)
	second := []byte(`[{"Handle":2,"HomeX":20`)
	if err := os.WriteFile(s.journal, first, 0o644); err != nil {
		t.Fatal(err)
	}
	s.Recover()
	if err := os.WriteFile(s.journal, second, 0o644); err != nil {
		t.Fatal(err)
	}
	s.Recover()
	kept, err := os.ReadFile(s.journal + ".bad")
	if err != nil || string(kept) != string(first) {
		t.Fatalf("the first broken journal was not kept: %q, %v", kept, err)
	}
	beside := s.journal + ".bad."
	matches, _ := filepath.Glob(beside + "*")
	if len(matches) == 0 {
		t.Error("the second broken journal was dropped")
	}
}

// TestClosedParksNothing: once quitting, nothing goes off the desktop and
// nothing is written to the journal.
func TestClosedParksNothing(t *testing.T) {
	// The window answers on the thread that made it, which pumps no
	// messages: everything must stay on that thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := hiddenWindow(t)
	defer destroyWindow(h)
	s := New(t.TempDir())
	if !s.Park(h) {
		t.Fatal("could not park the test's window at all")
	}
	s.Unpark(h)
	s.Close()
	if s.Park(h) {
		t.Error("parked a window after Close")
	}
	s.Rehome(h, winapi.Rect{Right: 100, Bottom: 100})
	if _, err := os.Stat(s.journal); !os.IsNotExist(err) {
		t.Errorf("journal written after Close: %v", err)
	}
}

// hiddenWindow creates a hidden window of the system's STATIC class on the
// primary display, which nobody sees. It dies only on the thread that made
// it, and a t.Cleanup runs after the test's deferred UnlockOSThread lets
// the goroutine wander: the caller destroys it with a defer, which runs
// first.
func hiddenWindow(t *testing.T) winapi.HWND {
	t.Helper()
	user32 := syscall.NewLazyDLL("user32.dll")
	create := user32.NewProc("CreateWindowExW")
	class, _ := syscall.UTF16PtrFromString("STATIC")
	const wsPopup = 0x80000000
	h, _, err := create.Call(0, uintptr(unsafe.Pointer(class)), 0, wsPopup, 100, 100, 200, 100, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal("CreateWindowExW:", err)
	}
	return winapi.HWND(h)
}

// destroyWindow takes a window down on the thread that made it, where
// DestroyWindow works.
func destroyWindow(h winapi.HWND) {
	syscall.NewLazyDLL("user32.dll").NewProc("DestroyWindow").Call(uintptr(h))
}

// TestReframed: only a window whose frame changed while it was parked is
// asked to work it out again, as Chromium's that lost it; asked of every
// window, some flash as they land.
func TestReframed(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := hiddenWindow(t)
	defer destroyWindow(h)
	p := parked{Frame: winapi.FrameSize(h)}
	if p.reframed(h) {
		t.Error("a window left as it was counts as changed")
	}
	// Now with a border the app did not have as it was parked.
	const gwlStyle, wsPopupBorder = -16, 0x80800000
	style := gwlStyle
	syscall.NewLazyDLL("user32.dll").NewProc("SetWindowLongPtrW").Call(uintptr(h), uintptr(style), wsPopupBorder)
	winapi.SetWindowPos(h, 0, 0, 0, 0, 0, winapi.SwpNoMove|winapi.SwpNoSize|winapi.SwpNoZOrder|winapi.SwpNoActivate|winapi.SwpFrameChanged)
	if !p.reframed(h) {
		t.Error("a frame that changed went unseen")
	}
}

// ownedWindow creates a window owned by owner that shows at x, y, off the
// desktop, where nobody sees it.
func ownedWindow(t *testing.T, owner winapi.HWND, x, y int32) winapi.HWND {
	t.Helper()
	class, _ := syscall.UTF16PtrFromString("STATIC")
	const wsPopup, wsVisible, wsExNoActivate = 0x80000000, 0x10000000, 0x08000000
	h, _, err := syscall.NewLazyDLL("user32.dll").NewProc("CreateWindowExW").Call(wsExNoActivate, uintptr(unsafe.Pointer(class)), 0, wsPopup|wsVisible,
		uintptr(x), uintptr(y), 60, 40, uintptr(owner), 0, 0, 0)
	if h == 0 {
		t.Fatal("CreateWindowExW:", err)
	}
	return winapi.HWND(h)
}

// TestDialogsOfParkedComeHome: a dialog opened while its owner was parked
// opens beside it, off the desktop, and nothing lists it. Every way home
// brings it along, as far from its owner as it was.
func TestDialogsOfParkedComeHome(t *testing.T) {
	for name, home := range map[string]func(s *Service, open func()){
		"unpark": func(s *Service, open func()) {
			open()
			for h := range s.parked {
				s.Unpark(h)
			}
		},
		"quit":             func(s *Service, open func()) { open(); s.RestoreAll(); s.Settle(time.Second) },
		"quit, on the way": func(s *Service, open func()) { s.RestoreAll(); open(); s.Settle(time.Second) },
		"recover":          func(s *Service, open func()) { open(); New(filepath.Dir(s.journal)).Recover() },
		"rescue":           func(s *Service, open func()) { open(); Rescue(filepath.Dir(s.journal)) },
	} {
		t.Run(name, func(t *testing.T) {
			// The windows answer on the thread that made them, which pumps no
			// messages: everything must stay on that thread.
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			h := hiddenWindow(t)
			defer destroyWindow(h)
			was := winapi.WindowRect(h)
			s := New(t.TempDir())
			if !s.Park(h) {
				t.Fatal("could not park the test's window")
			}
			spot := s.parked[h].Spot
			var dialog winapi.HWND
			defer func() { destroyWindow(dialog) }()
			home(s, func() { dialog = ownedWindow(t, h, spot.X+30, spot.Y+20) })
			want := winapi.Point{X: was.Left + 30, Y: was.Top + 20}
			for i := 0; i < 50 && at(dialog).Left != want.X; i++ {
				time.Sleep(10 * time.Millisecond)
			}
			if r := at(dialog); r.Left != want.X || r.Top != want.Y {
				t.Errorf("the dialog is at %v, want %v", r, want)
			}
		})
	}
}

// TestSettleLeavesPlacedDialogs: a palette that hangs mostly off the display
// is home there, and Settle must not take it for one left behind.
func TestSettleLeavesPlacedDialogs(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := hiddenWindow(t)
	defer destroyWindow(h)
	// 15 of its 40 pixels in height show, at the bottom of the desktop.
	desk := winapi.Monitors()[0].Monitor
	dialog := ownedWindow(t, h, desk.Left+300, desk.Bottom-15)
	defer destroyWindow(dialog)
	was := winapi.WindowRect(dialog)
	if !winapi.MostlyOffscreen(was) {
		t.Skip("another display is below the first")
	}
	s := New(t.TempDir())
	if !s.Park(h) || !s.IsParked(dialog) {
		t.Fatal("could not park the test's windows")
	}
	s.RestoreAll()
	s.Settle(time.Second)
	time.Sleep(50 * time.Millisecond)
	if r := winapi.WindowRect(dialog); r != was {
		t.Errorf("the palette is at %v, want %v", r, was)
	}
}

// TestRescueDoesNotWait: the thread that hangs may do so as it lists the
// windows, which only one thread does at a time.
func TestRescueDoesNotWait(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := hiddenWindow(t)
	defer destroyWindow(h)
	was := winapi.WindowRect(h)
	s := New(t.TempDir())
	if !s.Park(h) {
		t.Fatal("could not park the test's window")
	}
	listing, free := make(chan struct{}), make(chan struct{})
	go winapi.EnumWindows(func(winapi.HWND) bool {
		close(listing)
		<-free
		return false
	})
	<-listing
	defer close(free)
	start := time.Now()
	if n := Rescue(filepath.Dir(s.journal)); n != 1 || time.Since(start) > 3*time.Second {
		t.Fatalf("rescued %d windows in %v", n, time.Since(start))
	}
	for i := 0; i < 50 && at(h) != was; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if r := at(h); r != was {
		t.Errorf("the window is at %v, want %v", r, was)
	}
}
