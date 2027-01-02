//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoActivate = 0x0010

	mbOk        = 0x00000000
	mbIconError = 0x00000010

	swShowNormal = 1
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shcore   = syscall.NewLazyDLL("shcore.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	procOpenClipboard             = user32.NewProc("OpenClipboard")
	procCloseClipboard            = user32.NewProc("CloseClipboard")
	procEmptyClipboard            = user32.NewProc("EmptyClipboard")
	procSetClipboardData          = user32.NewProc("SetClipboardData")
	procRegisterClipboardFormatW  = user32.NewProc("RegisterClipboardFormatW")
	procSetWindowPos              = user32.NewProc("SetWindowPos")
	procSetProcessDpiAwarenessCtx = user32.NewProc("SetProcessDpiAwarenessContext")
	procMessageBoxW               = user32.NewProc("MessageBoxW")

	procGlobalAlloc   = kernel32.NewProc("GlobalAlloc")
	procGlobalLock    = kernel32.NewProc("GlobalLock")
	procGlobalUnlock  = kernel32.NewProc("GlobalUnlock")
	procGlobalFree    = kernel32.NewProc("GlobalFree")
	procRtlMoveMemory = kernel32.NewProc("RtlMoveMemory")

	procSetProcessDpiAwareness = shcore.NewProc("SetProcessDpiAwareness")
	procShellExecuteW          = shell32.NewProc("ShellExecuteW")
)

func openExternalURL(rawURL string) error {
	safeURL, err := validateAllowedExternalURL(rawURL)
	if err != nil {
		return err
	}
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	urlPtr, err := syscall.UTF16PtrFromString(safeURL)
	if err != nil {
		return err
	}
	r, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(urlPtr)),
		0,
		0,
		swShowNormal,
	)
	if r <= 32 {
		return fmt.Errorf("ShellExecuteW failed (%d): %w", r, callErr)
	}
	return nil
}

func enableDpiAwareness() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		r, _, _ := procSetProcessDpiAwarenessCtx.Call(^uintptr(3))
		if r != 0 {
			return
		}
	}
	if procSetProcessDpiAwareness.Find() == nil {
		_, _, _ = procSetProcessDpiAwareness.Call(2)
	}
}

func setWindowTopMost(hwnd uintptr, topMost bool) {
	if hwnd == 0 {
		return
	}
	// HWND_TOPMOST = -1, HWND_NOTOPMOST = -2
	insertAfter := ^uintptr(1)
	if topMost {
		insertAfter = ^uintptr(0)
	}
	_, _, _ = procSetWindowPos.Call(hwnd, insertAfter, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

func showErrorBox(title, message string) {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	mPtr, _ := syscall.UTF16PtrFromString(message)
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(mPtr)), uintptr(unsafe.Pointer(tPtr)), mbOk|mbIconError)
}

func registerFormat(name string) (uintptr, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	id, _, callErr := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
	if id == 0 {
		return 0, fmt.Errorf("RegisterClipboardFormatW(%s) failed: %w", name, callErr)
	}
	return id, nil
}

func openClipboardWithRetry() error {
	for i := 0; i < 8; i++ {
		r, _, _ := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return errors.New("OpenClipboard failed after retries")
}

func putClipboardBytes(format uintptr, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc failed: %w", err)
	}
	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("GlobalLock failed: %w", err)
	}
	_, _, _ = procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	_, _, _ = procGlobalUnlock.Call(hMem)

	res, _, err := procSetClipboardData.Call(format, hMem)
	if res == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData(%d) failed: %w", format, err)
	}
	return nil
}

func utf16NullBytes(s string) ([]byte, error) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, len(u16)*2)
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(buf[i*2:], v)
	}
	return buf, nil
}

func buildCFHTML(fragment string) []byte {
	const headerTpl = "Version:0.9\r\nStartHTML:%010d\r\nEndHTML:%010d\r\nStartFragment:%010d\r\nEndFragment:%010d\r\n"
	const prefix = "<html><body>\r\n<!--StartFragment-->"
	const suffix = "<!--EndFragment-->\r\n</body></html>"

	headerLen := len(fmt.Sprintf(headerTpl, 0, 0, 0, 0))
	startHTML := headerLen
	startFrag := startHTML + len(prefix)
	endFrag := startFrag + len(fragment)
	endHTML := endFrag + len(suffix)

	header := fmt.Sprintf(headerTpl, startHTML, endHTML, startFrag, endFrag)
	full := header + prefix + fragment + suffix
	out := make([]byte, len(full)+1)
	copy(out, full)
	return out
}

// setClipboardTable atomically puts CF_RTF, CF_HTML, and CF_UNICODETEXT on the Windows clipboard.
func setClipboardTable(rtf, htmlFrag, plain string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := openClipboardWithRetry(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()

	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard failed: %w", err)
	}

	if rtf != "" {
		cfRtf, err := registerFormat("Rich Text Format")
		if err != nil {
			return err
		}
		rtfBytes := make([]byte, len(rtf)+1)
		copy(rtfBytes, rtf)
		if err := putClipboardBytes(cfRtf, rtfBytes); err != nil {
			return err
		}
	}

	if htmlFrag != "" {
		cfHtml, err := registerFormat("HTML Format")
		if err == nil {
			_ = putClipboardBytes(cfHtml, buildCFHTML(htmlFrag))
		}
	}

	if plain != "" {
		u16Bytes, err := utf16NullBytes(plain)
		if err == nil {
			_ = putClipboardBytes(cfUnicodeText, u16Bytes)
		}
	}

	return nil
}

// setClipboardText puts UTF-16 text on the Windows clipboard.
func setClipboardText(plain string) error {
	u16Bytes, err := utf16NullBytes(plain)
	if err != nil {
		return err
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := openClipboardWithRetry(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()

	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard failed: %w", err)
	}

	return putClipboardBytes(cfUnicodeText, u16Bytes)
}

// clearClipboard empties the Windows clipboard.
func clearClipboard() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := openClipboardWithRetry(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()

	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard failed: %w", err)
	}
	return nil
}
