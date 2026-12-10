package tui

import (
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32        = windows.NewLazySystemDLL("kernel32.dll")
	getConsoleTitle = kernel32.NewProc("GetConsoleTitleW")
	setConsoleTitle = kernel32.NewProc("SetConsoleTitleW")
)

func holdNativeTitle(title string) (refresh, restore func()) {
	value, err := windows.UTF16FromString(title)
	if err != nil {
		return nil, func() {}
	}
	var previous [32768]uint16
	length, _, _ := getConsoleTitle.Call(uintptr(unsafe.Pointer(&previous[0])), uintptr(len(previous)))
	setTitle := func() bool {
		ok, _, _ := setConsoleTitle.Call(uintptr(unsafe.Pointer(&value[0])))
		return ok != 0
	}
	if !setTitle() {
		return nil, func() {}
	}
	current := make([]uint16, len(value)+1)
	refresh = func() {
		length, _, _ := getConsoleTitle.Call(uintptr(unsafe.Pointer(&current[0])), uintptr(len(current)))
		if length != uintptr(len(value)-1) || !slices.Equal(current[:length], value[:len(value)-1]) {
			setTitle()
		}
	}
	restore = func() {
		if length < uintptr(len(previous)) {
			setConsoleTitle.Call(uintptr(unsafe.Pointer(&previous[0])))
		}
	}
	return refresh, restore
}
