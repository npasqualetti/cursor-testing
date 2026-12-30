package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procSetDPIAware     = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForSystem = user32.NewProc("GetDpiForSystem")
	procGetSystemMetric = user32.NewProc("GetSystemMetrics")
	procMessageBox      = user32.NewProc("MessageBoxW")
	procOpenClipboard   = user32.NewProc("OpenClipboard")
	procCloseClipboard  = user32.NewProc("CloseClipboard")
	procEmptyClipboard  = user32.NewProc("EmptyClipboard")
	procSetClipboard    = user32.NewProc("SetClipboardData")
	procGlobalAlloc     = kernel32.NewProc("GlobalAlloc")
	procGlobalLock      = kernel32.NewProc("GlobalLock")
	procGlobalUnlock    = kernel32.NewProc("GlobalUnlock")
	procGlobalFree      = kernel32.NewProc("GlobalFree")
	procMoveMemory      = kernel32.NewProc("RtlMoveMemory")
)

const title = "Riftbound Bulk Sorter"

var mainWindow atomic.Uintptr

func showWindow(url, dataDir string) error {
	scale := 1.0
	if procSetDPIAware.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
		procSetDPIAware.Call(^uintptr(3))
	}
	if procGetDpiForSystem.Find() == nil {
		if dpi, _, _ := procGetDpiForSystem.Call(); dpi > 0 {
			scale = float64(dpi) / 96
		}
	}
	width, height := int(1200*scale), int(760*scale)
	sw, _, _ := procGetSystemMetric.Call(0)
	sh, _, _ := procGetSystemMetric.Call(1)
	if sw > 0 && width > int(sw)*9/10 {
		width = int(sw) * 9 / 10
	}
	if sh > 0 && height > int(sh)*85/100 {
		height = int(sh) * 85 / 100
	}

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(dataDir, "webview"),
		WindowOptions: webview2.WindowOptions{
			Title:  title,
			Width:  uint(width),
			Height: uint(height),
			IconId: 1,
			Center: true,
		},
	})
	if w == nil {
		return errors.New("could not open the window. Install the Microsoft Edge WebView2 Runtime and try again")
	}
	defer w.Destroy()
	mainWindow.Store(uintptr(w.Window()))
	w.SetSize(min(int(900*scale), width), min(int(600*scale), height), webview2.HintMin)
	w.Navigate(url)
	w.Run()
	return nil
}

func fatal(err error) {
	msg, _ := windows.UTF16PtrFromString(err.Error())
	caption, _ := windows.UTF16PtrFromString(title)
	procMessageBox.Call(0, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(caption)), 0x10)
}

func copyToClipboard(text string) error {
	data, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	opened := false
	for i := 0; i < 10 && !opened; i++ {
		r, _, _ := procOpenClipboard.Call(mainWindow.Load())
		opened = r != 0
		if !opened {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !opened {
		return errors.New("clipboard is busy")
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()

	size := uintptr(len(data) * 2)
	h, _, err := procGlobalAlloc.Call(0x0002, size) // GMEM_MOVEABLE
	if h == 0 {
		return fmt.Errorf("allocating clipboard memory: %v", err)
	}
	p, _, err := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return fmt.Errorf("locking clipboard memory: %v", err)
	}
	procMoveMemory.Call(p, uintptr(unsafe.Pointer(&data[0])), size)
	procGlobalUnlock.Call(h)
	if r, _, err := procSetClipboard.Call(13, h); r == 0 { // CF_UNICODETEXT
		procGlobalFree.Call(h)
		return fmt.Errorf("setting clipboard: %v", err)
	}
	return nil
}
