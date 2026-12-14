package main

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	windowClass = "wailsWindow"
	anyProcess  = 0xFFFFFFFF
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
)

func shareForeground() {
	_, _, _ = procAllowSetForegroundWindow.Call(anyProcess)
}

func activateWindow() {
	if hwnd := ownWindow(); hwnd != 0 {
		_, _, _ = procSetForegroundWindow.Call(uintptr(hwnd))
	}
}

func ownWindow() windows.HWND {
	var found windows.HWND
	self := uint32(os.Getpid())
	name := make([]uint16, 64)
	visit := syscall.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid != self {
			return 1
		}
		if n, err := windows.GetClassName(hwnd, &name[0], int32(len(name))); err != nil || windows.UTF16ToString(name[:n]) != windowClass {
			return 1
		}
		found = hwnd
		return 0
	})
	_ = windows.EnumWindows(visit, nil)
	return found
}
