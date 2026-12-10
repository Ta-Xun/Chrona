package main

import (
	"slices"
	"time"
	"unsafe"
)

var paperWindowPos = user.NewProc("SetWindowPos")
var paperChildWindow = user.NewProc("GetWindow")
var paperApplyClip = gdi.NewProc("IntersectClipRect")

type paperTurn struct {
	layer      paperLayer
	brush      paintedPage
	old, fresh paperSheet
	active     bool
	covered    bool
	pending    func()
	started    time.Time
	erasing    time.Time
	animation  paperAnimation
}

func easePaper(p float64) float64 {
	p = 1 - max(0, min(1, p))
	return 1 - p*p*p
}

func blendPaper(dc uintptr, x, y, w, h int, src uintptr, sx, sy int, opacity uint8) {
	if w > 0 && h > 0 && opacity > 0 {
		paperGlaze.Call(dc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), src, uintptr(sx), uintptr(sy), uintptr(w), uintptr(h), uintptr(opacity)<<16)
	}
}
func (view *dashboardWindow) preparePaperTurn() error {
	return view.turn.layer.init(view, "-PaperTurn")
}

func (view *dashboardWindow) copyNotebook(sheet *paperSheet, includeDrawer bool) bool {
	width, height := clientSize(view.handle)
	dc, _, _ := getControlDC.Call(view.handle)
	defer releaseControlDC.Call(view.handle, dc)
	if !sheet.size(dc, width, height) {
		return false
	}
	view.paintNotebookPaper(sheet.dc, width, height)
	excluded := append([]uintptr{view.workspace.sidebar}, view.caption[:]...)
	if view.drawer != nil && !includeDrawer {
		excluded = append(excluded, view.drawer.host)
	}
	printChildControls(view.handle, sheet.dc, excluded...)
	return true
}

func printChildControls(parent, dc uintptr, excluded ...uintptr) {
	// Compose only the notebook's visible controls. The transition child itself
	// is deliberately excluded, including when rapid navigation retargets it.
	var controls []uintptr
	child, _, _ := paperChildWindow.Call(parent, 5) // GW_CHILD
	for child != 0 {
		if style, _, _ := drawingWindowStyle.Call(child, ^uintptr(15)); style&0x10000000 != 0 && !slices.Contains(excluded, child) {
			controls = append(controls, child)
		}
		child, _, _ = paperChildWindow.Call(child, 2) // GW_HWNDNEXT
	}
	for i := len(controls) - 1; i >= 0; i-- {
		child := controls[i]
		var r [4]int32
		drawingWindowRect.Call(child, uintptr(unsafe.Pointer(&r[0])))
		drawingMapPoints.Call(0, parent, uintptr(unsafe.Pointer(&r[0])), 2)
		if r[2] <= r[0] || r[3] <= r[1] {
			continue
		}
		saved, _, _ := saveSketchDC.Call(dc)
		if saved == 0 {
			continue
		}
		paperApplyClip.Call(dc, uintptr(r[0]), uintptr(r[1]), uintptr(r[2]), uintptr(r[3]))
		sketchOffset.Call(dc, uintptr(r[0]), uintptr(r[1]), 0)
		sendMessage.Call(child, 0x0317, dc, 0x1e) // WM_PRINT including child controls
		restoreSketchDC.Call(dc, saved)
	}
}

func (view *dashboardWindow) turnBounds() (x, y, w, h int) {
	width, height := clientSize(view.handle)
	x, y = view.workspace.railWidth(width)+view.px(10), view.px(sketchCaptionHeight)
	return x, y, width - x, height - y
}

func (view *dashboardWindow) beginPaperTurn() {
	t := &view.turn
	if !view.visible || t.layer.handle == 0 {
		return
	}
	if t.active && t.started.IsZero() {
		// A later click can reuse the fully opaque cover while data loads.
		return
	}
	if !view.copyWindowPicture(&t.old, notebookPictureBounds(view.handle)) {
		return
	}
	x, y, w, h := view.turnBounds()
	if !t.layer.presentStill(t.old.dc, x, y, w, h) {
		return
	}
	t.active = true
	t.started = time.Time{}
	t.erasing = time.Time{}
	t.animation.begin(view.handle)
}

func (view *dashboardWindow) finishPaperTurn() {
	t := &view.turn
	t.active = false
	t.started = time.Time{}
	t.erasing = time.Time{}
	t.animation.end()
	t.layer.hide()
	t.pending = nil
	t.covered = false
	t.brush.close()
	t.old.close()
	t.fresh.close()
}

func (view *dashboardWindow) deferPaperNavigation(page workspacePage) bool {
	return view.deferPaperAction(func() { view.workspace.queuePage(page) })
}

func (view *dashboardWindow) deferPaperAction(next func()) bool {
	t := &view.turn
	if !t.active || t.started.IsZero() {
		return false
	}
	t.pending = next
	return true
}

func (view *dashboardWindow) completePaperTurn() {
	t := &view.turn
	next := t.pending
	view.finishPaperTurn()
	if next != nil && !view.workspace.navigationQueued {
		next()
	}
}

func (view *dashboardWindow) readyForPaperTurn() bool {
	switch view.workspace.page {
	case pageOverview:
		return !view.loading || !view.latest.from.IsZero() && view.latest.period == view.period
	case pageReport:
		report := &view.workspace.report
		return !report.loading || !report.data.From.IsZero() && report.renderedSpan == report.picker.span
	default:
		return true
	}
}

func (view *dashboardWindow) stepPaperTurn() {
	t := &view.turn
	if !t.active {
		return
	}
	if pencilMotionOff {
		paintPendingControls(view.handle)
		view.completePaperTurn()
		return
	}
	x, y, w, h := view.turnBounds()
	if t.started.IsZero() {
		if !t.brush.prepare(t.old.dc, w, h, view.scale, pagePigments[view.workspace.page]) {
			view.completePaperTurn()
			return
		}
		t.started = time.Now()
		return
	}
	// Keep the duration of each pencil stroke. Only the trips between
	// strokes are shorter, and the next page loads during the paint pass.
	half := time.Duration(float64(660*time.Millisecond) * t.brush.path.durationScale)
	if elapsed := time.Since(t.started); elapsed < half && !t.covered {
		t.brush.present(&t.layer, t.old, t.fresh, x, y, w, h, view.scale, .5*float64(elapsed)/float64(half))
		return
	}
	if !t.covered {
		t.covered = true
		t.brush.present(&t.layer, t.old, t.fresh, x, y, w, h, view.scale, .5)
	}
	if t.erasing.IsZero() {
		if !view.readyForPaperTurn() {
			return
		}
		// The visible cover already fills the workspace while the new controls
		// finish painting underneath it. Capture the settled page once.
		if !view.copyNotebook(&t.fresh, false) {
			view.completePaperTurn()
			return
		}
		t.erasing = time.Now()
		return
	}
	elapsed := time.Since(t.erasing)
	if elapsed >= half {
		view.completePaperTurn()
		return
	}
	t.brush.present(&t.layer, t.old, t.fresh, x, y, w, h, view.scale, .5+.5*float64(elapsed)/float64(half))
}

type savedDashboard struct {
	snapshot dashboardSnapshot
	savedAt  time.Time
}
