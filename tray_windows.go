package main

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	shell                 = syscall.NewLazyDLL("shell32.dll")
	shellNotifyIcon       = shell.NewProc("Shell_NotifyIconW")
	newMutex              = kernel.NewProc("CreateMutexW")
	findWindow            = user.NewProc("FindWindowW")
	registerWindowMessage = user.NewProc("RegisterWindowMessageW")
	allowForeground       = user.NewProc("AllowSetForegroundWindow")
	setForeground         = user.NewProc("SetForegroundWindow")
	loadIcon              = user.NewProc("LoadIconW")
	createIcon            = user.NewProc("CreateIcon")
	destroyIcon           = user.NewProc("DestroyIcon")
	createPopupMenu       = user.NewProc("CreatePopupMenu")
	appendMenu            = user.NewProc("AppendMenuW")
	trackPopupMenu        = user.NewProc("TrackPopupMenu")
	destroyMenu           = user.NewProc("DestroyMenu")
	getCursorPos          = user.NewProc("GetCursorPos")
	registry              = syscall.NewLazyDLL("advapi32.dll")
	setRegistryValue      = registry.NewProc("RegSetValueExW")
	deleteRegistryValue   = registry.NewProc("RegDeleteValueW")
)

const (
	wmTrayAction    = 0x8002
	wmShowDashboard = 0x8003
	trayOpenID      = 201
	trayPauseID     = 202
	trayStartupID   = 203
	trayExitID      = 204
	trayAPIID       = 205
	showHidden      = 0
	showRestored    = 9
	notifyAdd       = 0
	notifyModify    = 1
	notifyDelete    = 2
	notifyFocus     = 3
	notifyVersion   = 4
)

func dashboardClassName(filename string) (string, error) {
	path, err := filepath.Abs(filename)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(strings.ToLower(path)))
	return fmt.Sprintf("AppClockDashboard-%x", sum[:8]), nil
}

// Used for upgrades so the collector can save its final snapshot before replacing
// the executable. Closing the window normally just hides it in the tray.
func quitDashboard(filename string) error {
	name, err := dashboardClassName(filename)
	if err != nil {
		return err
	}
	class, _ := syscall.UTF16PtrFromString(name)
	hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), 0)
	if hwnd == 0 {
		return nil
	}
	process, err := syscall.OpenProcess(0x00100000, false, windowPID(hwnd)) // SYNCHRONIZE
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(process)
	if ok, _, err := postMessage.Call(hwnd, wmCommand, trayExitID, 0); ok == 0 {
		return err
	}
	result, err := syscall.WaitForSingleObject(process, 10000)
	if err != nil {
		return err
	}
	if result != 0 {
		return fmt.Errorf("Chrona 尚未完成保存和退出，请稍后重试")
	}
	return nil
}

func dashboardInstance(filename string, hidden bool) (string, syscall.Handle, error) {
	className, err := dashboardClassName(filename)
	if err != nil {
		return "", 0, err
	}
	mutexName, _ := syscall.UTF16PtrFromString(`Local\` + className)
	handle, _, callErr := newMutex.Call(0, 0, uintptr(unsafe.Pointer(mutexName)))
	runtime.KeepAlive(mutexName)
	if handle == 0 {
		return "", 0, callErr
	}
	if callErr != syscall.ERROR_ALREADY_EXISTS {
		return className, syscall.Handle(handle), nil
	}
	syscall.CloseHandle(syscall.Handle(handle))
	if hidden {
		return "", 0, nil
	}
	class, _ := syscall.UTF16PtrFromString(className)
	for range 30 {
		hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), 0)
		if hwnd != 0 {
			allowForeground.Call(uintptr(windowPID(hwnd)))
			if sent, _, _ := postMessage.Call(hwnd, wmShowDashboard, 0, 0); sent != 0 {
				return "", 0, nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return "", 0, fmt.Errorf("正在启动 Chrona，请稍后再试")
}

type notifyIconData struct {
	size                uint32
	window              uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	infoTitle           [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloonIcon         uintptr
}

type trayIcon struct {
	data   notifyIconData
	active bool
}

func (tray *trayIcon) notify(command uintptr) bool {
	ok, _, _ := shellNotifyIcon.Call(command, uintptr(unsafe.Pointer(&tray.data)))
	return ok != 0
}

func (tray *trayIcon) add() {
	tray.active = tray.notify(notifyAdd) || tray.notify(notifyModify)
	if tray.active {
		tray.notify(notifyVersion)
	}
}

func (tray *trayIcon) tooltip(text string) {
	clear(tray.data.tip[:])
	tip, _ := syscall.UTF16FromString(text)
	copy(tray.data.tip[:len(tray.data.tip)-1], tip)
	if tray.active {
		tray.notify(notifyModify)
	}
}

func clockIcon(instance uintptr) (uintptr, bool) {
	const size = 32
	var transparent [size * size / 8]byte
	var pixels [size * size * 4]byte
	for y := range size {
		for x := range size {
			dx, dy := 2*x-31, 2*y-31
			row := size - 1 - y
			radius := dx*dx + dy*dy
			if radius > 29*29 {
				transparent[row*4+x/8] |= byte(0x80 >> (x % 8))
				continue
			}
			pos := (row*size + x) * 4
			hand := x >= 14 && x <= 17 && y >= 7 && y <= 17 ||
				x >= 16 && x <= 23 && absInt(y-15-(x-16)/2) <= 1
			tone := uintptr(colorPaper)
			switch {
			case hand || radius >= 25*25:
				tone = colorInk
			case radius > 22*22 && (x+y)%3 == 0:
				tone = colorPencil
			case (x+y)%5 == 0:
				tone = pencilMix(colorPaper, colorClay, 39)
			}
			pixels[pos], pixels[pos+1], pixels[pos+2], pixels[pos+3] = byte(tone>>16), byte(tone>>8), byte(tone), 255
		}
	}
	icon, _, _ := createIcon.Call(instance, size, size, 1, 32,
		uintptr(unsafe.Pointer(&transparent[0])), uintptr(unsafe.Pointer(&pixels[0])))
	if icon != 0 {
		return icon, true
	}
	icon, _, _ = loadIcon.Call(0, 32512) // IDI_APPLICATION
	return icon, false
}

func (tray *trayIcon) menu(paused, canPause, offerStartup, apiOn bool) uint16 {
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return 0
	}
	defer destroyMenu.Call(menu)
	add := func(id, flags uintptr, title string) {
		text, _ := syscall.UTF16PtrFromString(title)
		appendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(text)))
	}
	add(trayOpenID, 0, "打开 Chrona")
	var pauseFlags uintptr
	if !canPause {
		pauseFlags = 1 // MF_GRAYED
	}
	if paused {
		add(trayPauseID, pauseFlags, "继续记录")
	} else {
		add(trayPauseID, pauseFlags, "暂停记录")
	}
	if offerStartup {
		var flags uintptr
		if enabled, _ := startupEnabled(); enabled {
			flags = 8 // MF_CHECKED
		}
		add(trayStartupID, flags, "登录时启动")
		if apiOn {
			add(trayAPIID, 0, "关闭本机 API")
		} else {
			add(trayAPIID, 0, "开启本机 API")
		}
	}
	add(0, 0x800, "")
	add(trayExitID, 0, "退出 Chrona")
	var position [2]int32
	getCursorPos.Call(uintptr(unsafe.Pointer(&position)))
	setForeground.Call(tray.data.window)
	selected, _, _ := trackPopupMenu.Call(menu, 0x0182, uintptr(position[0]), uintptr(position[1]),
		0, tray.data.window, 0)
	postMessage.Call(tray.data.window, 0, 0, 0)
	if selected == 0 {
		tray.notify(notifyFocus)
	}
	return uint16(selected)
}
