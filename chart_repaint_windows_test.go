package main

import (
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func TestChartHoverClearsTheEntirePreviousNote(t *testing.T) {
	if os.Getenv("APPCLOCK_GUI_TEST") != "1" {
		t.Skip("requires Windows drawing")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := syscall.UTF16PtrFromString("Static")
	hwnd, _, err := createWindow.Call(0x08000080, uintptr(unsafe.Pointer(class)), 0, 0x90000000, ^uintptr(4999), ^uintptr(4999), 1530, 168, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer destroyWindow.Call(hwnd)
	getUpdateRect := user.NewProc("GetUpdateRect")
	validateRect := user.NewProc("ValidateRect")
	chart := historyChart{handle: hwnd, scale: 144, hover: -1, selected: -1, bars: make([]usageBucket, 24)}
	w, h := clientSize(hwnd)
	want := materialRect(0, 0, w, h)
	for _, index := range []int{0, 11, 12, 15, 23, -1} {
		validateRect.Call(hwnd, 0)
		chart.updateHover(index)
		var update [4]int32
		ok, _, _ := getUpdateRect.Call(hwnd, uintptr(unsafe.Pointer(&update)), 0)
		if ok == 0 || update != want {
			t.Fatalf("hover %d leaves previous note fragments: update = %v, want entire chart %v", index, update, want)
		}
	}
	validateRect.Call(hwnd, 0)
	chart.updateHover(-1)
	if ok, _, _ := getUpdateRect.Call(hwnd, 0, 0); ok != 0 {
		t.Fatal("stationary hover should not repaint")
	}
}
