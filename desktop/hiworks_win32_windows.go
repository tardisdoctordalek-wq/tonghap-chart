//go:build windows

package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	processQueryLimitedInfo = 0x1000

	swMinimize = 6
	swShow     = 5
	swRestore  = 9

	inputMouse    = 0
	inputKeyboard = 1

	mouseEventMove        = 0x0001
	mouseEventLeftDown    = 0x0002
	mouseEventLeftUp      = 0x0004
	mouseEventVirtualDesk = 0x4000
	mouseEventAbsolute    = 0x8000

	keyEventKeyUp = 0x0002

	vkReturn  = 0x0D
	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12
	vkV       = 0x56

	smCxScreen        = 0
	smCyScreen        = 1
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCxVirtualScreen = 78
	smCyVirtualScreen = 79

	maxClipboardUTF16Units = 1024 * 1024
)

var (
	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindow                 = user32.NewProc("IsWindow")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsIconic                 = user32.NewProc("IsIconic")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procShowWindow               = user32.NewProc("ShowWindow")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procSendInput                = user32.NewProc("SendInput")
	procGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	procGetClipboardData         = user32.NewProc("GetClipboardData")

	procGetCurrentThreadId         = kernel32.NewProc("GetCurrentThreadId")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procGlobalSize                 = kernel32.NewProc("GlobalSize")
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

// Windows INPUT union layout (sizeof == 40 bytes on amd64, 28 bytes on 386).
// Go aligns uintptr naturally (8 bytes on 64-bit, 4 bytes on 32-bit), matching Windows ABI.
type mouseInput struct {
	dx          int32
	dy          int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type winMouseInput struct {
	typ uint32
	mi  mouseInput
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type winKeybdInput struct {
	typ  uint32
	ki   keybdInput
	_pad [8]byte
}

// Compile-time size verification for Windows INPUT structs (40 on 64-bit, 28 on 32-bit).
const expectedWinInputSize = 16 + 3*unsafe.Sizeof(uintptr(0))

var (
	_ [expectedWinInputSize - unsafe.Sizeof(winMouseInput{})]byte
	_ [unsafe.Sizeof(winMouseInput{}) - expectedWinInputSize]byte
	_ [expectedWinInputSize - unsafe.Sizeof(winKeybdInput{})]byte
	_ [unsafe.Sizeof(winKeybdInput{}) - expectedWinInputSize]byte
)

var (
	enumWindowsOnce     sync.Once
	enumWindowsCallback uintptr
	enumWindowsMu       sync.Mutex
	enumWindowsResult   []WindowInfo
)

// Win32WindowBackend implements WindowBackend using direct Win32 API calls.
type Win32WindowBackend struct{}

func ensureEnumWindowsCallback() uintptr {
	enumWindowsOnce.Do(func() {
		enumWindowsCallback = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
			if r, _, _ := procIsWindowVisible.Call(hwnd); r == 0 {
				return 1
			}
			if info := buildWindowInfo(hwnd); info != nil {
				enumWindowsResult = append(enumWindowsResult, *info)
			}
			return 1
		})
	})
	return enumWindowsCallback
}

func queryProcessName(hwnd uintptr) string {
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	hProc, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if hProc == 0 {
		return ""
	}
	defer procCloseHandle.Call(hProc)

	buf := make([]uint16, 512)
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 || size == 0 {
		return ""
	}
	return filepath.Base(syscall.UTF16ToString(buf[:size]))
}

func buildWindowInfo(hwnd uintptr) *WindowInfo {
	if hwnd == 0 {
		return nil
	}
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return nil
	}
	length, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if length == 0 {
		return nil
	}
	buf := make([]uint16, int(length)+1)
	copied, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if copied == 0 {
		return nil
	}
	title := strings.TrimSpace(syscall.UTF16ToString(buf[:copied]))
	if title == "" {
		return nil
	}
	isMin := false
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		isMin = true
	}
	var rect WindowRect
	var rc winRect
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r != 0 {
		rect = WindowRect{
			Left:   int(rc.Left),
			Top:    int(rc.Top),
			Right:  int(rc.Right),
			Bottom: int(rc.Bottom),
		}
	}
	procName := queryProcessName(hwnd)

	return &WindowInfo{
		HWND:        uint64(hwnd),
		Title:       title,
		ProcessName: procName,
		IsMinimized: isMin,
		Rect:        rect,
	}
}

func (b *Win32WindowBackend) ListWindows() []WindowInfo {
	cb := ensureEnumWindowsCallback()
	enumWindowsMu.Lock()
	defer enumWindowsMu.Unlock()

	enumWindowsResult = make([]WindowInfo, 0, 32)
	_, _, _ = procEnumWindows.Call(cb, 0)
	out := make([]WindowInfo, len(enumWindowsResult))
	copy(out, enumWindowsResult)
	enumWindowsResult = nil
	return out
}

func (b *Win32WindowBackend) GetForegroundWindow() *WindowInfo {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return nil
	}
	return buildWindowInfo(hwnd)
}

func (b *Win32WindowBackend) ActivateWindow(hwnd uint64) bool {
	if hwnd == 0 {
		return false
	}
	target := uintptr(hwnd)
	if r, _, _ := procIsWindow.Call(target); r == 0 {
		return false
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if r, _, _ := procIsIconic.Call(target); r != 0 {
		_, _, _ = procShowWindow.Call(target, swRestore)
		time.Sleep(120 * time.Millisecond)
	} else {
		_, _, _ = procShowWindow.Call(target, swShow)
	}

	fgHwnd, _, _ := procGetForegroundWindow.Call()
	curTid, _, _ := procGetCurrentThreadId.Call()
	var fgTid uintptr
	if fgHwnd != 0 {
		fgTid, _, _ = procGetWindowThreadProcessId.Call(fgHwnd, 0)
	}
	targetTid, _, _ := procGetWindowThreadProcessId.Call(target, 0)

	attachedFg := false
	attachedTarget := false
	defer func() {
		if attachedFg {
			_, _, _ = procAttachThreadInput.Call(fgTid, curTid, 0)
		}
		if attachedTarget {
			_, _, _ = procAttachThreadInput.Call(targetTid, curTid, 0)
		}
	}()

	if fgTid != 0 && fgTid != curTid {
		if r, _, _ := procAttachThreadInput.Call(fgTid, curTid, 1); r != 0 {
			attachedFg = true
		}
	}
	if targetTid != 0 && targetTid != curTid && targetTid != fgTid {
		if r, _, _ := procAttachThreadInput.Call(targetTid, curTid, 1); r != 0 {
			attachedTarget = true
		}
	}

	_, _, _ = procBringWindowToTop.Call(target)
	if r, _, _ := procSetForegroundWindow.Call(target); r != 0 {
		return true
	}
	curFg, _, _ := procGetForegroundWindow.Call()
	return curFg == target
}

func getSystemMetricInt(idx int) int {
	r, _, _ := procGetSystemMetrics.Call(uintptr(idx))
	return int(int32(r))
}

func (b *Win32WindowBackend) ClickPoint(x, y int) bool {
	vx := getSystemMetricInt(smXVirtualScreen)
	vy := getSystemMetricInt(smYVirtualScreen)
	vw := getSystemMetricInt(smCxVirtualScreen)
	if vw <= 0 {
		vw = getSystemMetricInt(smCxScreen)
	}
	if vw <= 0 {
		vw = 1
	}
	vh := getSystemMetricInt(smCyVirtualScreen)
	if vh <= 0 {
		vh = getSystemMetricInt(smCyScreen)
	}
	if vh <= 0 {
		vh = 1
	}

	denomX := vw - 1
	if denomX < 1 {
		denomX = 1
	}
	denomY := vh - 1
	if denomY < 1 {
		denomY = 1
	}
	normX := int(((int64(x-vx)*65535 + int64(denomX)/2) / int64(denomX)))
	normY := int(((int64(y-vy)*65535 + int64(denomY)/2) / int64(denomY)))
	normX = clampInt(normX, 0, 65535)
	normY = clampInt(normY, 0, 65535)

	events := [3]winMouseInput{
		{
			typ: inputMouse,
			mi: mouseInput{
				dx:      int32(normX),
				dy:      int32(normY),
				dwFlags: mouseEventMove | mouseEventAbsolute | mouseEventVirtualDesk,
			},
		},
		{
			typ: inputMouse,
			mi:  mouseInput{dwFlags: mouseEventLeftDown},
		},
		{
			typ: inputMouse,
			mi:  mouseInput{dwFlags: mouseEventLeftUp},
		},
	}
	sent, _, _ := procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(events[0]),
	)
	return sent == uintptr(len(events))
}

func (b *Win32WindowBackend) SendCtrlV() bool {
	events := [4]winKeybdInput{
		{typ: inputKeyboard, ki: keybdInput{wVk: vkControl}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkV}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkV, dwFlags: keyEventKeyUp}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkControl, dwFlags: keyEventKeyUp}},
	}
	sent, _, _ := procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(events[0]),
	)
	return sent == uintptr(len(events))
}

func (b *Win32WindowBackend) SendEnter() bool {
	events := [2]winKeybdInput{
		{typ: inputKeyboard, ki: keybdInput{wVk: vkReturn}},
		{typ: inputKeyboard, ki: keybdInput{wVk: vkReturn, dwFlags: keyEventKeyUp}},
	}
	sent, _, _ := procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(events[0]),
	)
	return sent == uintptr(len(events))
}

func (b *Win32WindowBackend) MinimizeWindow(hwnd uint64) {
	if hwnd == 0 {
		return
	}
	_, _, _ = procShowWindow.Call(uintptr(hwnd), swMinimize)
}

func (b *Win32WindowBackend) GetClipboardText() string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := openClipboardWithRetry(); err != nil {
		return ""
	}
	defer procCloseClipboard.Call()

	hMem, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if hMem == 0 {
		return ""
	}
	byteSize, _, _ := procGlobalSize.Call(hMem)
	if byteSize < 2 {
		return ""
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(hMem)

	units := int(byteSize / 2)
	if units > maxClipboardUTF16Units {
		units = maxClipboardUTF16Units
	}
	u16 := make([]uint16, units)
	_, _, _ = procRtlMoveMemory.Call(
		uintptr(unsafe.Pointer(&u16[0])),
		ptr,
		uintptr(units*2),
	)
	return syscall.UTF16ToString(u16)
}

func (b *Win32WindowBackend) SetClipboardText(text string) error {
	return setClipboardText(text)
}

func (b *Win32WindowBackend) ClearClipboard() error {
	return clearClipboard()
}

func (b *Win32WindowBackend) WaitModifiersReleased(timeout time.Duration) {
	if timeout <= 0 {
		return
	}
	deadline := time.Now().Add(timeout)
	for {
		ctrl, _, _ := procGetAsyncKeyState.Call(vkControl)
		shift, _, _ := procGetAsyncKeyState.Call(vkShift)
		alt, _, _ := procGetAsyncKeyState.Call(vkMenu)
		if (ctrl&0x8000) == 0 && (shift&0x8000) == 0 && (alt&0x8000) == 0 {
			return
		}
		if !time.Now().Before(deadline) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
}
