package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	commonControls     = syscall.NewLazyDLL("comctl32.dll")
	initCommon         = commonControls.NewProc("InitCommonControlsEx")
	gdi                = syscall.NewLazyDLL("gdi32.dll")
	getStockObject     = gdi.NewProc("GetStockObject")
	createFont         = gdi.NewProc("CreateFontW")
	deleteGDI          = gdi.NewProc("DeleteObject")
	loadCursor         = user.NewProc("LoadCursorW")
	getClientRect      = user.NewProc("GetClientRect")
	getWindowText      = user.NewProc("GetWindowTextW")
	showWindow         = user.NewProc("ShowWindow")
	isIconic           = user.NewProc("IsIconic")
	drawingWindowStyle = user.NewProc("GetWindowLongPtrW")
	sendMessage        = user.NewProc("SendMessageW")
	setWindowText      = user.NewProc("SetWindowTextW")
	messageBox         = user.NewProc("MessageBoxW")
	getDPIForSystem    = user.NewProc("GetDpiForSystem")
	enableWindow       = user.NewProc("EnableWindow")
	translateMessage   = user.NewProc("TranslateMessage")
	isDialogMessage    = user.NewProc("IsDialogMessageW")
	getKeyState        = user.NewProc("GetKeyState")
	setTimer           = user.NewProc("SetTimer")
	killTimer          = user.NewProc("KillTimer")
)

const (
	wmDestroy              = 0x0002
	wmSize                 = 0x0005
	wmSetFont              = 0x0030
	wmCommand              = 0x0111
	wmNotify               = 0x004E
	wmDashboardData        = 0x8001
	wsOverlapped           = 0x00CF0000
	wsChildVisible         = 0x50000000
	wsTabStop              = 0x00010000
	cwUseDefault           = 0x80000000
	lvmDeleteItem          = 0x1008
	lvmSetColWidth         = 0x101E
	lvmSetExStyle          = 0x1036
	lvmInsertItem          = 0x104D
	lvmInsertColumn        = 0x1061
	lvmSetItemText         = 0x1074
	dashboardSortID        = 101
	dashboardSearchID      = 102
	dashboardEverydayID    = 103
	dashboardIndustrialID  = 104
	dashboardPeriodID      = 105
	dashboardClearBucketID = 108
	dashboardBackID        = 109
	dashboardMonthID       = 114
	dashboardReportID      = 120
	dashboardMetricID      = 121
	dashboardMetricNoteID  = 122
	trayRetryTimer         = 1
)

type dashboardSnapshot struct {
	usageData
	rows       []appUsage
	dailySpans []span
	period     usagePeriod
	detail     dashboardDetail
	lastSaved  time.Time
	running    bool
	err        error
}

func readDashboard(filename string, now time.Time, period usagePeriod, metadata func(string) appMetadata) dashboardSnapshot {
	return readDashboardRequest(filename, now, dashboardRequest{period: period}, metadata)
}

func readDashboardRequest(filename string, now time.Time, request dashboardRequest, metadata func(string) appMetadata) (result dashboardSnapshot) {
	result.period, result.detail, result.now = request.period, request.detail, now
	reference := now
	if !request.reference.IsZero() {
		reference = request.reference
	}
	result.from, result.to = request.period.bounds(reference)
	if request.detail.key != "" {
		dates := previousSevenDays(request.detail.anchor)
		result.from, result.to = dates.from, dates.to
	}
	dates := timeRange{result.from, result.to}
	perHour := request.detail.key == "" && request.period.byHour()
	db, err := openDatabase(filename, false)
	if err != nil {
		if _, statErr := os.Stat(filename); !errors.Is(statErr, os.ErrNotExist) {
			result.err = err
		} else {
			result.bars = bucketUsage(dates, now, perHour, nil, nil)
		}
		return
	}
	defer db.close()
	err = db.exec("BEGIN")
	if err != nil {
		result.err = err
		return
	}
	defer db.exec("ROLLBACK")
	start, end := result.from, result.to
	if now.Before(end) && (request.period == periodMonth && request.detail.key == "" || !request.reference.IsZero()) {
		end = now
	}
	var spans []span
	var events []event
	if start.Before(end) {
		spans, err = db.spansIn(start, end, "")
		if err != nil {
			result.err = err
			return
		}
		events, err = db.eventsIn(start, end, "")
		if err != nil {
			result.err = err
			return
		}
	}
	latest, err := db.prepare("SELECT heartbeat, ended IS NULL FROM runs ORDER BY started DESC LIMIT 1")
	if err != nil {
		result.err = err
		return
	}
	defer latest.close()
	if row, err := latest.next(); err != nil {
		result.err = err
		return
	} else if row {
		result.lastSaved = time.Unix(0, latest.number(0))
		result.running = latest.number(1) != 0 && now.Sub(result.lastSaved) < 15*time.Second
	}
	coverage, unavailable, err := db.coverageIn(dates)
	if err != nil {
		result.err = err
		return
	}
	result.coverage = coverage
	var evidence []span
	cutoff := end
	if now.Before(cutoff) {
		cutoff = now
	}
	if start.Before(cutoff) {
		evidence, err = db.residenceIn(timeRange{start, cutoff}, now, unavailable)
		if err != nil {
			result.err = err
			return
		}
	}
	all := append(spans[:len(spans):len(spans)], evidence...)
	dailySpans, dailyEvents := everydayRecords(all, events, metadata)
	windows, err := db.idleWindowsIn(dates)
	if err != nil {
		result.err = err
		return
	}
	pieces := splitByIdle(dailySpans, windows)
	if request.detail.key == "" {
		result.rows = summarizeUsage(withResidence(spans, evidence), events)
		result.everyday = summarizeReviewedUsage(pieces, dailyEvents)
		result.dailyPieces = pieces
	} else {
		for _, item := range pieces {
			if item.app.key == request.detail.key {
				result.dailyPieces = append(result.dailyPieces, item)
			}
		}
	}
	result.dailySpans = countedSpans(result.dailyPieces)
	result.bars = bucketUsage(dates, now, perHour, result.dailySpans, coverage)
	return
}

type dashboardWindow struct {
	handle, status, search, sort, list                  uintptr
	caption                                             [3]uintptr
	instance, font, titleFont, strong                   uintptr
	metricNumber, metricUnit, metricCompact             uintptr
	fontResources                                       paperFontResources
	ground, overviewPaper                               paperSheet
	overviewPaperIndustrial                             bool
	turn                                                paperTurn
	windowMotion                                        windowResizeMotion
	liveResize                                          liveNotebookResize
	drawer                                              *detailDrawer
	dashboardCache                                      map[dashboardKey]savedDashboard
	icon, pageTitle, listTitle, metricLabel, metricNote uintptr
	listStyle                                           materialList
	className, database                                 string
	panelReady, panelBuilding                           bool
	panelError                                          error
	panelCleanup                                        *time.Timer
	dailyTab, industrialTab                             uintptr
	reportButton                                        uintptr
	total                                               uintptr
	workspace                                           *workspaceUI
	overviewControls                                    []uintptr
	chartLabel, chartStatus                             uintptr
	back, clearBucket                                   uintptr
	chart                                               *historyChart
	periodTabs                                          [4]uintptr
	scale                                               int
	latest                                              dashboardSnapshot
	applied                                             [][6]string
	renderedApps                                        []appUsage
	backgroundFirst                                     bool
	rankingPlot, rankingOther                           bool
	industrial                                          bool
	collector                                           collectorStatus
	period                                              usagePeriod
	detail                                              dashboardDetail
	selectedBucket, detailBucket                        int
	visible, loading, paused                            bool
	localAPI                                            *localAPI
	startupOption                                       bool
	tray                                                trayIcon
	requests                                            chan dashboardRequest
	pauseCommands                                       chan bool
}

type dashboardRequest struct {
	period    usagePeriod
	visible   bool
	detail    dashboardDetail
	reference time.Time
	deferRead bool
}

type dashboardDetail struct {
	key, name string
	anchor    time.Time
}

type collectorStatus struct {
	owned bool
	err   error
}

func showDashboard(filename string, hidden, startupOption bool) error {
	name, mutex, err := dashboardInstance(filename, hidden)
	if err != nil || mutex == 0 {
		return err
	}
	defer syscall.CloseHandle(mutex)
	if startupOption {
		manager, startupErr := currentStartupManager()
		if startupErr == nil {
			startupErr = manager.reconcile()
		}
		if startupErr != nil {
			writeStartupEvent(filename, "startup_registration_error", startupErr.Error())
		}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	enableNotebookDPI()
	scale := 96
	if getDPIForSystem.Find() == nil {
		if dpi, _, _ := getDPIForSystem.Call(); dpi != 0 {
			scale = int(dpi)
		}
	}
	view := dashboardWindow{scale: scale, startupOption: startupOption, selectedBucket: -1, detailBucket: 6,
		className: name, database: filename,
		requests: make(chan dashboardRequest, 1), pauseCommands: make(chan bool, 1)}
	motion, _ := os.ReadFile(motionPreference(filename))
	pencilMotionOff = string(motion) == "off"
	snapshots := make(chan dashboardSnapshot, 1)
	collectorStates := make(chan collectorStatus, 2)
	handleTrayAction := func(action uint16) {
		if action == trayAPIID {
			if startupOption {
				view.toggleLocalAPI(filename)
			}
			return
		}
		view.trayAction(action)
	}
	className, _ := syscall.UTF16PtrFromString(name)
	instance, _, _ := getModuleHandle.Call(0)
	view.instance = instance
	cursor, _, _ := loadCursor.Call(0, 32512) // IDC_ARROW
	icon, owned := clockIcon(instance)
	view.icon = icon
	if owned {
		defer destroyIcon.Call(icon)
	}
	taskbarName, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	taskbarCreated, _, _ := registerWindowMessage.Call(uintptr(unsafe.Pointer(taskbarName)))
	class := windowClass{instance: instance, cursor: cursor, icon: icon, name: uintptr(unsafe.Pointer(className))}
	class.procedure = syscall.NewCallback(func(hwnd, message, wParam, lParam uintptr) uintptr {
		if taskbarCreated != 0 && message == taskbarCreated && view.handle != 0 {
			view.registerTray()
			return 0
		}
		switch message {
		case 0x001C: // WM_ACTIVATEAPP: Windows Settings may have changed startup approval.
			if wParam != 0 && view.workspace != nil && view.workspace.page == pageSettings {
				view.workspace.refreshStartup()
			}
		case 0x0083: // WM_NCCALCSIZE
			if wParam != 0 {
				fitMaximizedPaper(hwnd, lParam)
				return 0
			}
		case 0x0112: // WM_SYSCOMMAND
			if view.panelReady && view.visible {
				zoomed, _, _ := windowZoomed.Call(hwnd)
				command := wParam & 0xfff0
				if command == 0xf030 && (zoomed == 0 || view.windowMotion.command != 0) ||
					command == 0xf120 && (zoomed != 0 || view.windowMotion.command != 0) {
					return view.switchWindowSize(hwnd, wParam, lParam)
				}
			}
		case 0x00a3: // WM_NCLBUTTONDBLCLK
			if view.panelReady && wParam == 2 {
				view.captionCommand(captionMaxID)
				return 0
			}
		case 0x0085: // WM_NCPAINT
			return 0
		case 0x0086: // WM_NCACTIVATE
			return 1
		case 0x0084: // WM_NCHITTEST
			return view.hitCaption(hwnd, lParam)
		case 0x0014: // WM_ERASEBKGND
			if view.workspace != nil {
				return 1
			}
		case 0x000F, 0x0318: // WM_PAINT, WM_PRINTCLIENT
			if view.workspace != nil {
				if message == 0x0318 {
					view.paintOverview(wParam)
				} else {
					var paint materialPaint
					dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
					view.paintOverview(dc)
					endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
				}
				return 0
			}
		case 0x002B: // WM_DRAWITEM
			var item workspaceDrawItem
			copyMemory.Call(uintptr(unsafe.Pointer(&item)), lParam, unsafe.Sizeof(item))
			if queueDirectButtonPaint(item) {
				return 1
			}
			if item.id >= captionMinID && item.id <= captionCloseID {
				view.paintCaptionButton(&item)
			} else if item.id == dashboardMetricID {
				view.paintMetric(&item)
			} else if item.id == dashboardMetricNoteID {
				view.paintMetricNote(&item)
			} else if view.workspace != nil {
				view.paintOverviewButton(&item)
			}
			return 1
		case 0x0138, 0x0133: // WM_CTLCOLORSTATIC, WM_CTLCOLOREDIT
			if view.workspace != nil {
				return view.overviewControlColor(wParam, lParam)
			}
		case wmSize:
			if view.panelReady {
				if wParam != 1 && view.updateLiveResize() {
					return 0
				}
				if !view.windowMotion.applying && view.windowMotion.command != 0 {
					view.finishWindowMotion()
				}
				view.setDrawingTimer(view.visible && wParam != 1)
				if wParam == 1 {
					view.finishPaperTurn()
				} else {
					view.resizeNotebook()
				}
			}
		case 0x0231: // WM_ENTERSIZEMOVE
			if view.panelReady {
				view.beginLiveResize()
			}
		case 0x0232: // WM_EXITSIZEMOVE
			view.finishLiveResize()
		case 0x02e0: // WM_DPICHANGED
			var suggested [4]int32
			copyMemory.Call(uintptr(unsafe.Pointer(&suggested[0])), lParam, unsafe.Sizeof(suggested))
			view.changeDPI(int(uint16(wParam)), suggested)
			return 0
		case 0x0113: // WM_TIMER
			if wParam == liveNotebookTimer {
				view.layoutLiveResize()
				return 0
			}
			if wParam == trayRetryTimer {
				view.registerTray()
				return 0
			}
			if wParam == pencilTimerID {
				view.animateDrawing()
				return 0
			}
		case wmPaperFrame:
			if view.windowMotion.animation.consume(wParam) {
				view.stepWindowMotion()
			}
			if view.turn.animation.consume(wParam) {
				view.stepPaperTurn()
			}
			return 0
		case 0x0024: // WM_GETMINMAXINFO
			var limits [10]int32
			copyMemory.Call(uintptr(unsafe.Pointer(&limits)), lParam, unsafe.Sizeof(limits))
			limits[6], limits[7] = int32(view.px(610)), int32(view.px(590))
			copyMemory.Call(lParam, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
		case wmNotify:
			if result, handled := materialListDraw(lParam, view.list); handled {
				return result
			}
			if lParam != 0 && !view.industrial && view.panelReady && view.workspace.page == pageOverview {
				view.handleListClick(lParam)
			}
		case wmCommand:
			if !view.panelReady && uint16(wParam) < trayOpenID {
				return 0
			}
			switch uint16(wParam) {
			case captionMinID, captionMaxID, captionCloseID:
				view.captionCommand(uint16(wParam))
			case dashboardSortID:
				view.backgroundFirst = !view.backgroundFirst
				view.render()
			case dashboardEverydayID, dashboardIndustrialID:
				view.setOverviewMode(uint16(wParam) == dashboardIndustrialID)
			case dashboardPeriodID, dashboardPeriodID + 1, dashboardPeriodID + 2, dashboardMonthID:
				period := periodMonth
				if uint16(wParam) != dashboardMonthID {
					period = usagePeriod(uint16(wParam) - dashboardPeriodID)
				}
				if !view.deferPaperAction(func() { view.selectOverviewPeriod(period) }) {
					view.selectOverviewPeriod(period)
				}
			case dashboardSearchID:
				if notice := uint16(wParam >> 16); notice == 0x0100 || notice == 0x0200 {
					invalidateRect.Call(hwnd, 0, 0)
				}
				if uint16(wParam>>16) == 0x0300 {
					view.render()
				}
			case dashboardReportID:
				date, period := time.Now(), view.period
				if period == periodYesterday {
					date, period = date.AddDate(0, 0, -1), periodToday
				}
				view.workspace.openReport(newUsageReportRange(period, date))
			case dashboardClearBucketID:
				view.selectedBucket = -1
				view.render()
			case dashboardBackID:
				view.backToOverview()
			case trayOpenID, trayPauseID, trayStartupID, trayExitID, trayAPIID:
				handleTrayAction(uint16(wParam))
			}
		case wmShowDashboard:
			view.reopen()
			return 0
		case wmTrayAction:
			switch uint16(lParam) {
			case 0x0202, 0x0400, 0x0401: // Mouse release, NIN_SELECT, NIN_KEYSELECT.
				view.reopen()
			case 0x007B, 0x0205: // WM_CONTEXTMENU or legacy right-button release.
				handleTrayAction(view.tray.menu(view.paused, view.collector.owned, view.startupOption, view.localAPI != nil))
			}
			return 0
		case wmDashboardData:
			refresh := false
			select {
			case snapshot := <-snapshots:
				view.cacheDashboard(snapshot)
				if d := view.drawer; d != nil && d.open && snapshot.detail == d.pane.detail {
					d.deliver(snapshot)
				}
				if view.visible && view.workspace.page == pageOverview && snapshot.period == view.period && snapshot.detail.key == "" && (view.drawer == nil || !view.drawer.open) {
					view.latest = snapshot
					view.loading = false
					refresh = true
				}
			default:
			}
			select {
			case view.collector = <-collectorStates:
				view.updateTrayTip()
				refresh = true
			default:
			}
			if view.visible && !view.liveResize.active && refresh {
				view.render()
			}
			return 0
		case wmClose:
			view.hidePanel()
			return 0
		case 0x0016: // WM_ENDSESSION
			if wParam != 0 {
				destroyWindow.Call(hwnd)
			}
			return 0
		case wmDestroy:
			killTimer.Call(hwnd, liveNotebookTimer)
			killTimer.Call(hwnd, trayRetryTimer)
			view.finishPaperTurn()
			view.finishWindowMotion()
			if view.windowMotion.layer.handle != 0 {
				destroyWindow.Call(view.windowMotion.layer.handle)
				view.windowMotion.layer.handle = 0
			}
			view.setDrawingTimer(false)
			if view.localAPI != nil {
				view.localAPI.close()
			}
			if view.tray.active {
				view.tray.notify(notifyDelete)
				view.tray.active = false
			}
			postQuitMessage.Call(0)
			return 0
		}
		value, _, _ := defaultWindowProc.Call(hwnd, message, wParam, lParam)
		return value
	})
	atom, _, callErr := registerClass.Call(uintptr(unsafe.Pointer(&class)))
	runtime.KeepAlive(className)
	if atom == 0 {
		return fmt.Errorf("注册面板窗口: %w", callErr)
	}
	title, _ := syscall.UTF16PtrFromString("Chrona")
	hwnd, _, callErr := createWindow.Call(0, atom, uintptr(unsafe.Pointer(title)), wsOverlapped|0x02000000,
		cwUseDefault, cwUseDefault, uintptr(view.px(1060)), uintptr(view.px(744)), 0, 0, instance, 0)
	runtime.KeepAlive(title)
	if hwnd == 0 {
		return fmt.Errorf("创建面板窗口: %w", callErr)
	}
	view.handle = hwnd
	disableNotebookWindowTransition(hwnd)
	view.scale = notebookDPI(hwnd, view.scale)
	view.tray.data = notifyIconData{window: hwnd, id: 1, flags: 0x87, callback: wmTrayAction, icon: icon, version: 4}
	view.tray.data.size = uint32(unsafe.Sizeof(view.tray.data))
	defer view.closePanelResources()
	view.updateTrayTip()
	view.registerTray()
	view.loading = true
	if !hidden {
		view.reopen()
	}

	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	workers.Add(2)
	go func() {
		defer workers.Done()
		var timer *time.Ticker
		var refresh <-chan time.Time
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()
		metadata := cachedMetadata()
		var request dashboardRequest
		var lastRead time.Time
		for {
			select {
			case request = <-view.requests:
				if request.visible && timer == nil {
					timer = time.NewTicker(4 * time.Second)
					refresh = timer.C
				} else if !request.visible && timer != nil {
					timer.Stop()
					timer, refresh = nil, nil
				}
				if request.deferRead {
					continue
				}
			case <-refresh:
				if request.period == periodMonth && request.detail.key == "" && time.Since(lastRead) < 15*time.Second {
					continue
				}
			case <-ctx.Done():
				return
			}
			if request.visible {
				data := readDashboardRequest(filename, time.Now(), request, metadata)
				lastRead = time.Now()
				select {
				case snapshots <- data:
					postMessage.Call(hwnd, wmDashboardData, 0, 0)
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	go func() {
		defer workers.Done()
		lastError := ""
		publish := func(state collectorStatus) {
			if state.owned {
				writeStartupEvent(filename, "collector_ready", "")
				lastError = ""
			} else if state.err != nil && state.err.Error() != lastError {
				lastError = state.err.Error()
				writeStartupEvent(filename, "collector_error", lastError)
			}
			select {
			case collectorStates <- state:
				postMessage.Call(hwnd, wmDashboardData, 0, 0)
			case <-ctx.Done():
			}
		}
		superviseDashboardCollector(ctx, func(started func()) error {
			return collectControlled(ctx, filename, 3*time.Second, view.pauseCommands, started)
		}, publish, 2*time.Second)
	}()
	defer func() {
		cancel()
		workers.Wait()
	}()

	var message windowMessage
	for {
		result, _, callErr := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		switch int32(result) {
		case 0:
			return nil
		case -1:
			return fmt.Errorf("读取面板消息: %w", callErr)
		default:
			if message.message == 0x0100 && (message.wParam == 0x09 || message.wParam >= 0x25 && message.wParam <= 0x28) {
				pencilKeyboard = true
			}
			if message.message == 0x0201 || message.message == 0x00a1 {
				pencilKeyboard = false
			}
			if view.panelReady && message.message == 0x0201 && message.window != view.search { // WM_LBUTTONDOWN
				if focus, _, _ := getFocus.Call(); focus == view.search {
					setKeyboardFocus.Call(hwnd)
				}
			}
			if view.panelReady && message.message == 0x0100 && message.wParam == 0x0d && message.window == view.workspace.chat.prompt {
				ctrl, _, _ := getKeyState.Call(0x11)
				if ctrl&0x8000 != 0 {
					view.workspace.sendChat()
					continue
				}
			}
			if view.panelReady && message.message == 0x0100 && message.wParam == 0x09 { // Tab
				if handled, _, _ := isDialogMessage.Call(hwnd, uintptr(unsafe.Pointer(&message))); handled != 0 {
					continue
				}
			}
			translateMessage.Call(uintptr(unsafe.Pointer(&message)))
			dispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
		}
	}
}

func (view *dashboardWindow) createPanel() error {
	hwnd, instance, name, filename := view.handle, view.instance, view.className, view.database
	init := [2]uint32{8, 1} // ICC_LISTVIEW_CLASSES
	initCommon.Call(uintptr(unsafe.Pointer(&init)))
	view.status = dashboardControl(hwnd, instance, "Static", "正在读取今日记录…", 0, 0)
	view.pageTitle = dashboardControl(hwnd, instance, "Static", "用量总览", 0x4000, 0)
	view.listTitle = dashboardControl(hwnd, instance, "Static", "应用排行", 0, 0)
	view.total = dashboardControl(hwnd, instance, "Static", "", 0x0d, dashboardMetricID) // SS_OWNERDRAW
	view.metricLabel = dashboardControl(hwnd, instance, "Static", "前台使用", 0, 0)
	view.metricNote = dashboardControl(hwnd, instance, "Static", "", 0x0d, dashboardMetricNoteID)
	view.chartLabel = dashboardControl(hwnd, instance, "Static", "", 0, 0)
	view.chartStatus = dashboardControl(hwnd, instance, "Static", "", 0, 0)
	view.back = dashboardControl(hwnd, instance, "Button", "返回总览", wsTabStop, dashboardBackID)
	view.clearBucket = dashboardControl(hwnd, instance, "Button", "查看全部时段", wsTabStop, dashboardClearBucketID)
	// The dashboard sets selected states without native auto-radio group traversal.
	const modeButton = wsTabStop
	view.dailyTab = dashboardControl(hwnd, instance, "Button", "日常使用", modeButton, dashboardEverydayID)
	view.industrialTab = dashboardControl(hwnd, instance, "Button", "工业化记录", modeButton, dashboardIndustrialID)
	for i := range view.periodTabs {
		id := dashboardPeriodID + i
		if usagePeriod(i) == periodMonth {
			id = dashboardMonthID
		}
		view.periodTabs[i] = dashboardControl(hwnd, instance, "Button", usagePeriod(i).label(), modeButton, uintptr(id))
	}
	view.reportButton = dashboardControl(hwnd, instance, "Button", "查看日报", wsTabStop, dashboardReportID)
	view.search = dashboardControl(hwnd, instance, "Edit", "", wsTabStop|0x0080, dashboardSearchID)
	styleEditCue(view.search, 0)
	view.sort = dashboardControl(hwnd, instance, "Button", "切换为后台排行", wsTabStop, dashboardSortID)
	view.list = dashboardControl(hwnd, instance, "SysListView32", "", wsTabStop|0x0001|0x0004|0x0008|0x0040|0x8000, 0)
	controls := []uintptr{view.status, view.pageTitle, view.listTitle, view.dailyTab, view.industrialTab, view.reportButton, view.search, view.sort, view.list,
		view.total, view.metricLabel, view.metricNote, view.chartLabel, view.chartStatus, view.back, view.clearBucket}
	controls = append(controls, view.periodTabs[:]...)
	for _, control := range controls {
		if control == 0 {
			return errors.New("创建面板控件失败")
		}
	}
	view.fontResources = registerPaperFonts(hwnd, view.scale)
	startMarker()
	font := paperFont(paperFaces.body, view.scale, 15, 600)
	view.font = font
	for _, control := range controls {
		sendMessage.Call(control, wmSetFont, font, 1)
	}
	totalFont := paperFont(paperFaces.title, view.scale, 33, 600)
	view.strong = paperFont(paperFaces.title, view.scale, 16, 700)
	view.metricNumber = paperFont(paperFaces.number, view.scale, 42, 700)
	view.metricUnit = paperFont(paperFaces.body, view.scale, 19, 600)
	view.metricCompact = paperFont(paperFaces.number, view.scale, 29, 700)
	if totalFont != 0 {
		view.titleFont = totalFont
		sendMessage.Call(view.total, wmSetFont, totalFont, 1)
		sendMessage.Call(view.pageTitle, wmSetFont, totalFont, 1)
	}
	for _, heading := range []uintptr{view.listTitle, view.chartLabel} {
		sendMessage.Call(heading, wmSetFont, view.strong, 1)
	}
	view.setListHeadings(true)
	view.createCaption()
	chart, err := createHistoryChart(hwnd, instance, name, view.scale, view.pickBucket)
	if err != nil {
		return err
	}
	view.chart = chart
	view.chart.font = font
	view.overviewControls = append(controls, view.chart.handle)
	view.workspace = &workspaceUI{
		host: hwnd, instance: instance, font: font, titleFont: totalFont,
		strong: view.strong, icon: view.icon,
		scale: view.scale, className: name, database: filename, startupOption: view.startupOption, onDrawingPreference: view.setDrawingTimer,
	}
	if err := view.workspace.init(); err != nil {
		return err
	}
	view.workspace.onNavigate = view.activatePage
	view.workspace.afterNavigate = view.stepPaperTurn
	view.workspace.beforeNavigate = func() {
		view.chart.stopReveal()
		if view.workspace.report.chart != nil {
			view.workspace.report.chart.stopReveal()
		}
		view.beginPaperTurn()
		if view.drawer != nil && view.drawer.open {
			view.drawer.stop()
		}
	}
	view.workspace.deferNavigate = view.deferPaperNavigation
	view.workspace.openOverviewPeriod = view.openOverviewPeriod
	view.workspace.collectorState = view.sidebarCollectorState
	sendMessage.Call(view.list, lvmSetExStyle, 0, 0x14020) // Double buffer, label tips and full-row selection.
	view.listStyle = styleMaterialList(view.list, view.font, view.strong, view.scale)
	view.listStyle.rankColumn(6)
	if err := view.preparePaperTurn(); err != nil {
		return err
	}
	view.layout()
	go chatRichEdit.Load()
	return nil
}

func (view *dashboardWindow) closePanelResources() {
	if view.panelCleanup != nil {
		view.panelCleanup.Stop()
	}
	if view.workspace != nil {
		view.workspace.close()
	}
	view.listStyle.close()
	for _, font := range []uintptr{view.metricNumber, view.metricUnit, view.metricCompact} {
		if font != 0 {
			deleteGDI.Call(font)
		}
	}
	for _, font := range []uintptr{view.font, view.titleFont, view.strong} {
		if font != 0 {
			deleteGDI.Call(font)
		}
	}
	view.fontResources.close()
	view.finishPaperTurn()
	if view.drawer != nil {
		view.drawer.stop()
		view.drawer.stock.close()
		view.drawer.pane.listStyle.close()
	}
	view.ground.close()
	view.overviewPaper.close()
	closePencilCaches()
	stopMarker()
}

func (view *dashboardWindow) setOverviewMode(industrial bool) {
	if view.deferPaperAction(func() { view.setOverviewMode(industrial) }) || industrial == view.industrial {
		return
	}
	view.chart.stopReveal()
	view.beginPaperTurn()
	view.industrial = industrial
	view.setListHeadings(false)
	view.layout()
	view.render()
	view.stepPaperTurn()
}

func (view *dashboardWindow) openOverviewPeriod(period usagePeriod) {
	if !view.deferPaperAction(func() { view.openOverviewPeriod(period) }) {
		view.selectOverviewPeriod(period)
		view.workspace.queuePage(pageOverview)
	}
}

func (view *dashboardWindow) selectOverviewPeriod(period usagePeriod) {
	if period == view.period {
		return
	}
	view.period = period
	view.selectedBucket = -1
	view.loading = true
	view.useDashboardCache()
	view.chart.redrawData()
	view.request()
	view.render()
}

func (view *dashboardWindow) px(value int) int { return value * view.scale / 96 }

func (view *dashboardWindow) request() {
	view.queueRequest(false)
}
func (view *dashboardWindow) requestNext() { view.queueRequest(true) }
func (view *dashboardWindow) queueRequest(deferRead bool) {
	request := dashboardRequest{period: view.period, visible: view.visible && view.panelReady && view.workspace.page == pageOverview, deferRead: deferRead}
	if view.drawer != nil && view.drawer.open {
		request.detail = view.drawer.pane.detail
	}
	select {
	case <-view.requests:
	default:
	}
	select {
	case view.requests <- request:
	default:
	}
}

func (view *dashboardWindow) activatePage(page workspacePage) {
	for _, control := range view.overviewControls {
		setControlVisible(control, page == pageOverview)
	}
	if page == pageOverview {
		view.useDashboardCache()
	}
	view.layout()
	view.render()
	view.request()
}

func (view *dashboardWindow) reopen() {
	if view.panelCleanup != nil {
		view.panelCleanup.Stop()
		view.panelCleanup = nil
	}
	if !view.panelReady {
		if view.panelBuilding {
			return
		}
		if view.panelError == nil {
			view.panelBuilding = true
			view.panelError = view.createPanel()
			view.panelBuilding = false
		}
		if view.panelError != nil {
			showDashboardError(view.panelError)
			return
		}
		view.panelReady = true
	}
	minimized, _, _ := isIconic.Call(view.handle)
	view.workspace.suspended = false
	if !view.visible || minimized != 0 {
		view.render()
		if view.workspace.page == pageChat {
			view.workspace.renderChat()
		}
		showWindow.Call(view.handle, showRestored)
	}
	view.visible = true
	view.setDrawingTimer(true)
	setForeground.Call(view.handle)
	view.request()
	if view.workspace.page == pageReport {
		view.workspace.loadReport()
	}
}

func (view *dashboardWindow) registerTray() {
	view.tray.add()
	if view.tray.active {
		killTimer.Call(view.handle, trayRetryTimer)
	} else {
		setTimer.Call(view.handle, trayRetryTimer, 3000, 0)
	}
}

func (view *dashboardWindow) hidePanel() {
	view.finishWindowMotion()
	view.finishLiveResize()
	view.visible = false
	view.finishPaperTurn()
	if view.drawer != nil {
		view.drawer.stop()
	}
	view.dashboardCache = nil
	view.ground.close()
	view.overviewPaper.close()
	if view.workspace != nil {
		view.workspace.railSheet.close()
	}
	view.setDrawingTimer(false)
	showWindow.Call(view.handle, showHidden)
	view.request()
	if !view.panelReady {
		return
	}
	view.latest = dashboardSnapshot{}
	view.loading = true
	view.renderedApps = nil
	view.chart.stopReveal()
	view.chart.raster.close()
	view.chart.composed.close()
	view.chart.signature = 0
	view.chart.set(nil, true, -1)
	sendMessage.Call(view.list, 0x1009, 0, 0) // LVM_DELETEALLITEMS
	view.applied = nil
	view.listStyle.discardBuffer()
	view.workspace.suspend()
	// Give in-flight reads time to finish before releasing their pages to Windows.
	if view.panelCleanup != nil {
		view.panelCleanup.Stop()
	}
	view.panelCleanup = time.AfterFunc(6*time.Second, debug.FreeOSMemory)
}

func (view *dashboardWindow) updateTrayTip() {
	if view.workspace != nil {
		invalidateRect.Call(view.workspace.sidebar, 0, 0)
	}
	tip := "Chrona"
	if view.paused {
		tip += " · 已暂停"
	} else if view.collector.owned {
		tip += " · 正在记录"
	}
	if view.localAPI != nil {
		tip += " · 本机 API 已开启"
	}
	view.tray.tooltip(tip)
}

func (view *dashboardWindow) sidebarCollectorState() (string, bool) {
	switch {
	case view.paused:
		return "已暂停记录", false
	case view.collector.owned:
		return "正在本地记录", true
	case view.collector.err != nil:
		return "采集异常，正在重试", false
	default:
		return "正在连接采集器", false
	}
}

func (view *dashboardWindow) trayAction(action uint16) {
	switch action {
	case trayOpenID:
		view.reopen()
	case trayPauseID:
		if view.collector.owned {
			view.paused = !view.paused
			select {
			case <-view.pauseCommands:
			default:
			}
			view.pauseCommands <- view.paused
			view.updateTrayTip()
			if view.visible {
				view.render()
				view.request()
			}
		}
	case trayStartupID:
		if view.startupOption {
			if err := toggleStartup(); err != nil {
				showDashboardError(fmt.Errorf("无法修改登录自启动: %w", err))
			}
			if view.workspace != nil && view.workspace.built[pageSettings] {
				view.workspace.refreshStartup()
			}
		}
	case trayExitID:
		destroyWindow.Call(view.handle)
	}
}

func (view *dashboardWindow) layout() {
	width, height := clientSize(view.handle)
	view.layoutCaption(width)
	view.workspace.layout(width, height)
	if view.workspace.page != pageOverview {
		return
	}
	view.layoutOverview(width, height)
	invalidateRect.Call(view.handle, 0, 0)
}

func (view *dashboardWindow) layoutNotebookBounds(live bool) {
	notebookLayoutInProgress = true
	notebookLiveReflow = live
	view.layout()
	if d := view.drawer; d != nil && d.open {
		if live {
			d.layout()
		} else {
			d.resized()
		}
	}
	if live {
		commitNotebookMoves()
	}
	notebookLayoutInProgress = false
	notebookLiveReflow = false
}

func (view *dashboardWindow) resizeNotebook() {
	view.layoutNotebookBounds(false)
	if view.windowMotion.applying && view.windowMotion.cloaked {
		view.completePaperTurn()
		return
	}
	const invalidateChildrenNow = 0x01a1 // INVALIDATE | NOERASE | ALLCHILDREN | UPDATENOW
	redrawPaperWindow.Call(view.handle, 0, 0, invalidateChildrenNow)
	flushPaperDrawing.Call()
	if view.turn.active && !view.windowMotion.applying {
		commitPaperCover()
	}
	view.completePaperTurn()
}

func (view *dashboardWindow) render() {
	if !view.panelReady || view.workspace.page != pageOverview {
		return
	}
	if view.detail.key != "" {
		view.renderAppDetail()
		return
	}
	writeDisplayText(view.reportButton, "查看"+view.period.reportName())
	data := view.latest
	var filter [256]uint16
	getWindowText.Call(view.search, uintptr(unsafe.Pointer(&filter[0])), uintptr(len(filter)))
	query := syscall.UTF16ToString(filter[:])
	rows := data.everyday
	if view.industrial {
		rows = data.rows
	}
	series := data.bars
	if view.loading && data.from.IsZero() {
		rows = nil
		series = nil
	}
	selected := !view.industrial && view.selectedBucket >= 0 && view.selectedBucket < len(series)
	setControlVisible(view.clearBucket, selected)
	if !view.industrial {
		caption := "小时分布"
		if !view.period.byHour() {
			caption = "每日分布"
		}
		writeDisplayText(view.chartLabel, caption)
		note := "灰色短线表示未采集，可点选时段"
		if selected {
			bar := series[view.selectedBucket]
			note = bucketCoverage(bar)
			rows = summarizeReviewedUsage(piecesDuring(data.dailyPieces, bar.timeRange), nil)
			inherited := make(map[string]appUsage, len(data.everyday))
			for _, row := range data.everyday {
				inherited[row.key] = row
			}
			for i := range rows {
				original := inherited[rows[i].key]
				rows[i].firstSeen, rows[i].firstLaunch = original.firstSeen, original.firstLaunch
			}
		}
		writeDisplayText(view.chartStatus, note)
		view.chart.set(series, view.period.byHour(), view.selectedBucket)
	}
	var foreground time.Duration
	for _, row := range rows {
		foreground += row.foreground
	}
	if view.period == periodMonth && !view.industrial {
		foreground = 0
		if selected {
			foreground = series[view.selectedBucket].foreground
		} else {
			for _, day := range series {
				foreground += day.foreground
			}
		}
	}
	heading := view.period.label()
	if selected {
		heading = bucketCaption(series[view.selectedBucket], view.period.byHour()) + " "
	}
	summary := everydayDuration(foreground)
	if view.loading && data.from.IsZero() {
		summary = "—"
	} else if selected && series[view.selectedBucket].observed == 0 {
		summary = bucketCoverage(series[view.selectedBucket])
	} else if !view.industrial && len(rows) == 0 && !selected {
		hasObservations := false
		for _, bar := range series {
			hasObservations = hasObservations || bar.observed > 0
		}
		if !hasObservations {
			summary = "暂无采集记录"
		}
	}
	writeDisplayText(view.metricLabel, strings.TrimSpace(heading)+"  ·  前台使用")
	writeDisplayText(view.total, summary)
	visibleCount := len(rows)
	writeDisplayText(view.metricNote, "")
	if !view.loading && data.err == nil && visibleCount > 0 && !view.industrial {
		writeDisplayText(view.metricNote, fmt.Sprintf("记录到 %d 个应用", visibleCount))
	}
	if query != "" {
		matches := make([]appUsage, 0, len(rows))
		for _, row := range rows {
			if matchingApp("", row.name, query) {
				matches = append(matches, row)
			}
		}
		rows = matches
	}
	status := "正在连接采集器"
	switch {
	case data.err != nil:
		status = "读取记录失败 · " + data.err.Error()
	case view.collector.err != nil && !data.running:
		status = "采集异常，正在重试 · " + view.collector.err.Error()
	case view.paused:
		status = "已暂停记录"
	case data.running || view.collector.owned:
		status = "采集中"
	}
	if view.loading {
		status += "  ·  正在读取" + view.period.label()
	} else if data.err == nil {
		dates := data.from.Format("1 月 2 日")
		if view.period == periodWeek {
			dates += "至 " + data.to.AddDate(0, 0, -1).Format("1 月 2 日")
		} else if view.period == periodMonth {
			dates = data.from.Format("2006 年 1 月")
			if selected {
				dates = bucketCaption(series[view.selectedBucket], false)
			} else {
				var elapsed, observed int
				for _, day := range series {
					if day.elapsed > 0 {
						elapsed++
					}
					if day.observed > 0 {
						observed++
					}
				}
				dates += fmt.Sprintf("  ·  已采集 %d/%d 天", observed, elapsed)
				if observed > 0 && !view.industrial {
					dates += "  ·  采集日均 " + everydayDuration(foreground/time.Duration(observed))
				}
			}
		}
		if visibleCount == 0 {
			status += "  ·  " + dates + "暂无记录"
		} else if view.industrial {
			status += fmt.Sprintf("  ·  %s  ·  %d 个应用", dates, visibleCount)
		} else {
			status += "  ·  " + dates
		}
	}
	if !view.tray.active {
		status += "  ·  托盘暂不可用"
	}
	if view.localAPI != nil {
		status += "  ·  本机 API 已开启"
	}
	if query != "" {
		status += fmt.Sprintf("  ·  匹配 %d 个", len(rows))
	}
	var hasBackfill, hasUnknown, hasExclusion bool
	for _, row := range rows {
		hasBackfill = hasBackfill || row.backfilled > 0
		hasUnknown = hasUnknown || row.unknown > 0
		hasExclusion = hasExclusion || row.resident > row.foreground+row.background+row.unknown+row.backfilled
	}
	var otherReasons []string
	if hasBackfill {
		otherReasons = append(otherReasons, "运行补计")
	}
	if hasUnknown {
		otherReasons = append(otherReasons, "状态未知")
	}
	if hasExclusion {
		otherReasons = append(otherReasons, "历史扣除")
	}
	if len(otherReasons) > 0 {
		status += "  ·  其他时长含" + strings.Join(otherReasons, "、")
	}
	writeDisplayText(view.status, status)
	button := "切换为后台排行"
	if view.backgroundFirst {
		button = "切换为前台排行"
	}
	writeDisplayText(view.sort, button)
	const bmSetCheck = 0x00F1
	if view.industrial {
		sendMessage.Call(view.dailyTab, bmSetCheck, 0, 0)
		sendMessage.Call(view.industrialTab, bmSetCheck, 1, 0)
	} else {
		sendMessage.Call(view.dailyTab, bmSetCheck, 1, 0)
		sendMessage.Call(view.industrialTab, bmSetCheck, 0, 0)
	}
	for i, tab := range view.periodTabs {
		checked := uintptr(0)
		if usagePeriod(i) == view.period {
			checked = 1
		}
		sendMessage.Call(tab, bmSetCheck, checked, 0)
	}
	sortUsage(rows, view.backgroundFirst)
	view.renderedApps = append(view.renderedApps[:0], rows...)
	values := make([][6]string, 0, len(rows))
	barValues := make([]float64, 0, len(rows))
	for _, row := range rows {
		var first string
		switch {
		case !row.firstLaunch.IsZero():
			first = row.firstLaunch.Local().Format("01-02 15:04:05")
		case !row.firstSeen.IsZero():
			first = row.firstSeen.Local().Format("15:04:05") + " 首见"
		}
		values = append(values, overviewUsageRow(row, first, view.industrial))
		value := row.foreground
		if view.backgroundFirst {
			value = row.background
		}
		barValues = append(barValues, float64(value))
	}
	rankingPlot := slices.ContainsFunc(barValues, func(n float64) bool { return n > 0 })
	emptyOther := overviewUsageRow(appUsage{}, "", view.industrial)[5]
	rankingOther := slices.ContainsFunc(values, func(row [6]string) bool { return row[5] != emptyOther })
	if rankingPlot != view.rankingPlot || rankingOther != view.rankingOther {
		view.rankingPlot = rankingPlot
		view.rankingOther = rankingOther
		w, h := clientSize(view.handle)
		view.layoutOverview(w, h)
	}
	view.listStyle.visual(7, true, 0b111110, 6, barValues)
	view.renderRows(values)
}

func overviewUsageRow(row appUsage, start string, industrial bool) [6]string {
	precision, duration := time.Second, clockDuration
	if industrial {
		precision, duration = 100*time.Millisecond, formatDuration
	}
	front := row.foreground.Truncate(precision)
	back := row.background.Truncate(precision)
	other := max(0, row.resident-row.foreground-row.background).Truncate(precision)
	return [6]string{row.name, start, duration(front + back + other), duration(front), duration(back), duration(other)}
}

func clockDuration(duration time.Duration) string {
	seconds := int64(duration / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

func (view *dashboardWindow) renderRows(rows [][6]string) {
	if slices.Equal(view.applied, rows) {
		return
	}
	if len(view.applied) != len(rows) {
		sendMessage.Call(view.list, 0x000B, 0, 0)
		defer func() {
			sendMessage.Call(view.list, 0x000B, 1, 0)
			invalidateRect.Call(view.list, 0, 0)
		}()
	}
	for i, values := range rows {
		if i >= len(view.applied) {
			setListCell(view.list, i, 0, values[0], true)
			view.applied = append(view.applied, [6]string{values[0]})
		}
		for column, value := range values {
			if value != view.applied[i][column] {
				setListCell(view.list, i, column, value, false)
			}
		}
		view.applied[i] = values
	}
	for i := len(view.applied) - 1; i >= len(rows); i-- {
		sendMessage.Call(view.list, lvmDeleteItem, uintptr(i), 0)
	}
	view.applied = view.applied[:len(rows)]
}

func setControlVisible(handle uintptr, visible bool) {
	if handle == 0 {
		return
	}
	style, _, _ := drawingWindowStyle.Call(handle, ^uintptr(15)) // GWL_STYLE
	if (style&0x10000000 != 0) == visible {
		return
	}
	command := uintptr(showHidden)
	if visible {
		command = 4 // SW_SHOWNOACTIVATE
	}
	showWindow.Call(handle, command)
}

func dashboardControl(parent, instance uintptr, className, name string, style, id uintptr) uintptr {
	if className == "Button" {
		style = style&^(0x1000|0x000f) | 0x000b // BS_OWNERDRAW
	}
	class, _ := syscall.UTF16PtrFromString(className)
	title, _ := syscall.UTF16PtrFromString(name)
	handle, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		wsChildVisible|0x04000000|style, 0, 0, 0, 0, parent, id, instance, 0)
	if className == "Button" && handle != 0 {
		setWindowSubclass.Call(handle, materialButtonCallback, 1, 0)
	}
	runtime.KeepAlive(class)
	runtime.KeepAlive(title)
	font, _, _ := getStockObject.Call(17) // DEFAULT_GUI_FONT
	sendMessage.Call(handle, wmSetFont, font, 1)
	return handle
}

func setControlText(handle uintptr, value string) {
	if text, err := syscall.UTF16PtrFromString(value); err == nil {
		setWindowText.Call(handle, uintptr(unsafe.Pointer(text)))
	}
}

func writeDisplayText(handle uintptr, value string) {
	if handle != 0 && controlText(handle) != value {
		setControlText(handle, value)
	}
}

func (view *dashboardWindow) setListHeadings(insert bool) {
	headings := [6]string{"应用（点击查看）", "启动 / 首见", "运行时长", "前台使用", "后台时长", "其他时长"}
	if view.industrial {
		headings[0] = "应用"
	}
	if view.detail.key != "" {
		headings = [6]string{"开始", "结束", "时长", "状态", "", ""}
	}
	for index, title := range headings {
		setListHeading(view.list, index, title, insert)
	}
	setListHeading(view.list, 6, "对比", insert)
}

func setListHeading(list uintptr, index int, title string, insert bool) {
	column := struct {
		mask                              uint32
		format, size                      int32
		text                              *uint16
		maxText, subitem, image, order    int32
		minimum, defaultWidth, idealWidth int32
	}{mask: 4}
	message := uintptr(0x1060) // LVM_SETCOLUMNW
	if insert {
		message = lvmInsertColumn
	} else {
		var current [128]uint16
		column.text, column.maxText = &current[0], int32(len(current))
		if got, _, _ := sendMessage.Call(list, 0x105f, uintptr(index), uintptr(unsafe.Pointer(&column))); got != 0 && syscall.UTF16ToString(current[:]) == title {
			return
		}
	}
	header, _ := syscall.UTF16PtrFromString(title)
	column.text, column.maxText = header, 0
	sendMessage.Call(list, message, uintptr(index), uintptr(unsafe.Pointer(&column)))
	runtime.KeepAlive(header)
}

func setListCell(list uintptr, row, column int, value string, insert bool) {
	text, err := syscall.UTF16PtrFromString(value)
	if err != nil {
		return
	}
	item := struct {
		mask             uint32
		row, column      int32
		state, stateMask uint32
		text             *uint16
		maxText, image   int32
		param            uintptr
		indent, groupID  int32
		columnCount      uint32
		columns, formats uintptr
		group            int32
	}{mask: 1, row: int32(row), column: int32(column), text: text}
	message := uintptr(lvmSetItemText)
	if insert {
		message = lvmInsertItem
	}
	sendMessage.Call(list, message, uintptr(row), uintptr(unsafe.Pointer(&item)))
	runtime.KeepAlive(text)
}

func showDashboardError(err error) {
	title, _ := syscall.UTF16PtrFromString("Chrona")
	text, _ := syscall.UTF16PtrFromString(err.Error())
	messageBox.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x10)
	runtime.KeepAlive(text)
	runtime.KeepAlive(title)
}
