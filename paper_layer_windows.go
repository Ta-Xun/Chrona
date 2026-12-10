package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	updatePaperLayer   = user.NewProc("UpdateLayeredWindow")
	setPaperOpacity    = user.NewProc("SetLayeredWindowAttributes")
	redrawPaperWindow  = user.NewProc("RedrawWindow")
	updatePaperWindow  = user.NewProc("UpdateWindow")
	flushPaperDrawing  = gdi.NewProc("GdiFlush")
	paperDWM           = syscall.NewLazyDLL("dwmapi.dll")
	flushPaperDesktop  = paperDWM.NewProc("DwmFlush")
	paperPolygonRegion = gdi.NewProc("CreatePolygonRgn")
)

type paperLayer struct {
	handle, owner uintptr
	visible       bool
}

var paperLayerImages = make(map[uintptr]paperLayerImage)

type paperLayerImage struct {
	source uintptr
	x, y   int
}

func (layer *paperLayer) init(view *dashboardWindow, suffix string) error {
	return layer.initWindow(view, suffix, true)
}

func (layer *paperLayer) initWindow(view *dashboardWindow, suffix string, owned bool) error {
	name, _ := syscall.UTF16PtrFromString(view.className + suffix)
	class := windowClass{instance: view.instance, name: uintptr(unsafe.Pointer(name)), procedure: paperLayerCallback}
	atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&class)))
	runtime.KeepAlive(name)
	if atom == 0 {
		return err
	}
	const noActivateLayer = 0x080800a0 // NOACTIVATE | LAYERED | TOOLWINDOW | TRANSPARENT
	layer.owner = view.handle
	style, owner := uintptr(noActivateLayer), view.handle
	if !owned {
		style |= 0x8 // TOPMOST. This window must remain visible while its source is cloaked.
		owner = 0
	}
	layer.handle, _, err = createWindow.Call(style, atom, 0, 0x80000000, 0, 0, 0, 0, owner, 0, view.instance, 0)
	if layer.handle == 0 {
		return err
	}
	return nil
}

var paperLayerCallback = syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x0014:
		return 1
	case 0x000f:
		var paint materialPaint
		dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		if image, ok := paperLayerImages[hwnd]; ok {
			w, h := clientSize(hwnd)
			drawingBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), image.source, uintptr(image.x), uintptr(image.y), 0xcc0020)
		}
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		return 0
	case 0x0082:
		delete(paperLayerImages, hwnd)
	case 0x84: // HTTRANSPARENT
		return ^uintptr(0)
	case 0x21: // MA_NOACTIVATE
		return 3
	}
	result, _, _ := defaultWindowProc.Call(hwnd, msg, wp, lp)
	return result
})

func (layer *paperLayer) presentStill(source uintptr, x, y, width, height int) bool {
	if source == 0 || width <= 0 || height <= 0 {
		return false
	}
	paperLayerImages[layer.handle] = paperLayerImage{source, x, y}
	if !layer.fade(255) {
		return false
	}
	origin := pencilPoint{int32(x), int32(y)}
	drawingMapPoints.Call(layer.owner, 0, uintptr(unsafe.Pointer(&origin)), 1)
	paperWindowPos.Call(layer.handle, 0, uintptr(origin.x), uintptr(origin.y), uintptr(width), uintptr(height), 0x0050)
	invalidateRect.Call(layer.handle, 0, 0)
	paintPendingControls(layer.handle)
	layer.visible = true
	return true
}

func (layer *paperLayer) fade(opacity uint8) bool {
	ok, _, _ := setPaperOpacity.Call(layer.handle, 0, uintptr(opacity), 2) // LWA_ALPHA
	return ok != 0
}

func (layer *paperLayer) present(source uintptr, sourceX, sourceY, x, y, width, height int, opacity uint8) bool {
	origin := pencilPoint{int32(x), int32(y)}
	drawingMapPoints.Call(layer.owner, 0, uintptr(unsafe.Pointer(&origin)), 1)
	return layer.presentScreen(source, sourceX, sourceY, origin, width, height, opacity)
}

func (layer *paperLayer) presentScreen(source uintptr, sourceX, sourceY int, origin pencilPoint, width, height int, opacity uint8) bool {
	if source == 0 || width <= 0 || height <= 0 {
		return false
	}
	size := pencilPoint{int32(width), int32(height)}
	from := pencilPoint{int32(sourceX), int32(sourceY)}
	blend := uint32(opacity) << 16
	ok, _, _ := updatePaperLayer.Call(layer.handle, 0, uintptr(unsafe.Pointer(&origin)), uintptr(unsafe.Pointer(&size)),
		source, uintptr(unsafe.Pointer(&from)), 0, uintptr(unsafe.Pointer(&blend)), 2) // ULW_ALPHA
	if ok == 0 {
		return false
	}
	if !layer.visible {
		showWindow.Call(layer.handle, 4) // SW_SHOWNOACTIVATE
		layer.visible = true
	}
	return true
}

func (layer *paperLayer) repaint(dc uintptr) {
	paperLayerImages[layer.handle] = paperLayerImage{source: dc}
	invalidateRect.Call(layer.handle, 0, 0)
	updatePaperWindow.Call(layer.handle)
}

func (layer *paperLayer) hide() {
	if layer.visible {
		showWindow.Call(layer.handle, showHidden)
		layer.visible = false
	}
	delete(paperLayerImages, layer.handle)
}

func paintPendingControls(hwnd uintptr) {
	redrawPaperWindow.Call(hwnd, 0, 0, 0x180) // RDW_UPDATENOW | RDW_ALLCHILDREN
	flushPaperDrawing.Call()
}

func commitPaperCover() {
	if flushPaperDesktop.Find() == nil {
		flushPaperDesktop.Call()
	}
}
