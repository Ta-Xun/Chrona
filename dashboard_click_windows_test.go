package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestDashboardDateButtons(t *testing.T) {
	if os.Getenv("APPCLOCK_GUI_TEST") != "1" {
		t.Skip("requires an interactive Windows desktop")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	getChild := user.NewProc("GetDlgItem")
	isVisible := user.NewProc("IsWindowVisible")
	sendTimeout := user.NewProc("SendMessageTimeoutW")
	for _, button := range []struct {
		label string
		id    uintptr
	}{
		{"yesterday", dashboardPeriodID + 1}, {"week", dashboardPeriodID + 2},
	} {
		t.Run(button.label, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "usage.sqlite3")
			sum := sha256.Sum256([]byte(strings.ToLower(db)))
			name, err := syscall.UTF16PtrFromString(fmt.Sprintf("AppClockDashboard-%x", sum[:8]))
			if err != nil {
				t.Fatal(err)
			}
			app := exec.Command(executable, "-test.run=^TestDashboardChildProcess$")
			app.Env = append(os.Environ(), "APPCLOCK_TEST_DATABASE="+db)
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			var window uintptr
			t.Cleanup(func() {
				if window != 0 {
					postMessage.Call(window, wmCommand, trayExitID, 0)
				}
				done := make(chan error, 1)
				go func() { done <- app.Wait() }()
				select {
				case <-done:
				case <-time.After(2 * time.Second):
					_ = app.Process.Kill()
					<-done
				}
			})
			var dateButton uintptr
			for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
				window, _, _ = findWindow.Call(uintptr(unsafe.Pointer(name)), 0)
				if dateButton, _, _ = getChild.Call(window, button.id); dateButton != 0 {
					if visible, _, _ := isVisible.Call(dateButton); visible != 0 {
						break
					}
					dateButton = 0
				}
				time.Sleep(20 * time.Millisecond)
			}
			runtime.KeepAlive(name)
			if dateButton == 0 {
				t.Fatal("date button did not appear")
			}
			send := func(target, message uintptr) uintptr {
				t.Helper()
				var result uintptr
				const abortIfHung = 0x0002
				if ok, _, err := sendTimeout.Call(target, message, 0, 0, abortIfHung, 900, uintptr(unsafe.Pointer(&result))); ok == 0 {
					t.Fatalf("window stopped processing message %#x: %v", message, err)
				}
				return result
			}
			today, _, _ := getChild.Call(window, dashboardPeriodID)
			const click, getCheck = 0x00F5, 0x00F0 // BM_CLICK and BM_GETCHECK
			for range 5 {
				send(dateButton, click)
				send(window, 0) // WM_NULL checks that the dashboard is still responsive.
				if send(dateButton, getCheck) != 1 || send(today, getCheck) != 0 {
					t.Fatal("clicked date was not the sole selected date")
				}
				send(today, click)
				if send(today, getCheck) != 1 || send(dateButton, getCheck) != 0 {
					t.Fatal("returning to today did not restore the selection")
				}
			}
			if button.id == dashboardPeriodID+1 {
				testDashboardSearchFocus(t, window)
			}
		})
	}
}

func testDashboardSearchFocus(t *testing.T, window uintptr) {
	t.Helper()
	search, _, _ := user.NewProc("GetDlgItem").Call(window, dashboardSearchID)
	thread, _, _ := user.NewProc("GetWindowThreadProcessId").Call(window, 0)
	getThreadInfo := user.NewProc("GetGUIThreadInfo")
	type guiThreadInfo struct {
		size, flags                  uint32
		active, focus, capture, menu uintptr
		moveSize, caret              uintptr
		left, top, right, bottom     int32
	}
	assertFocus := func(want bool) {
		t.Helper()
		for deadline := time.Now().Add(750 * time.Millisecond); time.Now().Before(deadline); {
			info := guiThreadInfo{size: uint32(unsafe.Sizeof(guiThreadInfo{}))}
			if ok, _, err := getThreadInfo.Call(thread, uintptr(unsafe.Pointer(&info))); ok == 0 {
				t.Fatalf("GetGUIThreadInfo failed: %v", err)
			}
			if (info.focus == search) == want {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("search focus = %t, want %t", !want, want)
	}
	const leftDown, leftUp = 0x0201, 0x0202
	postMessage.Call(search, leftDown, 1, 6|6<<16)
	postMessage.Call(search, leftUp, 0, 6|6<<16)
	assertFocus(true)
	postMessage.Call(window, leftDown, 1, 5|5<<16)
	postMessage.Call(window, leftUp, 0, 5|5<<16)
	assertFocus(false)
}

func TestDashboardChildProcess(t *testing.T) {
	db := os.Getenv("APPCLOCK_TEST_DATABASE")
	if db == "" {
		return
	}
	if err := showDashboard(db, false, false); err != nil {
		t.Fatal(err)
	}
}
