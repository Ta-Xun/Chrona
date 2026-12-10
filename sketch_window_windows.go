package main

import "unsafe"

const (
	sketchCaptionHeight = 41
	captionMinID        = 130
	captionMaxID        = 131
	captionCloseID      = 132
)

var (
	drawingScreenToClient = user.NewProc("ScreenToClient")
	drawingWindowRect     = user.NewProc("GetWindowRect")
	drawingMonitorRect    = user.NewProc("MonitorFromRect")
	drawingMonitorInfo    = user.NewProc("GetMonitorInfoW")
	drawingMapPoints      = user.NewProc("MapWindowPoints")
	setNotebookDWM        = paperDWM.NewProc("DwmSetWindowAttribute")
)

func disableNotebookWindowTransition(hwnd uintptr) {
	const transitionsForcedDisabled = 3
	if setNotebookDWM.Find() == nil {
		enabled := uint32(1)
		setNotebookDWM.Call(hwnd, transitionsForcedDisabled, uintptr(unsafe.Pointer(&enabled)), unsafe.Sizeof(enabled))
	}
}

func cloakNotebook(hwnd uintptr, cloak uint32) bool {
	const cloakWindow = 13
	if setNotebookDWM.Find() != nil {
		return false
	}
	result, _, _ := setNotebookDWM.Call(hwnd, cloakWindow, uintptr(unsafe.Pointer(&cloak)), unsafe.Sizeof(cloak))
	return int32(result) >= 0
}

func (view *dashboardWindow) createCaption() {
	for index, label := range []string{"最小化", "最大化或还原", "关闭到托盘"} {
		view.caption[index] = dashboardControl(view.handle, view.instance, "Button", label, wsTabStop, uintptr(captionMinID+index))
	}
}

func (view *dashboardWindow) layoutCaption(width int) {
	for i, control := range view.caption {
		moveControl(control, width-view.px((3-i)*44+8), view.px(6), view.px(42), view.px(29))
	}
}

func (view *dashboardWindow) paintCaption(dc uintptr, width int) {
	height := view.px(sketchCaptionHeight)
	sketchPaper(dc, materialRect(0, 0, width, height), colorCanvas, view.scale)
	for pass := range 2 {
		y := int32(height - view.px(2+pass))
		pencilSegment(dc, pencilPoint{0, y}, pencilPoint{int32(width), y}, pencilMix(colorCanvas, colorMuted, 38-pass*12), view.scale, pass)
	}
	if view.workspace.railWidth(width) <= view.px(100) {
		paintGlyph(dc, view.px(15), view.px(11), view.px(18), colorInk, glyphClock)
		materialText(dc, view.font, colorMuted, materialRect(view.px(40), 0, width-view.px(190), height), "Chrona", 0)
	}
}

func (view *dashboardWindow) paintCaptionButton(item *workspaceDrawItem) {
	box := item.rect
	sketchControlPaper(item.dc, item.handle, box, colorCanvas, view.scale)
	state := materialButtons[item.handle]
	focused := item.state&0x10 != 0
	down := item.state&1 != 0 || (!pencilMotionOff && state.pressed > 0 && pencilFrame+1-state.pressed < 2)
	frame := pencilSeed(state.hover || focused || down)
	if state.hover || focused || down {
		inset := int32(view.px(4))
		mark := [4]int32{box[0] + inset, box[1] + inset, box[2] - inset, box[3] - inset}
		color := uintptr(colorSage)
		if item.id == captionCloseID {
			color = colorClay
		}
		sketchHatch(item.dc, mark, color, view.scale, frame, 54)
		if focused || down {
			sketchBox(item.dc, mark, colorInk, view.scale, frame, 2)
		}
		if down {
			pencilBurst(item.dc, mark, view.scale, frame)
		}
	}
	kind := glyphMinimize
	switch item.id {
	case captionMaxID:
		kind = glyphMaximize
		if zoomed, _, _ := windowZoomed.Call(view.handle); zoomed != 0 {
			kind = glyphRestore
		}
	case captionCloseID:
		kind = glyphClose
	}
	size := view.px(19)
	paintPencilGlyph(item.dc, (int(box[0]+box[2])-size)/2, (int(box[1]+box[3])-size)/2, size, colorInk, kind, frame)
}

func (view *dashboardWindow) captionCommand(id uint16) {
	switch id {
	case captionMinID:
		sendMessage.Call(view.handle, 0x0112, 0xf020, 0) // SC_MINIMIZE
	case captionMaxID:
		command := uintptr(0xf030) // SC_MAXIMIZE
		zoomed, _, _ := windowZoomed.Call(view.handle)
		willMaximize := zoomed != 0
		if pending := view.windowMotion.command; pending != 0 {
			if next := view.windowMotion.nextCommand; next != 0 {
				pending = next
			}
			willMaximize = pending&0xfff0 == 0xf030
		}
		if willMaximize {
			command = 0xf120 // SC_RESTORE
		}
		sendMessage.Call(view.handle, 0x0112, command, 0)
	case captionCloseID:
		view.hidePanel()
	}
}

func (view *dashboardWindow) hitCaption(hwnd, point uintptr) uintptr {
	p := pencilPoint{int32(int16(point)), int32(int16(point >> 16))}
	drawingScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&p)))
	x, y := int(p.x), int(p.y)
	w, h := clientSize(hwnd)
	zoomed, _, _ := windowZoomed.Call(hwnd)
	if zoomed == 0 {
		edge := view.px(6)
		left, right := x < edge, x >= w-edge
		top, bottom := y < edge, y >= h-edge
		switch {
		case top && left:
			return 13 // HTTOPLEFT
		case top && right:
			return 14
		case bottom && left:
			return 16
		case bottom && right:
			return 17
		case top:
			return 12
		case bottom:
			return 15
		case left:
			return 10
		case right:
			return 11
		}
	}
	if y < view.px(sketchCaptionHeight) && x < w-view.px(141) {
		return 2 // HTCAPTION, including native double-click and system menu.
	}
	return 1 // HTCLIENT
}

func fitMaximizedPaper(hwnd, bounds uintptr) {
	if zoomed, _, _ := windowZoomed.Call(hwnd); zoomed == 0 {
		return
	}
	monitor, _, _ := drawingMonitorRect.Call(bounds, 2)
	info := struct {
		size          uint32
		monitor, work [4]int32
		flags         uint32
	}{size: 40}
	if ok, _, _ := drawingMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
		copyMemory.Call(bounds, uintptr(unsafe.Pointer(&info.work[0])), unsafe.Sizeof(info.work))
	}
}
