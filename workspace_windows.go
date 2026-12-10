package main

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"syscall"
	"time"
	"unsafe"
)

type workspacePage int

const (
	pageOverview workspacePage = iota
	pageChat
	pageReport
	pageSettings
)

const (
	navOverviewID = 115
	navChatID     = 116
	navReportID   = 117
	navSettingsID = 118
	rangeDayID    = 430
	rangeWeekID   = 431
	rangeMonthID  = 432
	rangePrevID   = 433
	rangeNextID   = 434
	rangeNowID    = 435
	railTodayID   = 450

	workspaceReply    = 0x8004
	workspaceReport   = 0x8005
	workspaceNavigate = 0x8006
	workspaceModels   = 0x8008
)

var (
	setBkColor = gdi.NewProc("SetBkColor")
)

type workspaceUI struct {
	host, sidebar, body, instance            uintptr
	font, titleFont, strong, icon            uintptr
	scale                                    int
	className, database                      string
	page                                     workspacePage
	built                                    [4]bool
	pageErrors                               [4]error
	startupOption, suspended                 bool
	nav                                      [4]uintptr
	stickers                                 [3]uintptr
	groups                                   [4][]uintptr
	buttonStyle                              map[uintptr]bool
	mutedLabels                              map[uintptr]bool
	whiteLabels                              map[uintptr]bool
	canvas, white, field, rail, ledger, plot uintptr
	railSheet                                paperSheet
	reportPaper                              paperSheet
	muralPaper                               paperSheet
	muralPage                                workspacePage
	muralFocus                               uintptr
	muralChatEmpty                           bool
	liveLayout                               bool
	nextPage                                 workspacePage
	navigationQueued                         bool
	onNavigate                               func(workspacePage)
	beforeNavigate                           func()
	deferNavigate                            func(workspacePage) bool
	openOverviewPeriod                       func(usagePeriod)
	afterNavigate                            func()
	collectorState                           func() (string, bool)
	onDrawingPreference                      func(bool)
	ctx                                      context.Context
	stop                                     context.CancelFunc
	chat                                     chatPane
	report                                   reportPane
	settings                                 settingsPane
}

type datePicker struct {
	span                     usageReportRange
	tabs                     [3]uintptr
	prev, next, today, dates uintptr
}

func (ui *workspaceUI) init() error {
	ui.ctx, ui.stop = context.WithCancel(context.Background())
	ui.built[pageOverview] = true
	ui.buttonStyle = make(map[uintptr]bool)
	ui.mutedLabels = make(map[uintptr]bool)
	ui.whiteLabels = make(map[uintptr]bool)
	ui.canvas = paperBrush(ui.host, ui.scale, colorCanvas)
	ui.white = paperBrush(ui.host, ui.scale, colorPaper)
	ui.field, _, _ = createBrush.Call(colorField)
	ui.rail = paperBrush(ui.host, ui.scale, colorRail)
	ui.ledger = paperBrush(ui.host, ui.scale, colorLedger)
	ui.plot = paperBrush(ui.host, ui.scale, colorPlot)
	name, _ := syscall.UTF16PtrFromString(ui.className + "-Workspace")
	cursor, _, _ := loadCursor.Call(0, 32512)
	class := windowClass{instance: ui.instance, cursor: cursor, name: uintptr(unsafe.Pointer(name))}
	class.procedure = syscall.NewCallback(ui.windowProc)
	atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class)))
	runtime.KeepAlive(name)
	if atom == 0 {
		return fmt.Errorf("注册主窗口页面: %w", err)
	}
	const controlParent = 0x00010000
	const childClip = 0x46000000 // WS_CHILD | WS_CLIPCHILDREN | WS_CLIPSIBLINGS
	ui.sidebar, _, _ = createWindow.Call(controlParent, atom, 0, childClip|0x10000000, 0, 0, 0, 0, ui.host, 0, ui.instance, 0)
	ui.body, _, err = createWindow.Call(controlParent, atom, 0, childClip, 0, 0, 0, 0, ui.host, 0, ui.instance, 0)
	if ui.sidebar == 0 || ui.body == 0 {
		return fmt.Errorf("创建主窗口页面: %w", err)
	}
	for i, title := range []string{"总览", "AI 对话", "用量报告", "设置"} {
		ui.nav[i] = ui.button(ui.sidebar, title, uintptr(navOverviewID+i), false)
	}
	for i, title := range []string{"今天", "昨天", "本周"} {
		ui.stickers[i] = ui.button(ui.sidebar, title, uintptr(railTodayID+i), false)
	}
	ui.show(pageOverview)
	return nil
}

func (ui *workspaceUI) close() {
	ui.reportPaper.close()
	ui.muralPaper.close()
	ui.chat.transcriptPaper.close()
	ui.railSheet.close()
	if ui.stop != nil {
		ui.stop()
	}
	if ui.canvas != 0 {
		deleteGDI.Call(ui.canvas)
	}
	if ui.white != 0 {
		deleteGDI.Call(ui.white)
	}
	if ui.field != 0 {
		deleteGDI.Call(ui.field)
	}
	if ui.rail != 0 {
		deleteGDI.Call(ui.rail)
	}
	deleteGDI.Call(ui.ledger)
	deleteGDI.Call(ui.plot)
	ui.report.listStyle.close()
	if ui.report.compactValue != 0 {
		deleteGDI.Call(ui.report.compactValue)
	}
}

func (ui *workspaceUI) px(value int) int { return value * ui.scale / 96 }

func (ui *workspaceUI) control(parent uintptr, class, caption string, style, id, font uintptr) uintptr {
	handle := dashboardControl(parent, ui.instance, class, caption, style, id)
	sendMessage.Call(handle, wmSetFont, font, 1)
	return handle
}

func (ui *workspaceUI) label(page workspacePage, text string, muted, headline bool) uintptr {
	font := ui.font
	if headline {
		font = ui.titleFont
	}
	h := ui.control(ui.body, "Static", text, 0, 0, font)
	ui.groups[page] = append(ui.groups[page], h)
	ui.mutedLabels[h] = muted
	return h
}

func (ui *workspaceUI) button(parent uintptr, text string, id uintptr, primary bool) uintptr {
	h := ui.control(parent, "Button", text, wsTabStop|0x000b, id, ui.font) // BS_OWNERDRAW
	ui.buttonStyle[h] = primary
	return h
}

func (ui *workspaceUI) action(page workspacePage, text string, id uintptr, primary bool) uintptr {
	h := ui.button(ui.body, text, id, primary)
	ui.groups[page] = append(ui.groups[page], h)
	return h
}

func (ui *workspaceUI) edit(page workspacePage, class string, style, id, limit uintptr) uintptr {
	h := ui.control(ui.body, class, "", wsTabStop|style, id, ui.font)
	ui.groups[page] = append(ui.groups[page], h)
	if limit != 0 {
		sendMessage.Call(h, 0x00C5, limit, 0) // EM_SETLIMITTEXT
	}
	return h
}

func (ui *workspaceUI) navigate(page workspacePage) {
	if ui.deferNavigate != nil && ui.deferNavigate(page) {
		return
	}
	if page == ui.page {
		return
	}
	if ui.beforeNavigate != nil {
		ui.beforeNavigate()
	}
	if !ui.built[page] {
		if ui.pageErrors[page] == nil {
			switch page {
			case pageChat:
				ui.pageErrors[page] = ui.initChat()
			case pageReport:
				ui.pageErrors[page] = ui.initReport()
			case pageSettings:
				ui.initSettings()
			}
		}
		if err := ui.pageErrors[page]; err != nil {
			for _, h := range ui.groups[page] {
				setControlVisible(h, false)
			}
			showDashboardError(err)
			return
		}
		ui.built[page] = true
	}
	ui.show(page)
}

func (ui *workspaceUI) show(page workspacePage) {
	if ui.page == pageChat && page != pageChat {
		if ui.chat.cancel == nil {
			ui.persistChat()
		}
		ui.chat.transcriptPaper.close()
	}
	ui.page = page
	for i, controls := range ui.groups {
		for _, h := range controls {
			setControlVisible(h, workspacePage(i) == page)
		}
	}
	setControlVisible(ui.body, page != pageOverview)
	ui.refreshNav()
	if ui.onNavigate != nil {
		ui.onNavigate(page)
	}
	switch page {
	case pageChat:
		ui.renderChat()
		if ui.chat.cancel == nil {
			setKeyboardFocus.Call(ui.chat.prompt)
		}
	case pageReport:
		ui.loadReport()
		for i, period := range []usagePeriod{periodToday, periodWeek, periodMonth} {
			if period == ui.report.picker.span.Period {
				setKeyboardFocus.Call(ui.report.picker.tabs[i])
				break
			}
		}
	case pageSettings:
		ui.refreshStartup()
	}
	if ui.afterNavigate != nil {
		ui.afterNavigate()
	}
}

func (ui *workspaceUI) suspend() {
	if ui.built[pageChat] && ui.chat.cancel == nil {
		ui.persistChat()
	}
	ui.suspended = true
	ui.reportPaper.close()
	ui.muralPaper.close()
	ui.chat.transcriptPaper.close()
	ui.report.listStyle.discardBuffer()
	if ui.chat.cancel != nil {
		ui.chat.cancel()
	}
	if ui.chat.transcript != 0 {
		setControlText(ui.chat.transcript, "")
	}
	if ui.report.chart != nil {
		ui.report.data = rangeUsageReport{}
		ui.report.applied = nil
		clear(ui.report.cache)
		ui.report.chart.stopReveal()
		ui.report.chart.raster.close()
		ui.report.chart.composed.close()
		ui.report.chart.signature = 0
		ui.report.chart.set(nil, false, -1)
		sendMessage.Call(ui.report.list, 0x1009, 0, 0) // LVM_DELETEALLITEMS
	}
}

func (ui *workspaceUI) refreshNav() {
	for _, tab := range ui.nav {
		invalidateRect.Call(tab, 0, 0)
	}
}

var notebookLayoutInProgress bool
var notebookLiveReflow bool

var (
	beginControlMoves = user.NewProc("BeginDeferWindowPos")
	deferControlMove  = user.NewProc("DeferWindowPos")
	endControlMoves   = user.NewProc("EndDeferWindowPos")
)

type notebookMove struct {
	handle uintptr
	bounds [4]int32
}

type notebookMoveGroup struct {
	parent uintptr
	moves  []notebookMove
}

var notebookMoves []notebookMoveGroup

func enqueueNotebookMove(parent uintptr, move notebookMove) {
	for i := range notebookMoves {
		group := &notebookMoves[i]
		if group.parent != parent {
			continue
		}
		for j := range group.moves {
			if group.moves[j].handle == move.handle {
				group.moves[j] = move
				return
			}
		}
		group.moves = append(group.moves, move)
		return
	}
	notebookMoves = append(notebookMoves, notebookMoveGroup{parent, []notebookMove{move}})
}

func commitNotebookMoves() {
	const flags = 0x001c // NOACTIVATE | NOZORDER | NOREDRAW
	for _, group := range notebookMoves {
		batch, _, _ := beginControlMoves.Call(uintptr(len(group.moves)))
		for _, move := range group.moves {
			if batch == 0 {
				break
			}
			r := move.bounds
			batch, _, _ = deferControlMove.Call(batch, move.handle, 0, uintptr(r[0]), uintptr(r[1]), uintptr(r[2]-r[0]), uintptr(r[3]-r[1]), flags)
		}
		if batch != 0 {
			if applied, _, _ := endControlMoves.Call(batch); applied != 0 {
				continue
			}
		}
		for _, move := range group.moves {
			r := move.bounds
			paperWindowPos.Call(move.handle, 0, uintptr(r[0]), uintptr(r[1]), uintptr(r[2]-r[0]), uintptr(r[3]-r[1]), flags)
		}
	}
	notebookMoves = notebookMoves[:0]
}

func moveControl(h uintptr, x, y, width, height int) {
	if h == 0 {
		return
	}
	width, height = max(0, width), max(0, height)
	var r [4]int32
	parent, _, _ := sketchParent.Call(h)
	if notebookLiveReflow {
		enqueueNotebookMove(parent, notebookMove{h, materialRect(x, y, width, height)})
		return
	}
	drawingWindowRect.Call(h, uintptr(unsafe.Pointer(&r[0])))
	drawingMapPoints.Call(0, parent, uintptr(unsafe.Pointer(&r[0])), 2)
	if r == materialRect(x, y, width, height) {
		return
	}
	flags := uintptr(0x0014) // SWP_NOACTIVATE | SWP_NOZORDER
	if notebookLayoutInProgress {
		flags |= 0x0008 // SWP_NOREDRAW
	}
	paperWindowPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), flags)
}

func clientSize(h uintptr) (int, int) {
	var rect [4]int32
	getClientRect.Call(h, uintptr(unsafe.Pointer(&rect)))
	return int(rect[2]), int(rect[3])
}

func (ui *workspaceUI) layout(width, height int) {
	ui.layoutRail(width, height)
	width -= ui.railWidth(width)
	height -= ui.px(sketchCaptionHeight)
	switch ui.page {
	case pageChat:
		ui.layoutChat(width, height)
	case pageReport:
		ui.layoutReport(width, height)
	case pageSettings:
		ui.layoutSettings(width)
	}
	invalidateRect.Call(ui.body, 0, 0)
	invalidateRect.Call(ui.sidebar, 0, 0)
}

func (ui *workspaceUI) windowProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch message {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		var paint materialPaint
		dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		ui.paintSurface(hwnd, dc)
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		return 0
	case 0x0318: // WM_PRINTCLIENT
		ui.paintSurface(hwnd, wParam)
		return 0
	case 0x002B: // WM_DRAWITEM
		var item workspaceDrawItem
		copyMemory.Call(uintptr(unsafe.Pointer(&item)), lParam, unsafe.Sizeof(item))
		if !queueDirectButtonPaint(item) {
			ui.paintButton(&item)
		}
		return 1
	case 0x0138, 0x0133: // WM_CTLCOLORSTATIC / WM_CTLCOLOREDIT
		ink, bg, brush := uintptr(colorInk), uintptr(colorCanvas), ui.canvas
		if ui.mutedLabels[lParam] {
			ink = colorMuted
		}
		if hwnd == ui.sidebar {
			bg, brush = colorRail, ui.rail
		} else if message == 0x0133 || ui.whiteLabels[lParam] {
			bg, brush = colorPaper, ui.white
		}
		if lParam != 0 && lParam == ui.report.chartLabel {
			bg, brush = colorPlot, ui.plot
		}
		if lParam != 0 && (lParam == ui.chat.prompt || lParam == ui.settings.fields[0] || lParam == ui.settings.fields[1] || lParam == ui.settings.fields[2]) {
			bg, brush = colorField, ui.field
		}
		setTextColor.Call(wParam, ink)
		setBkColor.Call(wParam, bg)
		if message == 0x0138 && brush != ui.field {
			alignPaperBrush(wParam, lParam, hwnd, 0)
		}
		return brush
	case wmNotify:
		if result, handled := materialListDraw(lParam, ui.report.list); handled {
			return result
		}
	case wmCommand:
		if notice := uint16(wParam >> 16); notice == 0x0100 || notice == 0x0200 { // Edit focus changed.
			if lParam != 0 && (lParam == ui.chat.prompt || slices.Contains(ui.settings.fields[:], lParam)) {
				ui.refreshFieldOutline(lParam)
			}
		}
		if uint16(wParam>>16) == 0 && ui.command(uint16(wParam)) {
			return 0
		}
	case workspaceReply:
		ui.receiveChat()
		return 0
	case workspaceReport:
		ui.receiveReport()
		return 0
	case workspaceModels:
		ui.receiveModels()
		return 0
	case workspaceNavigate:
		ui.navigationQueued = false
		if !ui.suspended {
			ui.navigate(ui.nextPage)
		}
		return 0
	}
	result, _, _ := defaultWindowProc.Call(hwnd, message, wParam, lParam)
	return result
}

func (ui *workspaceUI) queuePage(page workspacePage) {
	ui.nextPage = page
	if !ui.navigationQueued {
		ui.navigationQueued = true
		postMessage.Call(ui.body, workspaceNavigate, 0, 0)
	}
}

func (ui *workspaceUI) command(id uint16) bool {
	switch {
	case id >= navOverviewID && id <= navSettingsID:
		ui.queuePage(workspacePage(id - navOverviewID))
	case id >= railTodayID && id < railTodayID+3:
		if ui.openOverviewPeriod != nil {
			ui.openOverviewPeriod(usagePeriod(id - railTodayID))
		}
	case id >= rangeDayID && id <= rangeNowID:
		ui.changeRange(id)
	case id == chatSendID:
		ui.sendChat()
	case id == chatNewID:
		ui.newChat()
	case id == chatHistoryID:
		ui.showChatHistory()
	case id == chatConfigureID:
		ui.navigate(pageSettings)
	case id == chatSuggestion1 || id == chatSuggestion2 || id == chatSuggestion3 || id == chatSuggestion4:
		for i, suggestion := range suggestionIDs {
			if uintptr(id) == suggestion {
				setControlText(ui.chat.prompt, suggestedQuestions[i])
				break
			}
		}
		setKeyboardFocus.Call(ui.chat.prompt)
	case id == settingsSaveID:
		ui.saveSettings()
	case id == settingsModelID:
		ui.chooseModel()
	case id == settingsStartupID:
		ui.changeStartup()
	case id == settingsMotionID:
		ui.changeDrawingMotion()
	case id >= reportFrontID && id <= reportDaysID:
		ui.report.tab = int(id - reportFrontID)
		ui.renderReportTable()
	case id == reportRunningID:
		ui.report.tab = 3
		ui.renderReportTable()
	case id == reportChartDaysID || id == reportChartHoursID:
		ui.report.hourly = id == reportChartHoursID
		ui.report.chart.redrawData()
		ui.renderReportChart()
	default:
		return false
	}
	return true
}

func (ui *workspaceUI) createPicker(page workspacePage, period usagePeriod) datePicker {
	p := datePicker{span: newUsageReportRange(period, time.Now())}
	titles := [...]string{"日", "周", "月"}
	if page == pageReport {
		titles = [...]string{"日报", "周报", "月报"}
	}
	for i, title := range titles {
		p.tabs[i] = ui.action(page, title, rangeDayID+uintptr(i), false)
	}
	p.prev = ui.action(page, "‹", rangePrevID, false)
	p.next = ui.action(page, "›", rangeNextID, false)
	p.today = ui.action(page, "当前", rangeNowID, false)
	p.dates = ui.label(page, "", false, false)
	ui.renderPicker(&p)
	return p
}

func (ui *workspaceUI) layoutPicker(p *datePicker, x, y int) {
	for i, tab := range p.tabs {
		moveControl(tab, x+ui.px(48*i), y, ui.px(47), ui.px(32))
	}
	moveControl(p.prev, x+ui.px(153), y, ui.px(29), ui.px(32))
	moveControl(p.dates, x+ui.px(187), y+ui.px(7), ui.px(161), ui.px(23))
	moveControl(p.next, x+ui.px(349), y, ui.px(31), ui.px(32))
	moveControl(p.today, x+ui.px(387), y, ui.px(79), ui.px(32))
}

func (ui *workspaceUI) renderPicker(p *datePicker) {
	setControlText(p.dates, p.span.caption())
	for i, period := range []usagePeriod{periodToday, periodWeek, periodMonth} {
		ui.buttonStyle[p.tabs[i]] = period == p.span.Period
		invalidateRect.Call(p.tabs[i], 0, 0)
	}
	current := newUsageReportRange(p.span.Period, time.Now())
	var canAdvance uintptr
	if p.span.Start.Before(current.Start) {
		canAdvance = 1
	}
	enableWindow.Call(p.next, canAdvance)
	enableWindow.Call(p.today, canAdvance)
}

func (ui *workspaceUI) changeRange(id uint16) {
	if ui.page != pageChat && ui.page != pageReport {
		return
	}
	p := &ui.report.picker
	if ui.page == pageChat {
		p = &ui.chat.picker
	}
	next := p.span
	now := time.Now()
	switch id {
	case rangePrevID:
		next = next.move(-1)
	case rangeNextID:
		next = next.move(1)
	case rangeNowID:
		next = newUsageReportRange(next.Period, now)
	default:
		period := [...]usagePeriod{periodToday, periodWeek, periodMonth}[id-rangeDayID]
		anchor := next.Start
		if next == newUsageReportRange(next.Period, now) {
			anchor = now
		}
		next = newUsageReportRange(period, anchor)
	}
	if next == p.span || next.Start.After(now) || next.Start.Year() < 1700 {
		return
	}
	p.span = next
	ui.renderPicker(p)
	if ui.page == pageReport {
		ui.loadReport()
	}
}

type workspaceDrawItem struct {
	controlType, id, item, action, state uint32
	handle, dc                           uintptr
	rect                                 [4]int32
	data                                 uintptr
}

func fillWorkspace(dc uintptr, bounds [4]int32, color uintptr) {
	brush, _, _ := createBrush.Call(color)
	fillRect.Call(dc, uintptr(unsafe.Pointer(&bounds)), brush)
	deleteGDI.Call(brush)
}

func (ui *workspaceUI) paintButton(item *workspaceDrawItem) {
	if item.id >= railTodayID && item.id < railTodayID+3 {
		ui.paintRailSticker(item, int(item.id)-railTodayID)
		return
	}
	if item.id >= navOverviewID && item.id <= navSettingsID {
		ui.paintRailButton(item)
		return
	}
	surface := uintptr(colorCanvas)
	mode, active := buttonOutlined, false
	switch {
	case item.id == settingsStartupID || item.id == settingsMotionID:
		surface, mode = colorPaper, buttonToggle
		active = materialButtons[item.handle].check != 0
	case item.id == chatSendID || item.id == settingsSaveID:
		mode = buttonFilled
		if item.id == chatSendID {
			surface = colorField
		}
	case item.id == settingsModelID:
		surface = colorField
	case item.id == chatSuggestion1 || item.id == chatSuggestion2 || item.id == chatSuggestion3 || item.id == chatSuggestion4:
		ui.paintStarter(item)
		return
	case item.id == reportChartDaysID || item.id == reportChartHoursID:
		surface, mode, active = colorPlot, buttonPill, ui.buttonStyle[item.handle]
	case item.id >= rangeDayID && item.id <= rangeMonthID,
		item.id >= reportFrontID && item.id <= reportDaysID, item.id == reportRunningID:
		mode, active = buttonPill, ui.buttonStyle[item.handle]
	case item.id >= rangePrevID && item.id <= rangeNowID:
		mode = buttonQuiet
	}
	if ui.page == pageChat && item.id >= rangeDayID && item.id <= rangeNowID {
		surface = colorPaper
	}
	font := ui.strong
	if it := item.id; it >= rangeDayID && it <= rangeNowID {
		font = ui.font
	}
	drawMaterialButton(item, font, ui.scale, surface, mode, active)
}

func (ui *workspaceUI) paintStarter(item *workspaceDrawItem) {
	box := item.rect
	sketchControlPaper(item.dc, item.handle, box, colorCanvas, ui.scale)
	active := materialButtons[item.handle].hover || item.state&0x11 != 0
	frame := pencilSeed(active)
	mark := [4]int32{box[0] + int32(ui.px(6)), box[1] + int32(ui.px(8)), box[2] - int32(ui.px(6)), box[3] - int32(ui.px(7))}
	tilt := 1.0
	if item.id == chatSuggestion1 || item.id == chatSuggestion4 {
		tilt = -1
	}
	sketchTilt(item.dc, mark, tilt, func() {
		markerSurface(item.dc, mark, ui.scale, 5, 4, colorPaper, 0, .7, false)
		sketchTape(item.dc, int(mark[0])+ui.px(15), int(mark[1])-ui.px(4), ui.px(29), ui.px(8), ui.scale)
	})
	if active {
		sketchCross(item.dc, mark, colorSage, ui.scale, frame, 32)
	}
	state := materialButtons[item.handle]
	if item.state&1 != 0 || (!pencilMotionOff && state.pressed > 0 && pencilFrame+1-state.pressed < 2) {
		pencilBurst(item.dc, mark, ui.scale, frame)
	}
	y := int(box[1]) + int(box[3]-box[1])/2 - ui.px(8)
	icon := glyphTrend
	if item.id == chatSuggestion2 {
		icon = glyphClock
	} else if item.id == chatSuggestion3 {
		icon = glyphOverview
	} else if item.id == chatSuggestion4 {
		icon = glyphReport
	}
	paintPencilGlyph(item.dc, int(box[0])+ui.px(15), y, ui.px(16), colorInk, icon, frame)
	box[0] += int32(ui.px(39))
	box[2] -= int32(ui.px(8))
	materialText(item.dc, ui.font, colorInk, box, controlText(item.handle), 0)
}

func (ui *workspaceUI) paintSurface(hwnd, dc uintptr) {
	width, height := clientSize(hwnd)
	if hwnd == ui.sidebar {
		ui.paintRail(dc, width, height)
		return
	}
	if ui.page == pageReport {
		ui.reportPaper.paint(dc, width, height, func(stock uintptr) {
			sketchPaper(stock, materialRect(0, 0, width, height), colorCanvas, ui.scale)
			ui.paintReport(stock, width, height)
		})
		if ui.report.loading {
			pencilThinking(dc, ui.reportActivityRect(), ui.scale)
		}
		return
	}
	focus, _, _ := getFocus.Call()
	if focus != ui.chat.prompt && !slices.Contains(ui.settings.fields[:], focus) {
		focus = 0
	}
	empty := ui.page == pageChat && len(ui.chat.turns) == 0 && ui.chat.pending.Question == ""
	changed := ui.muralPage != ui.page || ui.muralFocus != focus || ui.muralChatEmpty != empty
	if changed {
		ui.muralPage, ui.muralFocus, ui.muralChatEmpty = ui.page, focus, empty
	}
	ui.muralPaper.paintChanges(dc, width, height, changed, func(stock uintptr) {
		sketchPaper(stock, materialRect(0, 0, width, height), colorCanvas, ui.scale)
		if !ui.liveLayout {
			ui.paintChapterBackdrop(stock, width, height)
		}
		switch ui.page {
		case pageChat:
			ui.paintChat(stock, width, height)
		case pageSettings:
			ui.paintSettings(stock, width)
		}
	})
	if ui.page == pageChat && ui.chat.cancel != nil {
		pencilThinking(dc, ui.chatActivityRect(), ui.scale)
	}
}

func (ui *workspaceUI) paintChapterBackdrop(dc uintptr, width, height int) {
	px := ui.px
	switch ui.page {
	case pageChat:
		x, span := ui.centered(width, 820)
		art := min(px(215), span-px(265))
		sketchChapter(dc, x+span-art-px(96), px(5), art, ui.scale, pageChat)
		margin := (width - span) / 2
		if margin >= px(125) {
			sketchChapter(dc, width-margin+px(9), height-px(169), min(margin-px(14), px(330)), ui.scale, pageChat)
			wash := marginSketch{dc: dc, x: float64(px(15)), y: float64(height - px(198)), size: float64(min(margin, px(260))) / 230}
			wash.wash(pagePigments[pageChat].wash, 0, 5, 193, 120, 29)
			wash.loop(pagePigments[pageChat].ink, 45, 72, 63, 35, 24)
			wash.star(pagePigments[pageChat].ink, 114, 33, 8)
			wash.stroke(pagePigments[pageChat].ink, 48, [2]float64{35, 38}, [2]float64{41, 1}, [2]float64{62, -38}, [2]float64{99, -49}, [2]float64{125, -30}, [2]float64{110, -8}, [2]float64{86, -14}, [2]float64{82, -52}, [2]float64{117, -90}, [2]float64{157, -99})
			wash.star(pagePigments[pageChat].ink, 102, -121, 8)
			wash.star(pagePigments[pageChat].ink, 163, -84, 5)
		} else if height >= px(560) {
			sketchMarginWash(dc, width, height-px(113), ui.scale, pageChat)
		}
	case pageSettings:
		x, span := ui.settingsBody(width)
		art := min(px(265), span-px(218))
		sketchChapter(dc, x+span-art, px(7), art, ui.scale, pageSettings)
		if height >= px(565) {
			sketchWorktable(dc, x+px(1), height-px(150), span-px(29), ui.scale)
			sketchMarginWash(dc, width, height, ui.scale, pageSettings)
		}
	}
}
