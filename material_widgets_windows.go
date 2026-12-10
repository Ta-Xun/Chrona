package main

import (
	"math"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

var (
	createPen         = gdi.NewProc("CreatePen")
	getFocus          = user.NewProc("GetFocus")
	getControlDC      = user.NewProc("GetDC")
	releaseControlDC  = user.NewProc("ReleaseDC")
	trackMouseEvent   = user.NewProc("TrackMouseEvent")
	setWindowSubclass = commonControls.NewProc("SetWindowSubclass")
	defSubclassProc   = commonControls.NewProc("DefSubclassProc")
	imageListCreate   = commonControls.NewProc("ImageList_Create")
	imageListDestroy  = commonControls.NewProc("ImageList_Destroy")
)

type materialButtonMode uint8

const (
	buttonQuiet materialButtonMode = iota
	buttonOutlined
	buttonFilled
	buttonPill
	buttonToggle
)

type materialButtonState struct {
	check   uintptr
	hover   bool
	pressed int
}

var materialButtons = make(map[uintptr]materialButtonState)
var materialButtonCallback = syscall.NewCallback(materialButtonProc)
var materialButtonPaper paperSheet
var controlIdentifier = user.NewProc("GetDlgCtrlID")
var editCueCallback = syscall.NewCallback(editCueProc)

func styleEditCue(hwnd, kind uintptr) {
	setWindowSubclass.Call(hwnd, editCueCallback, 1, kind)
}

func editCueProc(hwnd, message, wParam, lParam, id, kind uintptr) uintptr {
	result, _, _ := defSubclassProc.Call(hwnd, message, wParam, lParam)
	if message != 0x000f && message != 0x0318 {
		return result
	}
	length, _, _ := getWindowTextLength.Call(hwnd)
	if length != 0 {
		return result
	}
	dc := wParam
	if message == 0x000f {
		dc, _, _ = getControlDC.Call(hwnd)
		defer releaseControlDC.Call(hwnd, dc)
	}
	if dc == 0 {
		return result
	}
	width, height := clientSize(hwnd)
	font, _, _ := sendMessage.Call(hwnd, 0x31, 0, 0) // WM_GETFONT.
	hint := "搜索应用"
	rect := materialRect(0, 0, width, height)
	if kind == 1 {
		hint = "输入关于使用时间的问题…"
		left := height / 3
		rect = materialRect(left, 0, width-left, height/2)
	}
	materialText(dc, font, colorMuted, rect, hint, 0)
	return result
}

func materialButtonProc(hwnd, message, wParam, lParam, id, data uintptr) uintptr {
	state := materialButtons[hwnd]
	switch message {
	case 0x0014:
		return 1
	case 0x000f: // Commit the owner-drawn paper and ink together.
		var paint materialPaint
		dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		paintBufferedButton(hwnd, dc)
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		return 0
	case 0x0317, 0x0318: // WM_PRINT / WM_PRINTCLIENT
		paintBufferedButton(hwnd, wParam)
		return 0
	case 0x0007, 0x0008, 0x000a, 0x0202: // Focus, enable, mouse release.
		invalidateRect.Call(hwnd, 0, 0)
	case 0x00F0: // BM_GETCHECK
		return state.check
	case 0x00F2: // BM_GETSTATE
		result, _, _ := defSubclassProc.Call(hwnd, message, wParam, lParam)
		return result | state.check
	case 0x00F1: // BM_SETCHECK
		if state.check != wParam {
			state.check = wParam
			materialButtons[hwnd] = state
			invalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if !state.hover {
			state.hover = true
			materialButtons[hwnd] = state
			requestPencilLeave(hwnd)
			invalidateRect.Call(hwnd, 0, 0)
		}
	case 0x02A3: // WM_MOUSELEAVE
		state.hover = false
		materialButtons[hwnd] = state
		invalidateRect.Call(hwnd, 0, 0)
	case 0x0201, 0x00f5: // WM_LBUTTONDOWN, BM_CLICK
		state.pressed = pencilFrame + 1
		materialButtons[hwnd] = state
		invalidateRect.Call(hwnd, 0, 0)
	case 0x0082: // WM_NCDESTROY
		delete(materialButtons, hwnd)
	}
	result, _, _ := defSubclassProc.Call(hwnd, message, wParam, lParam)
	return result
}

func paintBufferedButton(hwnd, dc uintptr) {
	w, h := clientSize(hwnd)
	if !materialButtonPaper.size(dc, w, h) {
		return
	}
	parent, _, _ := sketchParent.Call(hwnd)
	controlID, _, _ := controlIdentifier.Call(hwnd)
	box := materialRect(0, 0, w, h)
	fillWorkspace(materialButtonPaper.dc, box, colorCanvas)
	item := workspaceDrawItem{controlType: 4, id: uint32(controlID), action: 1, handle: hwnd, dc: materialButtonPaper.dc, rect: box}
	result, _, _ := defSubclassProc.Call(hwnd, 0x00f2, 0, 0)
	if result&4 != 0 {
		item.state |= 1
	}
	if focus, _, _ := getFocus.Call(); focus == hwnd {
		item.state |= 0x10
	}
	if style, _, _ := drawingWindowStyle.Call(hwnd, ^uintptr(15)); style&0x08000000 != 0 {
		item.state |= 4
	}
	sendMessage.Call(parent, 0x2b, controlID, uintptr(unsafe.Pointer(&item)))
	drawingBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), materialButtonPaper.dc, 0, 0, 0xcc0020)
}

func queueDirectButtonPaint(item workspaceDrawItem) bool {
	if item.controlType != 4 || item.dc == materialButtonPaper.dc {
		return false
	}
	invalidateRect.Call(item.handle, 0, 0)
	return true
}

func materialRect(x, y, width, height int) [4]int32 {
	return [4]int32{int32(x), int32(y), int32(x + width), int32(y + height)}
}

func requestPencilLeave(hwnd uintptr) {
	track := struct {
		size, flags uint32
		window      uintptr
		delay       uint32
	}{window: hwnd, flags: 2} // TME_LEAVE
	track.size = uint32(unsafe.Sizeof(track))
	trackMouseEvent.Call(uintptr(unsafe.Pointer(&track)))
}

func materialText(dc, font, color uintptr, rect [4]int32, label string, flags uintptr) {
	text, err := syscall.UTF16PtrFromString(label)
	if err != nil {
		return
	}
	var old uintptr
	if font != 0 {
		old, _, _ = selectGDI.Call(dc, font)
	}
	setBkMode.Call(dc, 1)
	setTextColor.Call(dc, color)
	const singleLine = 0x0004 | 0x0020 | 0x0800 | 0x8000 // Middle, single line, literal &, ellipsis.
	drawText.Call(dc, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(&rect)), singleLine|flags)
	runtime.KeepAlive(text)
	if old != 0 {
		selectGDI.Call(dc, old)
	}
}

func drawMaterialButton(item *workspaceDrawItem, font uintptr, scale int, surface uintptr, mode materialButtonMode, selected bool) {
	if item.handle == 0 || item.dc == 0 {
		return
	}
	px := func(n int) int { return sketchScale(scale, n) }
	state := materialButtons[item.handle]
	inkFrame := pencilSeed(state.hover)
	focus, disabled := item.state&0x10 != 0, item.state&4 != 0
	pressed := item.state&1 != 0
	rect := item.rect
	sketchControlPaper(item.dc, item.handle, rect, surface, scale)
	box := [4]int32{rect[0] + int32(px(5)), rect[1] + int32(px(5)), rect[2] - int32(px(5)), rect[3] - int32(px(7))}
	ink := uintptr(colorInk)
	if disabled {
		ink = pencilMix(surface, colorMuted, 65)
	}
	if mode == buttonToggle {
		y := int(rect[1]+rect[3])/2 - px(10)
		track := materialRect(int(rect[0])+px(4), y, px(43), px(20))
		tone, pigment := uintptr(0xd7dadb), uintptr(0)
		knob, label := px(3), "关闭"
		if selected {
			tone, pigment, knob, label = 0xc8d8c9, colorSage, px(25), "开启"
		}
		markerSurface(item.dc, track, scale, 10, 2, tone, pigment, 1.3, false, inkFrame)
		markerSurface(item.dc, materialRect(int(track[0])+knob, y+px(2), px(16), px(16)), scale, 8, 1, colorPaper, 0, 1.15, false, inkFrame)
		rect[0] += int32(px(54))
		materialText(item.dc, font, ink, rect, label, 0)
		return
	}
	switch {
	case mode == buttonFilled && !disabled:
		depth := 4
		if pressed {
			box[1] += int32(px(3))
			box[3] += int32(px(3))
			depth = 1
			rect[1] += int32(px(3))
			rect[3] += int32(px(3))
		}
		markerSurface(item.dc, box, scale, 4, depth, pencilMix(colorPaper, colorClay, 35), colorClay, 1.8, true, inkFrame)
	case mode == buttonOutlined:
		markerSurface(item.dc, box, scale, 4, 2, colorPaper, 0, .9, false, inkFrame)
	case mode == buttonPill && selected:
		mark := box
		mark[1] = mark[3] - int32(px(5))
		mark[0] += int32(px(5))
		mark[2] -= int32(px(5))
		seed := pencilSeed(state.hover)
		sketchTilt(item.dc, mark, float64(seed)-1.8, func() {
			markerSurface(item.dc, mark, scale, 3, 0, pencilMix(colorPaper, colorClay, 31), colorClay, 0, false)
		})
	case (state.hover || focus) && !disabled:
		markerSurface(item.dc, box, scale, 5, 0, pencilMix(surface, colorClay, 14), 0, .65, false, inkFrame)
	}
	if focus && pencilKeyboard {
		y := box[3] + int32(px(1))
		pencilSegment(item.dc, pencilPoint{box[0] + 2, y}, pencilPoint{box[2] - 2, y}, colorInk, scale, 42)
	}
	label := controlText(item.handle)
	if item.id == chatSendID && label == "发送" {
		label = "发送 ↑"
	}
	rect[0] += int32(px(3))
	rect[2] -= int32(px(3))
	materialText(item.dc, font, ink, rect, label, 1)
}

type materialList struct {
	rows, handle uintptr
}

type materialTable struct {
	font, strong, mono, small, smallMono uintptr
	scale, columns, numeric, barColumn   int
	badges                               bool
	values                               []float64
	barPixels                            []int
	barWidth                             int
	hover                                int
	order                                []int
	paper                                paperSheet
	drawMargin                           func(uintptr, [4]int32, int)
}

var materialTables = make(map[uintptr]*materialTable)
var materialListCallback = syscall.NewCallback(materialListProc)

func styleMaterialList(list, font, strong uintptr, scale int) materialList {
	// The native ListView uses the small image slot height to size rows.
	// A blank image list keeps native keyboard, focus, scroll and hit testing.
	rows, _, _ := imageListCreate.Call(1, uintptr(48*scale/96), 0x20, 1, 1)
	materialTables[list] = &materialTable{font: font, strong: strong, mono: paperFont(paperFaces.latin, scale, 15, 600),
		small: paperFont(paperFaces.body, scale, 14, 600), smallMono: paperFont(paperFaces.latin, scale, 13, 600),
		scale: scale, barColumn: -1, hover: -1}
	setWindowSubclass.Call(list, materialListCallback, 3, 0)
	if rows != 0 {
		sendMessage.Call(list, 0x1003, 1, rows) // LVM_SETIMAGELIST, LVSIL_SMALL
	}
	sendMessage.Call(list, 0x1001, 0, colorLedger) // LVM_SETBKCOLOR
	sendMessage.Call(list, 0x1024, 0, colorInk)    // LVM_SETTEXTCOLOR
	sendMessage.Call(list, 0x1026, 0, colorLedger) // LVM_SETTEXTBKCOLOR
	header, _, _ := sendMessage.Call(list, 0x101f, 0, 0)
	if header != 0 {
		sendMessage.Call(header, wmSetFont, font, 1)
		setWindowSubclass.Call(header, materialHeaderCallback, 1, list)
	}
	return materialList{rows, list}
}

func (style materialList) rankColumn(last int) {
	order := []int{0, last}
	for i := 1; i < last; i++ {
		order = append(order, i)
	}
	materialTables[style.handle].order = order
	native := make([]int32, len(order))
	for i, col := range order {
		native[i] = int32(col)
	}
	sendMessage.Call(style.handle, 0x103a, uintptr(len(native)), uintptr(unsafe.Pointer(&native[0]))) // LVM_SETCOLUMNORDERARRAY
	runtime.KeepAlive(native)
}

func (style materialList) close() {
	if table := materialTables[style.handle]; table != nil {
		table.paper.close()
		for _, font := range []uintptr{table.mono, table.small, table.smallMono} {
			if font != 0 {
				deleteGDI.Call(font)
			}
		}
	}
	delete(materialTables, style.handle)
	if style.rows != 0 {
		imageListDestroy.Call(style.rows)
	}
}

func materialListProc(hwnd, message, wParam, lParam, id, data uintptr) uintptr {
	table := materialTables[hwnd]
	if table != nil {
		switch message {
		case 0x0014: // WM_ERASEBKGND
			return 1
		case 0x000f:
			if notebookLayoutInProgress {
				var paint materialPaint
				beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
				endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
				return 0
			}
			if table.columns > 0 {
				table.paintClient(hwnd)
				sketchScrollBars(hwnd, 0, table.scale)
				return 0
			}
		case 0x0200:
			hit := [6]int32{int32(int16(lParam)), int32(int16(lParam >> 16))}
			result, _, _ := sendMessage.Call(hwnd, 0x1012, 0, uintptr(unsafe.Pointer(&hit))) // LVM_HITTEST
			row := int(int32(result))
			if row != table.hover {
				invalidateTableRow(hwnd, table.hover)
				table.hover = row
				invalidateTableRow(hwnd, row)
				requestPencilLeave(hwnd)
			}
		case 0x02a3:
			invalidateTableRow(hwnd, table.hover)
			table.hover = -1
		}
	}
	result, _, _ := defSubclassProc.Call(hwnd, message, wParam, lParam)
	if table != nil {
		switch message {
		case 0x000f, 0x0085, 0x00a0, 0x0114, 0x0115, 0x020a:
			sketchScrollBars(hwnd, 0, table.scale)
		case 0x0317: // WM_PRINT includes the non-client area in window coordinates.
			if lParam&2 != 0 {
				sketchScrollBars(hwnd, wParam, table.scale)
			}
		}
	}
	return result
}

func invalidateTableRow(hwnd uintptr, row int) {
	if row < 0 {
		return
	}
	var r [4]int32
	if ok, _, _ := sendMessage.Call(hwnd, 0x100e, uintptr(row), uintptr(unsafe.Pointer(&r[0]))); ok != 0 {
		r[0] = 0
		width, _ := clientSize(hwnd)
		r[2] = int32(width)
		invalidateDrawing(hwnd, r)
	}
}

func setMaterialColumnWidth(list uintptr, column, width int) {
	want := uintptr(max(0, width))
	if current, _, _ := sendMessage.Call(list, 0x101d, uintptr(column), 0); current != want {
		sendMessage.Call(list, lvmSetColWidth, uintptr(column), want)
	}
}

func (style materialList) discardBuffer() {
	if table := materialTables[style.handle]; table != nil {
		table.paper.close()
	}
}

func (table *materialTable) paintClient(hwnd uintptr) {
	var paint materialPaint
	dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
	defer endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
	w, h := clientSize(hwnd)
	area := paint.area
	// The header is a real child window with its own paint and input.
	if header, _, _ := sendMessage.Call(hwnd, 0x101f, 0, 0); header != 0 {
		var bounds [4]int32
		drawingWindowRect.Call(header, uintptr(unsafe.Pointer(&bounds[0])))
		drawingMapPoints.Call(0, hwnd, uintptr(unsafe.Pointer(&bounds[0])), 2)
		area[1] = max(area[1], bounds[3])
	}
	if area[2] <= area[0] || area[3] <= area[1] || dc == 0 {
		return
	}
	if !table.paper.size(dc, w, h) {
		table.paintVisibleRows(hwnd, dc, area)
		return
	}
	table.paintVisibleRows(hwnd, table.paper.dc, area)
	drawingBitBlt.Call(dc, uintptr(area[0]), uintptr(area[1]), uintptr(area[2]-area[0]), uintptr(area[3]-area[1]),
		table.paper.dc, uintptr(area[0]), uintptr(area[1]), 0xcc0020)
}

func (table *materialTable) paintVisibleRows(hwnd, dc uintptr, area [4]int32) {
	saved, _, _ := saveSketchDC.Call(dc)
	defer restoreSketchDC.Call(dc, saved)
	paperApplyClip.Call(dc, uintptr(area[0]), uintptr(area[1]), uintptr(area[2]), uintptr(area[3]))
	fillWorkspace(dc, area, colorLedger)
	top, _, _ := sendMessage.Call(hwnd, 0x1027, 0, 0)  // LVM_GETTOPINDEX
	page, _, _ := sendMessage.Call(hwnd, 0x1028, 0, 0) // LVM_GETCOUNTPERPAGE
	count, _, _ := sendMessage.Call(hwnd, 0x1004, 0, 0)
	table.paintMargin(hwnd, dc, count)
	for row := top; row < min(count, top+page+2); row++ {
		var item [4]int32
		if ok, _, _ := sendMessage.Call(hwnd, 0x100e, row, uintptr(unsafe.Pointer(&item[0]))); ok != 0 && item[3] > area[1] && item[1] < area[3] {
			table.paintRow(hwnd, dc, row)
		}
	}
}

func (table *materialTable) paintMargin(hwnd, dc, count uintptr) {
	if table.drawMargin == nil {
		return
	}
	w, h := clientSize(hwnd)
	y := sketchScale(table.scale, 32)
	if count > 0 {
		var last [4]int32
		if ok, _, _ := sendMessage.Call(hwnd, 0x100e, count-1, uintptr(unsafe.Pointer(&last[0]))); ok != 0 {
			y = max(y, int(last[3])+sketchScale(table.scale, 6))
		}
	}
	if y < h {
		table.drawMargin(dc, materialRect(0, y, w, h-y), table.scale)
	}
}

func (style materialList) visual(columns int, badges bool, numeric, barColumn int, values []float64) {
	table := materialTables[style.handle]
	if table == nil {
		return
	}
	width := table.trackWidth(style.handle, barColumn)
	sameStyle := table.columns == columns && table.badges == badges && table.numeric == numeric && table.barColumn == barColumn
	if sameStyle && width == table.barWidth && slices.Equal(table.values, values) {
		return
	}
	table.columns, table.badges, table.numeric, table.barColumn = columns, badges, numeric, barColumn
	table.values = values
	table.barWidth = width
	peak := 0.0
	for _, v := range values {
		peak = max(peak, v)
	}
	pixels := make([]int, len(values))
	if peak > 0 && width > sketchScale(table.scale, 12) {
		for row, value := range values {
			if value > 0 {
				pixels[row] = min(width, max(sketchScale(table.scale, 14), int(float64(width)*math.Pow(value/peak, .65))))
			}
		}
	}
	if !sameStyle {
		invalidateRect.Call(style.handle, 0, 0)
	} else {
		for row := range max(len(pixels), len(table.barPixels)) {
			if pixelAt(pixels, row) != pixelAt(table.barPixels, row) {
				invalidateTableRow(style.handle, row)
			}
		}
	}
	table.barPixels = pixels
}

func pixelAt(widths []int, row int) int {
	if row < len(widths) {
		return widths[row]
	}
	return 0
}

func (table *materialTable) trackWidth(list uintptr, column int) int {
	if column < 0 {
		return 0
	}
	w, _, _ := sendMessage.Call(list, 0x101d, uintptr(column), 0)
	width, _ := clientSize(list)
	pad := 10
	if width < sketchScale(table.scale, 570) {
		pad = 7
	}
	return max(0, int(w)-2*sketchScale(table.scale, pad))
}

type materialCustomDraw struct {
	header           listNotificationHeader
	stage            uint32
	dc               uintptr
	rect             [4]int32
	spec             uintptr
	state            uint32
	param            uintptr
	text, background uint32
	subitem          int32
}

func materialListDraw(address, list uintptr) (uintptr, bool) {
	if address == 0 || list == 0 {
		return 0, false
	}
	var header listNotificationHeader
	copyMemory.Call(uintptr(unsafe.Pointer(&header)), address, unsafe.Sizeof(header))
	if header.window != list || header.code != -12 { // NM_CUSTOMDRAW
		return 0, false
	}
	var item materialCustomDraw
	copyMemory.Call(uintptr(unsafe.Pointer(&item)), address, unsafe.Offsetof(item.subitem))
	switch item.stage {
	case 1: // CDDS_PREPAINT
		if table := materialTables[list]; table != nil {
			width, height := clientSize(list)
			sketchPaper(item.dc, materialRect(0, 0, width, height), colorLedger, table.scale)
			if table.drawMargin != nil {
				count, _, _ := sendMessage.Call(list, 0x1004, 0, 0)
				table.paintMargin(list, item.dc, count)
			}
		}
		return 0x20, true
	case 0x10001: // CDDS_ITEMPREPAINT
		if table := materialTables[list]; table != nil && table.columns > 0 {
			if table.paintRow(list, item.dc, item.spec) {
				return 4, true
			} // CDRF_SKIPDEFAULT.
		}
		item.text = colorInk
		item.background = colorPaper
		if item.spec%2 == 1 {
			item.background = colorLedger
		}
		selected, _, _ := sendMessage.Call(list, 0x102C, item.spec, 2) // LVM_GETITEMSTATE, LVIS_SELECTED
		if selected != 0 {
			item.text, item.background = colorInk, colorTint
		}
		copyMemory.Call(address+unsafe.Offsetof(item.text), uintptr(unsafe.Pointer(&item.text)), 8)
		return 0x10, true // CDRF_NOTIFYPOSTPAINT
	case 0x10002: // CDDS_ITEMPOSTPAINT
		line := item.rect
		line[1] = line[3] - 1
		fillWorkspace(item.dc, line, colorBorder)
	}
	return 0, true
}

func (table *materialTable) paintRow(list, dc, row uintptr) bool {
	var rect [4]int32
	ok, _, _ := sendMessage.Call(list, 0x100e, row, uintptr(unsafe.Pointer(&rect[0]))) // LVM_GETITEMRECT, LVIR_BOUNDS.
	if ok == 0 || rect[3] <= rect[1] {
		return false
	}
	width, _ := clientSize(list)
	px := func(v int) int { return max(1, v*table.scale/96) }
	bg, fg := uintptr(colorLedger), uintptr(colorInk)
	state, _, _ := sendMessage.Call(list, 0x102c, row, 3)
	if row%2 == 1 {
		bg = pencilMix(colorLedger, colorBacking, 38)
	}
	if state&2 != 0 || int(row) == table.hover {
		bg, fg = colorTint, colorInk
	}
	rowBox := materialRect(0, int(rect[1]), width, int(rect[3]-rect[1]))
	sketchPaper(dc, rowBox, bg, table.scale)
	frame := 0
	if state&2 != 0 || int(row) == table.hover {
		band := materialRect(px(1), int(rect[1])+px(3), px(9), int(rect[3]-rect[1])-px(6))
		sketchHatch(dc, band, colorClay, table.scale, frame, 70)
	}
	left := int(rect[0])
	for _, col := range table.order {
		if col >= table.columns {
			continue
		}
		w, _, _ := sendMessage.Call(list, 0x101d, uintptr(col), 0) // LVM_GETCOLUMNWIDTH.
		right := left + int(w)
		if w == 0 {
			continue
		}
		hpad := 10
		compact := width < px(570)
		if compact {
			hpad = 7
			if col == 0 && table.badges {
				hpad = 4
			}
		}
		if table.numeric&(1<<col) != 0 {
			hpad = 6
			if compact {
				hpad = 3
			}
		}
		box := [4]int32{int32(left + px(hpad)), rect[1], int32(right - px(hpad)), rect[3]}
		text := materialCell(list, row, col)
		font, ink, align := table.font, fg, uintptr(0)
		if table.numeric&(1<<col) != 0 {
			align = 2
			if text == "00:00:00" || text == "0s" || text == "0 秒" {
				ink = colorMuted
			}
			if table.mono != 0 && strings.Contains(text, ":") {
				font = table.mono
			}
			if compact {
				if len(text) == 8 && strings.Count(text, ":") == 2 {
					text = strings.TrimPrefix(text, "0")
				} else if col == 1 && len(text) == 14 && text[5] == ' ' {
					box[1] += int32(px(1))
					box[3] = box[1] + int32(px(22))
					materialText(dc, table.smallMono, ink, box, text[:5], 2)
					box[1], box[3] = box[3]-1, rect[3]-int32(px(1))
					text = text[6:]
				} else {
					text = strings.ReplaceAll(text, " ", "")
				}
			}
		}
		if col == 0 && table.badges {
			badgeRoom := px(55)
			if compact {
				badgeRoom = px(75)
			}
			if table.badges && text != "" && box[2]-box[0] > int32(badgeRoom) {
				size := 22
				if compact {
					size = 19
					font = table.font
				}
				paintAppBadge(dc, table.font, int(box[0]), int(rect[1])+(int(rect[3]-rect[1])-px(size))/2, px(size), text)
				box[0] += int32(px(size + 6))
			}
		} else if table.numeric&(1<<col) == 0 && state&2 == 0 {
			ink = colorMuted
		}
		if compact {
			if font == table.mono && table.smallMono != 0 {
				font = table.smallMono
			} else if table.small != 0 {
				font = table.small
			}
		}
		if table.numeric&(1<<col) != 0 && !compact && table.smallMono != 0 && strings.Contains(text, ":") &&
			pencilTextWidth(dc, font, text) > int(box[2]-box[0]) {
			font = table.smallMono
		}
		if col == table.barColumn {
			barWidth := int(box[2] - box[0])
			if barWidth > px(12) {
				barY := (int(rect[1]) + int(rect[3]) - px(11)) / 2
				markerSurface(dc, materialRect(int(box[0]), barY, barWidth, px(11)), table.scale, 6, 0, pencilMix(colorLedger, colorMuted, 9), 0, 0, false)
				if used := min(barWidth, pixelAt(table.barPixels, int(row))); used > 0 {
					pigment := uintptr(colorClay)
					if row%2 == 1 {
						pigment = colorSage
					}
					markerSurface(dc, materialRect(int(box[0]), barY, used, px(11)), table.scale, 6, 0, pencilMix(colorPaper, pigment, 26), pigment, .7, false)
				}
			}
		}
		if compact && col == 0 && table.badges && pencilTextWidth(dc, font, text) > int(box[2]-box[0]) {
			materialCompactName(dc, font, ink, box, text, px(20))
		} else if !(compact && align == 2 && strings.HasSuffix(text, "s") &&
			pencilTextWidth(dc, font, text) > int(box[2]-box[0]) && paintCompactDuration(dc, font, ink, box, text)) {
			materialText(dc, font, ink, box, text, align)
		}
		left = right
	}
	if focus, _, _ := getFocus.Call(); state&1 != 0 && focus == list {
		pencilSegment(dc, pencilPoint{int32(px(2)), rect[1]}, pencilPoint{int32(px(3)), rect[3]}, colorInk, table.scale, pencilSeed(true))
	}
	dashes := make([]pencilPoint, 0, width/max(1, px(8)))
	count := make([]uint32, 0, width/max(1, px(16)))
	for x := px(7); x < width-px(6); x += px(16) {
		dashes = append(dashes, pencilPoint{int32(x), rect[3] - 2}, pencilPoint{int32(min(width, x+px(8))), rect[3] - int32((x/px(16))%2+1)})
		count = append(count, 2)
	}
	pencilLines(dc, dashes, count, colorBorder, 1)
	return true
}

func paintCompactDuration(dc, font, ink uintptr, box [4]int32, text string) bool {
	room := int(box[2] - box[0])
	for i := len(text) - 2; i >= 0; i-- {
		if text[i] != 'h' && text[i] != 'm' {
			continue
		}
		a, b := text[:i+1], text[i+1:]
		if pencilTextWidth(dc, font, a) > room || pencilTextWidth(dc, font, b) > room {
			continue
		}
		middle := (box[1] + box[3]) / 2
		upper, lower := box, box
		upper[3], lower[1] = middle, middle
		materialText(dc, font, ink, upper, a, 2)
		materialText(dc, font, ink, lower, b, 2)
		return true
	}
	return false
}

func materialCompactName(dc, font, ink uintptr, box [4]int32, name string, lineHeight int) {
	if name == "Visual Studio Code" && pencilTextWidth(dc, font, "VS Code") <= int(box[2]-box[0]) {
		materialText(dc, font, ink, box, "VS Code", 0)
		return
	}
	for split := strings.LastIndexByte(name, ' '); split > 0; split = strings.LastIndexByte(name[:split], ' ') {
		first, last := name[:split], name[split+1:]
		if max(pencilTextWidth(dc, font, first), pencilTextWidth(dc, font, last)) <= int(box[2]-box[0]) {
			center := (box[1] + box[3]) / 2
			upper, lower := box, box
			upper[1], upper[3] = center-int32(lineHeight), center
			lower[1], lower[3] = center, center+int32(lineHeight)
			materialText(dc, font, ink, upper, first, 0)
			materialText(dc, font, ink, lower, last, 0)
			return
		}
	}
	materialText(dc, font, ink, box, name, 0)
}

func materialCell(list, row uintptr, col int) string {
	var text [256]uint16
	item := struct {
		mask             uint32
		row, col         int32
		state, stateMask uint32
		text             *uint16
		length           int32
	}{row: int32(row), col: int32(col), text: &text[0], length: int32(len(text))}
	sendMessage.Call(list, 0x1073, row, uintptr(unsafe.Pointer(&item))) // LVM_GETITEMTEXTW.
	return syscall.UTF16ToString(text[:])
}

func paintAppBadge(dc, font uintptr, x, y, size int, name string) {
	letter, _ := utf8.DecodeRuneInString(strings.TrimSpace(name))
	box := materialRect(x, y, size, size)
	shades := [...]uintptr{colorClay, colorSage}
	shade := shades[int(letter)%len(shades)]
	scale := max(96, size*96/21)
	sketchHatch(dc, [4]int32{box[0] + 3, box[1] + 3, box[2] - 3, box[3] - 3}, shade, scale, 0, 36)
	sketchLoop(dc, box, colorMuted, scale, int(letter)%3, false)
	materialText(dc, font, colorInk, box, string(unicode.ToUpper(letter)), 1)
}

type materialPaint struct {
	dc            uintptr
	erase         int32
	area          [4]int32
	restore, more int32
	reserved      [32]byte
}

type materialHeaderItem struct {
	mask           uint32
	size           int32
	text, bitmap   uintptr
	length, format int32
	param          uintptr
}

var materialHeaderCallback = syscall.NewCallback(materialHeaderProc)

func materialHeaderProc(hwnd, message, wParam, lParam, id, list uintptr) uintptr {
	switch message {
	case 0x0014:
		return 1
	case 0x000F:
		var paint materialPaint
		dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		if !notebookLayoutInProgress {
			paintMaterialHeader(hwnd, dc, materialTables[list])
		}
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		return 0
	case 0x0318: // WM_PRINTCLIENT
		paintMaterialHeader(hwnd, wParam, materialTables[list])
		return 0
	}
	result, _, _ := defSubclassProc.Call(hwnd, message, wParam, lParam)
	return result
}

func paintMaterialHeader(hwnd, dc uintptr, table *materialTable) {
	if table == nil {
		return
	}
	width, height := clientSize(hwnd)
	sketchPaper(dc, materialRect(0, 0, width, height), colorField, table.scale)
	count, _, _ := sendMessage.Call(hwnd, 0x1200, 0, 0) // HDM_GETITEMCOUNT
	for i := uintptr(0); i < count; i++ {
		var rect [4]int32
		var label [120]uint16
		item := materialHeaderItem{mask: 2, text: uintptr(unsafe.Pointer(&label[0])), length: int32(len(label))}
		sendMessage.Call(hwnd, 0x1207, i, uintptr(unsafe.Pointer(&rect))) // HDM_GETITEMRECT
		sendMessage.Call(hwnd, 0x120b, i, uintptr(unsafe.Pointer(&item))) // HDM_GETITEMW
		hpad := 10
		font := table.font
		if width < 570*table.scale/96 {
			hpad = 7
			if table.small != 0 {
				font = table.small
			}
		}
		if table.numeric&(1<<i) != 0 {
			hpad = 6
			if table.small != 0 {
				font = table.small
			}
		}
		rect[0] += int32(max(5, hpad*table.scale/96))
		rect[2] -= int32(max(5, hpad*table.scale/96))
		align := uintptr(0)
		if table.numeric&(1<<i) != 0 {
			align = 2
		}
		if rect[2] > rect[0] {
			materialText(dc, font, colorMuted, rect, syscall.UTF16ToString(label[:]), align)
		}
	}
	pencilSegment(dc, pencilPoint{0, int32(height - 2)}, pencilPoint{int32(width), int32(height - 2)}, colorPencil, table.scale, 16)
}
