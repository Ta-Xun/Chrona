package main

import (
	"math"
	"time"
	"unsafe"
)

const liveNotebookTimer = 19

type windowPictureBounds struct {
	origin pencilPoint
	w, h   int
}

type windowResizeMotion struct {
	layer             paperLayer
	old, next, frame  paperSheet
	from, to          windowPictureBounds
	command, argument uintptr
	nextCommand       uintptr
	animation         paperAnimation
	started, revealed time.Time
	cloaked, applying bool
}

type liveNotebookResize struct {
	active        bool
	pending       bool
	width, height int
	last          time.Time
}

func (view *dashboardWindow) beginLiveResize() {
	view.finishWindowMotion()
	width, height := clientSize(view.handle)
	view.liveResize = liveNotebookResize{active: true, width: width, height: height}
}

func (view *dashboardWindow) updateLiveResize() bool {
	s := &view.liveResize
	if !s.active {
		return false
	}
	width, height := clientSize(view.handle)
	if width == s.width && height == s.height {
		return true
	}
	first := !s.pending
	if view.turn.active {
		view.finishPaperTurn()
	}
	s.pending = true
	// The native window-drag loop can withhold WM_TIMER while the pointer
	// moves. Commit positions on size messages too, at a bounded rate.
	if time.Since(s.last) >= time.Second/40 {
		view.layoutLiveResize()
	} else if first {
		setTimer.Call(view.handle, liveNotebookTimer, 16, 0)
	}
	return true
}

func (view *dashboardWindow) layoutLiveResize() {
	s := &view.liveResize
	if !s.pending {
		return
	}
	s.pending = false
	s.last = time.Now()
	killTimer.Call(view.handle, liveNotebookTimer)
	s.width, s.height = clientSize(view.handle)
	view.workspace.liveLayout = true
	view.layoutNotebookBounds(true)
	redrawPaperWindow.Call(view.handle, 0, 0, 0x00a1)
}

func (view *dashboardWindow) finishLiveResize() {
	s := &view.liveResize
	if !s.active {
		return
	}
	width, height := clientSize(view.handle)
	s.pending = s.pending || width != s.width || height != s.height
	if !s.pending && s.last.IsZero() {
		s.active = false
		return
	}
	view.layoutLiveResize()
	s.active = false
	view.workspace.liveLayout = false
	view.overviewPaper.close()
	view.workspace.muralPaper.close()
	view.workspace.reportPaper.close()
	if d := view.drawer; d != nil && d.open {
		d.resized()
	}
	view.render()
	redrawPaperWindow.Call(view.handle, 0, 0, 0x00a1)
}

func drawResizeCard(dc uintptr, box [4]int32, tone uintptr, scale int) {
	fillWorkspace(dc, box, tone)
	sketchBox(dc, box, colorBorder, scale, 0, 2)
}

func notebookPictureBounds(hwnd uintptr) windowPictureBounds {
	w, h := clientSize(hwnd)
	var origin pencilPoint
	drawingMapPoints.Call(hwnd, 0, uintptr(unsafe.Pointer(&origin)), 1)
	return windowPictureBounds{origin, w, h}
}

func (view *dashboardWindow) copyWindowPicture(sheet *paperSheet, bounds windowPictureBounds) bool {
	source, _, _ := getControlDC.Call(view.handle)
	defer releaseControlDC.Call(view.handle, source)
	if !sheet.size(source, bounds.w, bounds.h) {
		return false
	}
	ok, _, _ := drawingBitBlt.Call(sheet.dc, 0, 0, uintptr(bounds.w), uintptr(bounds.h), source, 0, 0, 0xcc0020)
	if ok == 0 {
		view.paintOverview(sheet.dc)
		printChildControls(view.handle, sheet.dc)
	}
	if image, ok := paperLayerImages[view.turn.layer.handle]; ok && view.turn.active {
		x, y, w, h := view.turnBounds()
		drawingBitBlt.Call(sheet.dc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), image.source,
			uintptr(image.x), uintptr(image.y), 0xcc0020)
	}
	return true
}

func (view *dashboardWindow) switchWindowSize(hwnd, command, argument uintptr) uintptr {
	m := &view.windowMotion
	if m.command != 0 {
		m.nextCommand = command
		return 0
	}
	if !m.revealed.IsZero() {
		view.finishWindowMotion()
	}
	m.from = notebookPictureBounds(hwnd)
	if (m.layer.handle != 0 || m.layer.initWindow(view, "-ResizeCover", false) == nil) &&
		view.copyWindowPicture(&m.old, m.from) &&
		m.layer.presentScreen(m.old.dc, 0, 0, m.from.origin, m.from.w, m.from.h, 255) {
		m.command, m.argument = command, argument
		m.animation.begin(hwnd)
		return 0
	}
	view.finishWindowMotion()
	result, _, _ := defaultWindowProc.Call(hwnd, 0x0112, command, argument)
	return result
}

func (view *dashboardWindow) prepareWindowMotion() bool {
	m := &view.windowMotion
	paperWindowPos.Call(m.layer.handle, ^uintptr(0), 0, 0, 0, 0, 0x0013)
	m.cloaked = cloakNotebook(view.handle, 1)
	m.applying = true
	defaultWindowProc.Call(view.handle, 0x0112, m.command, m.argument)
	m.applying = false
	m.to = notebookPictureBounds(view.handle)
	if !m.cloaked || m.from == m.to || !m.next.size(m.old.dc, m.to.w, m.to.h) ||
		!m.frame.size(m.old.dc, max(m.from.w, m.to.w), max(m.from.h, m.to.h)) {
		return false
	}
	// Build the final layout at its actual DPI and size before the cover moves.
	view.paintOverview(m.next.dc)
	printChildControls(view.handle, m.next.dc)
	m.started = time.Now()
	return true
}

func (view *dashboardWindow) stepWindowMotion() {
	m := &view.windowMotion
	if !m.revealed.IsZero() {
		if time.Since(m.revealed) >= 2*time.Second/60 {
			view.completeWindowMotion()
		}
		return
	}
	if m.started.IsZero() && !view.prepareWindowMotion() {
		view.revealWindowMotion()
		return
	}
	const duration = 200 * time.Millisecond
	t := min(1, float64(time.Since(m.started))/float64(duration))
	if pencilMotionOff {
		t = 1
	}
	p := t * t * (3 - 2*t)
	lerp := func(a, b int) int { return a + int(math.Round(float64(b-a)*p)) }
	w, h := lerp(m.from.w, m.to.w), lerp(m.from.h, m.to.h)
	origin := pencilPoint{int32(lerp(int(m.from.origin.x), int(m.to.origin.x))), int32(lerp(int(m.from.origin.y), int(m.to.origin.y)))}
	sketchCachedPaper(m.frame.dc, materialRect(0, 0, w, h), colorCanvas, view.scale)
	// Draw both layouts at 1:1. The window edges move, and the final
	// layout takes over with its own unchanged type and chart dimensions.
	fade := func(start, finish float64) float64 {
		f := max(0, min(1, (t-start)/(finish-start)))
		return f * f * (3 - 2*f)
	}
	oldOpacity := uint8(255 * (1 - fade(.38, .68)))
	newOpacity := uint8(255 * fade(.31, .65))
	blendPaper(m.frame.dc, 0, 0, min(w, m.old.width), min(h, m.old.height), m.old.dc, 0, 0, oldOpacity)
	blendPaper(m.frame.dc, 0, 0, min(w, m.next.width), min(h, m.next.height), m.next.dc, 0, 0, newOpacity)
	if !m.layer.presentScreen(m.frame.dc, 0, 0, origin, w, h, 255) || t >= 1 {
		view.revealWindowMotion()
	}
}

func (view *dashboardWindow) revealWindowMotion() {
	m := &view.windowMotion
	if m.cloaked {
		paperWindowPos.Call(m.layer.handle, ^uintptr(0), 0, 0, 0, 0, 0x0013)
		cloakNotebook(view.handle, 0)
		m.cloaked = false
		redrawPaperWindow.Call(view.handle, 0, 0, 0x01a1)
		flushPaperDrawing.Call()
		m.revealed = time.Now()
		return
	}
	view.completeWindowMotion()
}

func (view *dashboardWindow) completeWindowMotion() {
	next := view.windowMotion.nextCommand
	view.finishWindowMotion()
	if next != 0 && view.visible {
		postMessage.Call(view.handle, 0x0112, next, 0)
	}
}

func (view *dashboardWindow) finishWindowMotion() {
	m := &view.windowMotion
	m.animation.end()
	if m.cloaked {
		cloakNotebook(view.handle, 0)
	}
	m.layer.hide()
	m.old.close()
	m.next.close()
	m.frame.close()
	m.started, m.revealed, m.command, m.argument = time.Time{}, time.Time{}, 0, 0
	m.nextCommand = 0
	m.cloaked, m.applying = false, false
}
