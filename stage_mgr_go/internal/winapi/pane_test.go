//go:build windows

package winapi

import (
	"runtime"
	"testing"
)

// TestPane: a pane lets clicks through, never takes the focus, stays out of
// the taskbar, and can host a thumbnail.
func TestPane(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h, src := NewPane(), NewPane()
	defer DestroyPane(src)
	if h == 0 || src == 0 {
		t.Fatal("no window")
	}
	const want = WsExLayered | WsExTransparent | WsExToolWindow | WsExNoActivate
	if ex := ExStyle(h); ex&want != want {
		t.Errorf("extended style %#x lacks some of %#x", ex, want)
	}
	if IsWindowVisible(h) {
		t.Error("it shows before it is asked to")
	}
	th, ok := RegisterThumbnail(h, src)
	if !ok {
		t.Error("DWM shows no thumbnail in it")
	} else {
		th.Unregister()
	}
	DestroyPane(h)
	if IsWindow(h) {
		t.Error("it outlived its end")
	}
	DestroyPane(0)
}
