package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel               = syscall.NewLazyDLL("kernel32.dll")
	user                 = syscall.NewLazyDLL("user32.dll")
	wts                  = syscall.NewLazyDLL("wtsapi32.dll")
	processIDToSessionID = kernel.NewProc("ProcessIdToSessionId")
	queryFullProcessName = kernel.NewProc("QueryFullProcessImageNameW")
	queryAwakeTime       = kernel.NewProc("QueryUnbiasedInterruptTime")
	getTickCount         = kernel.NewProc("GetTickCount64")
	getLastInput         = user.NewProc("GetLastInputInfo")
	getModuleHandle      = kernel.NewProc("GetModuleHandleW")
	lockFile             = kernel.NewProc("LockFileEx")
	registerClass        = user.NewProc("RegisterClassW")
	createWindow         = user.NewProc("CreateWindowExW")
	destroyWindow        = user.NewProc("DestroyWindow")
	defaultWindowProc    = user.NewProc("DefWindowProcW")
	getMessage           = user.NewProc("GetMessageW")
	dispatchMessage      = user.NewProc("DispatchMessageW")
	postMessage          = user.NewProc("PostMessageW")
	postQuitMessage      = user.NewProc("PostQuitMessage")
	getForegroundWindow  = user.NewProc("GetForegroundWindow")
	getWindowProcessID   = user.NewProc("GetWindowThreadProcessId")
	setWinEventHook      = user.NewProc("SetWinEventHook")
	unhookWinEvent       = user.NewProc("UnhookWinEvent")
	registerSession      = wts.NewProc("WTSRegisterSessionNotification")
	unregisterSession    = wts.NewProc("WTSUnRegisterSessionNotification")
)

const (
	wmClose               = 0x0010
	wmPowerBroadcast      = 0x0218
	wmSessionChange       = 0x02B1
	powerSuspend          = 0x0004
	powerResumeSuspend    = 0x0007
	powerResumeAutomatic  = 0x0012
	sessionLock           = 0x0007
	sessionUnlock         = 0x0008
	eventSystemForeground = 0x0003
	winEventOutOfContext  = 0
	processQueryLimited   = 0x1000
)

type windowClass struct {
	style                   uint32
	procedure               uintptr
	classExtra, windowExtra int32
	instance, icon, cursor  uintptr
	background, menu, name  uintptr
}

type windowMessage struct {
	window         uintptr
	message        uint32
	wParam, lParam uintptr
	tick           uint32
	x, y           int32
	private        uint32
}

type desktopNotice struct {
	kind string
	at   time.Time
	pid  uint32
}

var errCollectorBusy = errors.New("已有采集器正在写入此数据库")

func acquireCollector(filename string) (*os.File, error) {
	file, err := os.OpenFile(filename+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	var region syscall.Overlapped
	const exclusiveImmediate = 3
	ok, _, callErr := lockFile.Call(file.Fd(), exclusiveImmediate, 0, 1, 0, uintptr(unsafe.Pointer(&region)))
	if ok == 0 {
		file.Close()
		if callErr == syscall.Errno(33) { // ERROR_LOCK_VIOLATION
			return nil, errCollectorBusy
		}
		return nil, fmt.Errorf("锁定采集数据库: %w", callErr)
	}
	return file, nil
}

func desktopEvents(ctx context.Context, notices chan<- desktopNotice, reportWarning func(string)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	emit := func(notice desktopNotice) {
		select {
		case notices <- notice:
		case <-ctx.Done():
		}
	}
	className, err := syscall.UTF16PtrFromString("AppClockCollectorWindow")
	if err != nil {
		return err
	}
	instance, _, _ := getModuleHandle.Call(0)
	class := windowClass{instance: instance, name: uintptr(unsafe.Pointer(className))}
	class.procedure = syscall.NewCallback(func(hwnd, message, wParam, lParam uintptr) uintptr {
		switch message {
		case wmClose:
			postQuitMessage.Call(0)
			return 0
		case wmPowerBroadcast:
			switch wParam {
			case powerSuspend:
				emit(desktopNotice{kind: "sleep", at: time.Now()})
			case powerResumeSuspend, powerResumeAutomatic:
				emit(desktopNotice{kind: "wake", at: time.Now()})
			}
			return 1
		case wmSessionChange:
			switch wParam {
			case sessionLock:
				emit(desktopNotice{kind: "lock", at: time.Now()})
			case sessionUnlock:
				emit(desktopNotice{kind: "unlock", at: time.Now()})
			}
			return 0
		}
		value, _, _ := defaultWindowProc.Call(hwnd, message, wParam, lParam)
		return value
	})
	atom, _, callErr := registerClass.Call(uintptr(unsafe.Pointer(&class)))
	runtime.KeepAlive(className)
	if atom == 0 {
		return fmt.Errorf("注册采集窗口: %w", callErr)
	}
	hwnd, _, callErr := createWindow.Call(0, atom, 0, 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		return fmt.Errorf("创建采集窗口: %w", callErr)
	}
	defer destroyWindow.Call(hwnd)
	if ok, _, err := registerSession.Call(hwnd, 0); ok != 0 {
		defer unregisterSession.Call(hwnd)
	} else {
		reportWarning(fmt.Sprintf("锁屏通知不可用 (%v)，采集器将根据可识别的前台窗口记录", err))
	}
	callback := syscall.NewCallback(func(hook, event, window, object, child, thread, tick uintptr) uintptr {
		now := time.Now()
		currentTick, _, _ := getTickCount.Call()
		elapsed := uint32(currentTick) - uint32(tick)
		if elapsed < 60000 {
			now = now.Add(-time.Duration(elapsed) * time.Millisecond)
		}
		emit(desktopNotice{kind: "focus", at: now, pid: windowPID(window)})
		return 0
	})
	hook, _, callErr := setWinEventHook.Call(eventSystemForeground, eventSystemForeground, 0, callback, 0, 0, winEventOutOfContext)
	if hook == 0 {
		reportWarning(fmt.Sprintf("前台切换订阅失败 (%v)，将使用定期扫描", callErr))
	} else {
		defer unhookWinEvent.Call(hook)
	}
	stopped := make(chan struct{})
	defer close(stopped)
	go func() {
		select {
		case <-ctx.Done():
			postMessage.Call(hwnd, wmClose, 0, 0)
		case <-stopped:
		}
	}()
	var message windowMessage
	for {
		result, _, callErr := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case 0:
			return nil
		case -1:
			return fmt.Errorf("读取窗口消息: %w", callErr)
		default:
			dispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
		}
	}
}

func foregroundPID() uint32 {
	window, _, _ := getForegroundWindow.Call()
	return windowPID(window)
}

func windowPID(window uintptr) uint32 {
	var pid uint32
	if window != 0 {
		getWindowProcessID.Call(window, uintptr(unsafe.Pointer(&pid)))
	}
	return pid
}

func sessionOf(pid uint32) (uint32, bool) {
	var id uint32
	ok, _, _ := processIDToSessionID.Call(uintptr(pid), uintptr(unsafe.Pointer(&id)))
	return id, ok != 0
}

func awakeTime() (time.Duration, bool) {
	var units uint64
	ok, _, _ := queryAwakeTime.Call(uintptr(unsafe.Pointer(&units)))
	return time.Duration(units) * 100 * time.Nanosecond, ok != 0
}

func lastInputAge() (uint32, time.Duration, bool) {
	info := [2]uint32{8, 0} // LASTINPUTINFO
	ok, _, _ := getLastInput.Call(uintptr(unsafe.Pointer(&info[0])))
	if ok == 0 {
		return 0, 0, false
	}
	ticks, _, _ := getTickCount.Call()
	return info[1], time.Duration(uint32(ticks)-info[1]) * time.Millisecond, true
}

type processInfo struct {
	name, path string
	birth      time.Time
}

func inspectProcess(pid uint32, name string, previous processInfo) processInfo {
	info := processInfo{name: name}
	handle, err := syscall.OpenProcess(processQueryLimited, false, pid)
	if err != nil {
		return info
	}
	defer syscall.CloseHandle(handle)

	var creation, exit, kernelTime, userTime syscall.Filetime
	if syscall.GetProcessTimes(handle, &creation, &exit, &kernelTime, &userTime) == nil {
		info.birth = time.Unix(0, creation.Nanoseconds()).UTC()
		// A PID can be reused. The creation time must match before reusing its image path.
		if previous.path != "" && info.birth.Equal(previous.birth) {
			return previous
		}
	}
	buffer := make([]uint16, 1024)
	for {
		size := uint32(len(buffer))
		ok, _, callErr := queryFullProcessName.Call(
			uintptr(handle), 0, uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&size)),
		)
		if ok != 0 {
			info.path = syscall.UTF16ToString(buffer[:size])
			info.name = filepath.Base(info.path)
			break
		}
		if callErr != syscall.ERROR_INSUFFICIENT_BUFFER || len(buffer) >= 32768 {
			break
		}
		buffer = make([]uint16, len(buffer)*2)
	}
	return info
}

func scanProcesses(session uint32, previous map[uint32]processInfo) (map[uint32]processInfo, error) {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer syscall.CloseHandle(snapshot)
	entry := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
	processes := make(map[uint32]processInfo)
	for err = syscall.Process32First(snapshot, &entry); err == nil; err = syscall.Process32Next(snapshot, &entry) {
		pid := entry.ProcessID
		if pid == uint32(os.Getpid()) {
			continue
		}
		if id, ok := sessionOf(pid); ok && id == session {
			processes[pid] = inspectProcess(pid, syscall.UTF16ToString(entry.ExeFile[:]), previous[pid])
		}
	}
	if !errors.Is(err, syscall.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return processes, nil
}

func applicationFor(info processInfo) (application, bool) {
	name := strings.ToLower(strings.TrimSpace(info.name))
	if name == "" {
		return application{}, false
	}
	switch name {
	case "explorer.exe", "applicationframehost.exe", "shellexperiencehost.exe", "startmenuexperiencehost.exe",
		"searchhost.exe", "searchapp.exe", "textinputhost.exe", "dwm.exe", "conhost.exe", "openconsole.exe",
		"runtimebroker.exe", "svchost.exe", "winlogon.exe", "csrss.exe", "win32kbase.sys",
		"ctfmon.exe", "audiodg.exe", "dllhost.exe", "taskhostw.exe", "sihost.exe", "fontdrvhost.exe",
		"backgroundtaskhost.exe", "crashpad_handler.exe", "werfault.exe", "wermgr.exe":
		return application{}, false
	}
	path := strings.ToLower(info.path)
	if strings.Contains(path, `\wallpaper_engine\`) {
		switch name {
		case "wallpaper32.exe", "wallpaper64.exe", "wallpaperui.exe", "webwallpaper32.exe":
			return application{"wallpaper-engine", "Wallpaper Engine", info.birth}, true
		}
	}
	if path == "" {
		path = "exe:" + name
	}
	return application{path, strings.TrimSuffix(info.name, filepath.Ext(info.name)), info.birth}, true
}

func summarizeProcesses(processes map[uint32]processInfo, focus uint32) (map[string]application, string, bool) {
	apps := make(map[string]application)
	var focused string
	for pid, proc := range processes {
		app, ok := applicationFor(proc)
		if !ok {
			continue
		}
		previous, found := apps[app.key]
		if !found || (!app.birth.IsZero() && (previous.birth.IsZero() || app.birth.Before(previous.birth))) {
			apps[app.key] = app
		}
		if pid == focus {
			focused = app.key
		}
	}
	return apps, focused, focus != 0
}
