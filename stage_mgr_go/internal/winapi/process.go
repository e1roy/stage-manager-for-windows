//go:build windows

package winapi

import (
	"syscall"
	"unsafe"
)

// ProcessPath returns the executable of a process, or "" when the process
// cannot be opened, as protected ones cannot.
func ProcessPath(pid uint32) string {
	const processQueryLimitedInformation = 0x1000
	h, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if r, _, _ := procQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

var procGetApplicationUserModelId = kernel32.NewProc("GetApplicationUserModelId")

// PackageAppID returns the AppUserModelID of a packaged app's process (as
// "Microsoft.WindowsCalculator_8wekyb3d8bbwe!App"), or "" for a process
// with no package identity or one that cannot be opened. The executable of
// a packaged app usually holds no icon of its own: its icon is among the
// package's assets, which the shell finds by this ID.
func PackageAppID(pid uint32) string {
	if procGetApplicationUserModelId.Find() != nil {
		return ""
	}
	const processQueryLimitedInformation = 0x1000
	h, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)
	// APPLICATION_USER_MODEL_ID_MAX_LENGTH, terminator included.
	buf := make([]uint16, 130)
	n := uint32(len(buf))
	if r, _, _ := procGetApplicationUserModelId.Call(h, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

var (
	procSHGetPropertyStoreForWindow = shell32.NewProc("SHGetPropertyStoreForWindow")
	procPropVariantClear            = ole32.NewProc("PropVariantClear")
)

// WindowAppID returns the AppUserModelID set on a window, which the taskbar
// groups it by, or "" when it has none. ApplicationFrameHost sets the ID of
// the app it hosts on its frames, so this names a UWP app even while it is
// suspended and its process is not in the frame. COM must be initialized on
// the calling thread, as it is on MyGo's main thread.
func WindowAppID(h HWND) string {
	iidIPropertyStore := syscall.GUID{Data1: 0x886d8eeb, Data2: 0x8cf2, Data3: 0x4446, Data4: [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99}}
	var store *comObject
	if hr, _, _ := procSHGetPropertyStoreForWindow.Call(uintptr(h), uintptr(unsafe.Pointer(&iidIPropertyStore)), uintptr(unsafe.Pointer(&store))); int32(hr) < 0 || store == nil {
		return ""
	}
	defer store.release()
	// PKEY_AppUserModel_ID.
	key := struct {
		fmtid syscall.GUID
		pid   uint32
	}{syscall.GUID{Data1: 0x9f4c2855, Data2: 0x9f79, Data3: 0x4b39, Data4: [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3}}, 5}
	// A PROPVARIANT: the type, three reserved words, then the value.
	var v struct {
		vt       uint16
		reserved [3]uint16
		ptr      *uint16
		pad      uintptr
	}
	const propStoreGetValue, vtLPWSTR = 5, 31
	if store.call(propStoreGetValue, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&v))) < 0 {
		return ""
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&v)))
	if v.vt != vtLPWSTR || v.ptr == nil {
		return ""
	}
	return windowsString(v.ptr)
}

// windowsString reads a NUL-terminated UTF-16 string the system owns.
func windowsString(p *uint16) string {
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), 2*n)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}

// CurrentThreadID returns the calling OS thread's ID.
func CurrentThreadID() uint32 {
	r, _, _ := procGetCurrentThreadId.Call()
	return uint32(r)
}

// LeftButtonDown reports whether the primary mouse button is held.
func LeftButtonDown() bool { return buttonDown(false) }

// RightButtonDown reports whether the secondary mouse button is down.
func RightButtonDown() bool { return buttonDown(true) }

func buttonDown(secondary bool) bool {
	const vkLButton, vkRButton = 0x01, 0x02
	vk := uintptr(vkLButton)
	if secondary != buttonsSwapped() {
		vk = vkRButton
	}
	r, _, _ := procGetAsyncKeyState.Call(vk)
	return r&0x8000 != 0
}

// buttonsSwapped reports whether the user has the mouse's buttons swapped.
func buttonsSwapped() bool {
	const smSwapButton = 23
	r, _, _ := procGetSystemMetrics.Call(smSwapButton)
	return r != 0
}

var procGetCapture = user32.NewProc("GetCapture")

// Capturing reports whether a window of this thread has the pointer to
// itself, as one does while a button pressed on it is down.
func Capturing() bool {
	r, _, _ := procGetCapture.Call()
	return r != 0
}

// Activate brings a window to the foreground. Windows grants that only to
// the process that owns the foreground or got the last input, so two
// workarounds are tried in turn: an empty mouse input, which makes Stage Manager
// the process with the last input without a key or a move reaching an app,
// then borrowing the foreground thread's input state.
func Activate(h HWND) bool {
	if !IsWindow(h) {
		return false
	}
	if IsIconic(h) {
		procShowWindowAsync.Call(uintptr(h), swRestore)
	}
	if boolCall(procSetForegroundWindow, uintptr(h)) {
		return true
	}
	emptyInput()
	if boolCall(procSetForegroundWindow, uintptr(h)) {
		return true
	}
	fg := Foreground()
	if fg == 0 {
		return false
	}
	_, fgThread := ProcessID(fg)
	own := CurrentThreadID()
	if fgThread == 0 || fgThread == own || !boolCall(procAttachThreadInput, uintptr(own), uintptr(fgThread), 1) {
		return false
	}
	defer procAttachThreadInput.Call(uintptr(own), uintptr(fgThread), 0)
	return boolCall(procSetForegroundWindow, uintptr(h))
}

// RegisterWindowMessage returns the message number for a name.
func RegisterWindowMessage(name string) uint32 {
	p, _ := syscall.UTF16PtrFromString(name)
	r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(p)))
	return uint32(r)
}

var procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")

// AllowAnyForeground lets any process take the foreground, as a second
// launch does before it hands over to the running instance.
func AllowAnyForeground() {
	const asfwAny = ^uintptr(0)
	procAllowSetForegroundWindow.Call(asfwAny)
}

var procSendInput = user32.NewProc("SendInput")

// RightClick clicks the secondary button where the pointer is, for the
// window there to take as the user's own click.
func RightClick() {
	// Flags name the buttons as they lie on the mouse, which the user may
	// have swapped.
	const leftDown, leftUp, rightDown, rightUp = 0x02, 0x04, 0x08, 0x10
	down, up := uint32(rightDown), uint32(rightUp)
	if buttonsSwapped() {
		down, up = leftDown, leftUp
	}
	// Two INPUTs as in emptyInput, with dwFlags 20 bytes in.
	var in [2][40]byte
	*(*uint32)(unsafe.Pointer(&in[0][20])) = down
	*(*uint32)(unsafe.Pointer(&in[1][20])) = up
	procSendInput.Call(2, uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
}

// emptyInput sends a mouse input that neither moves nor clicks.
func emptyInput() {
	// INPUT with type INPUT_MOUSE (0) and a zeroed MOUSEINPUT: 40 bytes on
	// 64-bit Windows.
	var in [40]byte
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in))
}
