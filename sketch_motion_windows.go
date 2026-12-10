package main

import (
	"path/filepath"
	"unsafe"
)

const pencilTimerID = 2

var (
	pencilFrame     int
	pencilMotionOff bool
	pencilKeyboard  bool
	windowVisible   = user.NewProc("IsWindowVisible")
	windowZoomed    = user.NewProc("IsZoomed")
)

func motionPreference(database string) string {
	return filepath.Join(filepath.Dir(database), "sketch-motion")
}

func (view *dashboardWindow) setDrawingTimer(active bool) {
	if active && !pencilMotionOff {
		setTimer.Call(view.handle, pencilTimerID, 125, 0)
	} else {
		killTimer.Call(view.handle, pencilTimerID)
	}
}

func (view *dashboardWindow) animateDrawing() {
	if !view.visible || !view.panelReady || pencilMotionOff {
		return
	}
	pencilFrame++
	for handle, state := range materialButtons {
		if state.hover {
			invalidateVisibleDrawing(handle)
		}
	}
	ui := view.workspace
	if _, active := view.sidebarCollectorState(); active {
		width, height := clientSize(ui.sidebar)
		width -= ui.px(10)
		x := ui.px(12)
		if width <= ui.px(100) {
			x = width/2 - ui.px(12)
		}
		invalidateDrawing(ui.sidebar, materialRect(x, height-ui.px(42), ui.px(24), ui.px(24)))
	}
	switch ui.page {
	case pageChat:
		if ui.chat.cancel != nil {
			invalidateDrawing(ui.body, ui.chatActivityRect())
		}
	}
}

func invalidateVisibleDrawing(handle uintptr) {
	if visible, _, _ := windowVisible.Call(handle); visible != 0 {
		invalidateRect.Call(handle, 0, 0)
	}
}

func invalidateDrawing(hwnd uintptr, r [4]int32) {
	invalidateRect.Call(hwnd, uintptr(unsafe.Pointer(&r[0])), 0)
}

func pencilSeed(active bool) int {
	if !active || pencilMotionOff {
		return 0
	}
	return pencilFrame % 3
}

func pencilBurst(dc uintptr, r [4]int32, scale, frame int) {
	pad := int32(sketchScale(scale, 4))
	from := [...]pencilPoint{{r[0], r[1] + pad}, {r[2], r[1] + pad}, {r[0], r[3] - pad}, {r[2], r[3] - pad}}
	to := [...]pencilPoint{{r[0] - pad, r[1]}, {r[2] + pad, r[1]}, {r[0] - pad, r[3]}, {r[2] + pad, r[3]}}
	for i := range from {
		pencilSegment(dc, from[i], to[i], colorClay, scale, frame+i)
	}
}

func pencilThinking(dc uintptr, r [4]int32, scale int) {
	seed := pencilSeed(true)
	s := int32(sketchScale(scale, 3))
	for i := range 3 {
		x := r[0] + int32(i)*s*2
		y := r[1] + int32((i+seed)%3-1)*s/2
		size := s
		if i == seed {
			size += s / 2
		}
		sketchLoop(dc, [4]int32{x, y, x + size, y + size}, colorInk, scale, seed+i, false)
	}
}
