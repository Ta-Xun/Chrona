package main

import "unsafe"

type paperSheet struct {
	dc, bitmap, previous uintptr
	width, height        int
}

func (sheet *paperSheet) size(source uintptr, width, height int) bool {
	if width <= 0 || height <= 0 || source == 0 {
		return false
	}
	if sheet.dc != 0 && sheet.width == width && sheet.height == height {
		return true
	}
	sheet.close()
	dc, _, _ := sketchMemoryDC.Call(source)
	bitmap, _, _ := sketchBitmap.Call(source, uintptr(width), uintptr(height))
	if dc == 0 || bitmap == 0 {
		if dc != 0 {
			sketchDeleteDC.Call(dc)
		}
		if bitmap != 0 {
			deleteGDI.Call(bitmap)
		}
		return false
	}
	previous, _, _ := selectGDI.Call(dc, bitmap)
	*sheet = paperSheet{dc, bitmap, previous, width, height}
	return true
}

func (sheet *paperSheet) close() {
	if sheet.dc != 0 {
		selectGDI.Call(sheet.dc, sheet.previous)
		deleteGDI.Call(sheet.bitmap)
		sketchDeleteDC.Call(sheet.dc)
		*sheet = paperSheet{}
	}
}

func (sheet *paperSheet) paint(dc uintptr, width, height int, draw func(uintptr)) {
	sheet.paintChanges(dc, width, height, false, draw)
}

func (sheet *paperSheet) paintChanges(dc uintptr, width, height int, changed bool, draw func(uintptr)) {
	rebuild := changed || sheet.width != width || sheet.height != height || sheet.dc == 0
	if !sheet.size(dc, width, height) {
		draw(dc)
		return
	}
	if rebuild {
		draw(sheet.dc)
	}
	drawingBitBlt.Call(dc, 0, 0, uintptr(width), uintptr(height), sheet.dc, 0, 0, 0x00cc0020)
}

var paperPatterns = make(map[[2]uintptr]uintptr)

func sketchCachedPaper(dc uintptr, r [4]int32, tone uintptr, scale int) {
	key := [2]uintptr{tone, uintptr(scale)}
	brush := paperPatterns[key]
	if brush == 0 {
		brush = newPaperPattern(dc, scale, tone)
		if brush == 0 {
			fillWorkspace(dc, r, tone)
			return
		}
		paperPatterns[key] = brush
	}
	fillRect.Call(dc, uintptr(unsafe.Pointer(&r)), brush)
}

func closePencilCaches() {
	materialButtonPaper.close()
	for _, pattern := range paperPatterns {
		deleteGDI.Call(pattern)
	}
	clear(paperPatterns)
	for _, pen := range pencilPens {
		deleteGDI.Call(pen)
	}
	clear(pencilPens)
	clear(pencilPaths)
}
