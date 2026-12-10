package main

import (
	"math"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

type detailDrawer struct {
	host                           uintptr
	root                           *dashboardWindow
	pane                           dashboardWindow
	base, slide, frame, dye, stock paperSheet
	layer                          paperLayer
	open, closing                  bool
	exitFrom                       float64
	started                        time.Time
	animation                      paperAnimation
}

func (view *dashboardWindow) newDrawer() (*detailDrawer, error) {
	d := &detailDrawer{root: view}
	if err := d.layer.init(view, "-DrawerMotion"); err != nil {
		return nil, err
	}
	create := func(suffix string, parent, style uintptr, proc func(hwnd, msg, wp, lp uintptr) uintptr) (uintptr, error) {
		name, _ := syscall.UTF16PtrFromString(view.className + suffix)
		cursor, _, _ := loadCursor.Call(0, 32512)
		c := windowClass{instance: view.instance, cursor: cursor, name: uintptr(unsafe.Pointer(name)), procedure: syscall.NewCallback(proc)}
		atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&c)))
		runtime.KeepAlive(name)
		if atom == 0 {
			return 0, err
		}
		h, _, err := createWindow.Call(0, atom, 0, style, 0, 0, 0, 0, parent, 0, view.instance, 0)
		if h == 0 {
			return 0, err
		}
		return h, nil
	}
	var err error
	d.host, err = create("-DrawerMask", view.handle, 0x46000000, d.hostProc)
	if err != nil {
		return nil, err
	}
	p := &d.pane
	p.handle, err = create("-Drawer", d.host, 0x46000000, d.paneProc)
	if err != nil {
		destroyWindow.Call(d.host)
		return nil, err
	}
	p.scale, p.font, p.strong, p.titleFont = view.scale, view.font, view.strong, view.titleFont
	p.metricNumber, p.metricUnit, p.metricCompact, p.workspace = view.metricNumber, view.metricUnit, view.metricCompact, view.workspace
	mk := func(class, label string, style, id uintptr) uintptr {
		handle := dashboardControl(p.handle, view.instance, class, label, style, id)
		sendMessage.Call(handle, wmSetFont, p.font, 0)
		return handle
	}
	p.pageTitle = mk("Static", "", 0x4000, 0)
	sendMessage.Call(p.pageTitle, wmSetFont, p.titleFont, 0)
	p.back = mk("Button", "返回总览", wsTabStop, dashboardBackID)
	p.total = mk("Static", "", 0x0d, dashboardMetricID)
	p.metricLabel = mk("Static", "", 0x4000, 0)
	p.metricNote = mk("Static", "", 0x4000, 0)
	p.chartLabel = mk("Static", "", 0x4000, 0)
	p.chartStatus = mk("Static", "", 0x4000, 0)
	p.status = mk("Static", "", 0x4000, 0)
	p.listTitle = mk("Static", "记录片段", 0x4000, 0)
	p.list = mk("SysListView32", "", 0x10009|0x8000, 0)
	p.chart, err = createHistoryChart(p.handle, view.instance, view.className+"-Detail", view.scale, func(index int) { p.pickBucket(index) })
	if err != nil {
		destroyWindow.Call(d.host)
		return nil, err
	}
	p.chart.font = p.font
	for i, label := range []string{"开始", "结束", "时长", "状态"} {
		setListHeading(p.list, i, label, true)
	}
	sendMessage.Call(p.list, lvmSetExStyle, 0, 0x14020)
	p.listStyle = styleMaterialList(p.list, p.font, p.strong, p.scale)
	materialTables[p.list].order = []int{0, 1, 2, 3}
	materialTables[p.list].drawMargin = drawDetailLedgerMargin
	return d, nil
}

func (d *detailDrawer) bounds() (int, int, int, int, int) {
	x, y, w, h := d.root.turnBounds()
	drawerWidth := (w*86 + 50) / 100
	return x, y, w, h, drawerWidth
}

func (d *detailDrawer) layout() {
	x, y, w, h, width := d.bounds()
	if !d.started.IsZero() {
		return
	}
	p := &d.pane
	px := p.px
	paperWindowPos.Call(d.host, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0x0010)
	moveControl(p.handle, w-width, 0, width, h)
	gap := px(18)
	leftWidth := max(px(156), width*33/100)
	plotX := leftWidth + gap*2
	plotW := width - plotX - gap
	moveControl(p.pageTitle, gap, px(25), width-gap*2-px(108), px(43))
	moveControl(p.back, width-gap-px(100), px(29), px(100), px(36))
	moveControl(p.metricLabel, gap+px(9), px(111), leftWidth-px(17), px(23))
	moveControl(p.total, gap+px(9), px(139), leftWidth-px(18), px(56))
	moveControl(p.metricNote, gap+px(9), px(201), leftWidth-px(18), px(24))
	moveControl(p.chartLabel, plotX+px(11), px(105), plotW-px(19), px(25))
	moveControl(p.chart.handle, plotX+px(7), px(139), plotW-px(14), px(107))
	moveControl(p.chartStatus, plotX+px(11), px(252), plotW-px(19), px(22))
	moveControl(p.status, gap, px(287), width-gap*2, px(24))
	ledger := drawerLedgerWidth(width, p.scale)
	moveControl(p.listTitle, gap+px(7), px(328), ledger-gap*2-px(14), px(28))
	moveControl(p.list, gap+px(6), px(364), ledger-gap*2-px(12), h-px(386))
	room := ledger - gap*2 - px(32)
	for i, ratio := range []int{23, 23, 22, 32} {
		setMaterialColumnWidth(p.list, i, room*ratio/100)
	}
}

func (d *detailDrawer) show(detail dashboardDetail) {
	d.root.finishPaperTurn()
	d.stop()
	p := &d.pane
	p.detail, p.detailBucket, p.loading = detail, 6, true
	p.latest = dashboardSnapshot{}
	writeDisplayText(p.pageTitle, detail.name)
	d.root.copyNotebook(&d.base, false)
	d.open = true
	d.layout()
	if cached, ok := d.root.dashboardCache[dashboardKey{d.root.period, detail}]; ok && time.Since(cached.savedAt) < 4*time.Minute {
		d.deliver(cached.snapshot)
	}
}

func (d *detailDrawer) deliver(snapshot dashboardSnapshot) {
	if !d.open || d.closing {
		return
	}
	p := &d.pane
	initial := p.loading
	p.loading = false
	p.latest = snapshot
	p.renderAppDetail()
	if initial {
		d.layout()
		animate := !pencilMotionOff
		if animate {
			d.capture()
			animate = d.present(0)
			if animate {
				commitPaperCover()
			}
		}
		showWindow.Call(d.host, 4)
		showWindow.Call(p.handle, 4)
		paintPendingControls(d.host)
		if animate {
			d.started = time.Now()
			d.animation.begin(d.host)
		}
	}
}

func (d *detailDrawer) capture() {
	width, height := clientSize(d.pane.handle)
	dc, _, _ := getControlDC.Call(d.host)
	defer releaseControlDC.Call(d.host, dc)
	if !d.slide.size(dc, width, height) {
		return
	}
	d.paintPane(d.slide.dc)
	printChildControls(d.pane.handle, d.slide.dc)
}

func (d *detailDrawer) closeAnimated() {
	if !d.open || d.closing {
		return
	}
	if pencilMotionOff || d.pane.loading {
		d.stop()
		d.root.requestNext()
		return
	}
	// Keep the existing front frame when the user closes mid-slide.
	if d.started.IsZero() {
		d.capture()
		if !d.present(1) {
			d.stop()
			d.root.requestNext()
			return
		}
	} else {
		progress := bookmarkTravel(float64(time.Since(d.started)) / float64(bookmarkArrival))
		d.present(progress)
		d.exitFrom = progress
	}
	commitPaperCover()
	d.closing = true
	d.started = time.Now()
	showWindow.Call(d.host, showHidden)
	paintPendingControls(d.root.handle)
	commitPaperCover()
	d.started = time.Now()
	d.animation.begin(d.host)
}

func (d *detailDrawer) stop() {
	d.open, d.closing = false, false
	d.started = time.Time{}
	d.animation.end()
	showWindow.Call(d.host, showHidden)
	showWindow.Call(d.pane.handle, showHidden)
	d.layer.hide()
	d.exitFrom = 1
	d.base.close()
	d.slide.close()
	d.frame.close()
	d.dye.close()
	d.pane.listStyle.discardBuffer()
	if !d.root.visible {
		d.stock.close()
	}
}

func (d *detailDrawer) resized() {
	d.stock.close()
	if d.closing {
		d.stop()
		d.root.requestNext()
		return
	}
	d.started = time.Time{}
	d.animation.end()
	d.layer.hide()
	d.root.copyNotebook(&d.base, false)
	d.layout()
	if !d.pane.loading {
		showWindow.Call(d.pane.handle, 4)
	}
	invalidateRect.Call(d.host, 0, 0)
}

func (d *detailDrawer) hostProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x14:
		return 1
	case 0x0f:
		var paint materialPaint
		dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		d.paintMask(dc)
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		return 0
	case 0x318:
		d.paintMask(wp)
		return 0
	case 0x201:
		_, _, w, _, dw := d.bounds()
		if int(int16(lp)) < w-dw {
			d.closeAnimated()
		}
		return 0
	case wmPaperFrame:
		if !d.animation.consume(wp) {
			return 0
		}
		duration := bookmarkArrival
		elapsed := time.Since(d.started)
		if pencilMotionOff || elapsed >= duration {
			if d.closing {
				d.stop()
				d.root.requestNext()
			} else {
				d.started = time.Time{}
				d.animation.end()
				d.layer.hide()
				d.slide.close()
				d.frame.close()
			}
			return 0
		}
		progress := bookmarkTravel(float64(elapsed) / float64(duration))
		if d.closing {
			t := float64(elapsed) / float64(duration)
			progress = d.exitFrom * (1 - t*t*(3-2*t))
		}
		if !d.present(progress) {
			d.layer.hide()
		}
		return 0
	case 0x0082:
		d.animation.end()
	}
	result, _, _ := defaultWindowProc.Call(hwnd, msg, wp, lp)
	return result
}

const bookmarkArrival = 245 * time.Millisecond

func bookmarkTravel(t float64) float64 {
	t = max(0, min(1, t))
	swing := math.Sin(t * math.Pi)
	return easePaper(t) + .035*swing*swing
}

func (d *detailDrawer) paintMask(dc uintptr) {
	if dc == 0 || !d.open {
		return
	}
	_, _, w, h, _ := d.bounds()
	if d.compose(dc, 1, false) {
		drawingBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), d.frame.dc, 0, 0, 0xcc0020)
	}
}

func (d *detailDrawer) present(progress float64) bool {
	x, y, w, h, _ := d.bounds()
	dc, _, _ := getControlDC.Call(d.host)
	defer releaseControlDC.Call(d.host, dc)
	return d.compose(dc, progress, true) && d.layer.present(d.frame.dc, 0, 0, x, y, w, h, 255)
}

func (d *detailDrawer) compose(dc uintptr, progress float64, includeDrawer bool) bool {
	x, y, w, h, width := d.bounds()
	if !d.frame.size(dc, w, h) {
		return false
	}
	layer := d.frame.dc
	if d.base.dc != 0 {
		drawingBitBlt.Call(layer, 0, 0, uintptr(w), uintptr(h), d.base.dc, uintptr(x), uintptr(y), 0xcc0020)
	} else {
		sketchPaper(layer, materialRect(0, 0, w, h), colorCanvas, d.root.scale)
	}
	if d.dye.size(dc, 1, 1) {
		fillWorkspace(d.dye.dc, materialRect(0, 0, 1, 1), 0x161c23)
		paperGlaze.Call(layer, 0, 0, uintptr(w), uintptr(h), d.dye.dc, 0, 0, 1, 1, uintptr(65*min(1, progress))<<16)
	}
	px := d.root.px
	left := max(w-width-px(12), w-int(float64(width)*progress))
	arc := math.Sin(math.Pi * min(1, progress))
	lean, lift := int(float64(px(36))*arc), -int(float64(px(21))*arc)
	if progress > 1 {
		lift = -int(float64(px(7)) * min(1, (progress-1)*200))
	}
	if left < w {
		bookmarkEdge(layer, left, lift, lean, h, px)
	}
	if includeDrawer && left < w && d.slide.dc != 0 {
		if lean == 0 {
			drawBookmarkStrip(layer, d.slide.dc, left, lift, 0, w, width, h)
		} else {
			// Move strips of the prepared page by small amounts. The live pane
			// stays at its final geometry underneath the compositor layer.
			chunk := max(1, h/18)
			for y := 0; y < h; y += chunk {
				n := min(chunk, h-y)
				x := left + lean*(h-2*y-n)/max(1, h)
				drawBookmarkStrip(layer, d.slide.dc, x, y+lift, y, w, width, n)
			}
		}
	}
	return true
}

func drawBookmarkStrip(dst, src uintptr, x, y, sourceY, canvasW, sourceW, height int) {
	width := min(sourceW, canvasW-x)
	if width > 0 {
		drawingBitBlt.Call(dst, uintptr(x), uintptr(y), uintptr(width), uintptr(height), src, 0, uintptr(sourceY), 0xcc0020)
	}
}

func bookmarkEdge(dc uintptr, left, top, lean, height int, px func(int) int) {
	p := func(x, y int) pencilPoint { return pencilPoint{int32(x), int32(y)} }
	x1, x2 := left+lean, left-lean
	shadow := []pencilPoint{p(x1-px(18), top+px(19)), p(x1+px(7), top), p(x2+px(6), top+height), p(x2-px(12), top+height-px(5))}
	paperPolygon(dc, shadow, pencilMix(colorCanvas, colorInk, 28))
	stock := []pencilPoint{p(x1-px(8), top+px(9)), p(x1+px(9), top), p(x2+px(9), top+height), p(x2-px(6), top+height-px(6))}
	paperPolygon(dc, stock, pencilMix(colorBacking, pagePigments[pageReport].wash, 34))
	y := px(145)
	x := left + lean*(height-2*y)/max(1, height)
	y += top
	tab := []pencilPoint{p(x+px(9), y-px(8)), p(x-px(34), y), p(x-px(32), y+px(22)), p(x-px(21), y+px(18)), p(x-px(20), y+px(34)), p(x+px(11), y+px(29))}
	paperPolygon(dc, tab, 0x7294c2)
	pencilLines(dc, tab, []uint32{uint32(len(tab))}, pencilMix(colorInk, colorClay, 44), 1)
	for i := range 6 {
		s := x - px(28-i*4)
		line := []pencilPoint{p(s, y+px(13+i%2)), p(s+px(6), y+px(7)), p(s+px(9), y+px(4+i%3))}
		pencilLines(dc, line, []uint32{3}, pencilMix(0x7294c2, colorInk, 33), 1)
	}
}

func (d *detailDrawer) paneProc(hwnd, msg, wp, lp uintptr) uintptr {
	p := &d.pane
	switch msg {
	case 0x14:
		return 1
	case 0x0f:
		var paint materialPaint
		dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		d.paintPane(dc)
		endPaint.Call(hwnd, uintptr(unsafe.Pointer(&paint)))
		return 0
	case 0x318:
		d.paintPane(wp)
		return 0
	case 0x2b:
		var item workspaceDrawItem
		copyMemory.Call(uintptr(unsafe.Pointer(&item)), lp, unsafe.Sizeof(item))
		if queueDirectButtonPaint(item) {
			return 1
		}
		if item.id == dashboardMetricID {
			p.paintMetric(&item)
		} else {
			drawMaterialButton(&item, p.strong, p.scale, colorPaper, buttonOutlined, false)
		}
		return 1
	case 0x4e:
		if result, ok := materialListDraw(lp, p.list); ok {
			return result
		}
	case 0x138:
		setTextColor.Call(wp, colorInk)
		if lp != 0 && (lp == p.chartLabel || lp == p.chartStatus) {
			setBkColor.Call(wp, colorPlot)
			return p.workspace.plot
		}
		if lp != 0 && lp == p.listTitle {
			setBkColor.Call(wp, colorLedger)
			return p.workspace.ledger
		}
		setBkColor.Call(wp, colorPaper)
		return p.workspace.white
	case 0x111:
		if uint16(wp) == dashboardBackID {
			d.closeAnimated()
			return 0
		}
	}
	result, _, _ := defaultWindowProc.Call(hwnd, msg, wp, lp)
	return result
}

func (d *detailDrawer) paintPane(dc uintptr) {
	w, h := clientSize(d.pane.handle)
	d.stock.paint(dc, w, h, d.paintPaneStock)
}

func (d *detailDrawer) paintPaneStock(dc uintptr) {
	p := &d.pane
	px := p.px
	w, h := clientSize(p.handle)
	fillWorkspace(dc, materialRect(0, 0, w, h), colorPaper)
	leftWidth := max(px(156), w*33/100)
	plotX := leftWidth + px(36)
	markerRecess(dc, materialRect(plotX, px(96), w-plotX-px(18), px(181)), p.scale)
	ledger := drawerLedgerWidth(w, p.scale)
	markerSurface(dc, materialRect(px(18), px(320), ledger-px(36), h-px(340)), p.scale, 5, 2, colorLedger, 0, .65, false)
	if ledger < w && h >= px(471) {
		drawDrawerCollage(dc, ledger-px(5), px(321), w-ledger, h-px(338), p.scale)
	}
	fold := materialRect(px(33), px(8), px(93), px(15))
	sketchTilt(dc, fold, -6.1, func() {
		markerSurface(dc, fold, p.scale, 0, 2, pencilMix(colorBacking, colorClay, 43), colorClay, .8, false)
	})
	if w >= px(590) {
		s := marginSketch{dc: dc, x: float64(w - px(237)), y: float64(px(12)), size: float64(p.scale) / 96}
		s.stroke(pagePigments[pageReport].ink, 57, [2]float64{8, 31}, [2]float64{36, 14}, [2]float64{49, 19}, [2]float64{52, 28}, [2]float64{40, 32}, [2]float64{34, 24}, [2]float64{63, 7}, [2]float64{95, 16})
		s.star(pagePigments[pageReport].ink, 102, 28, 5)
	}
	if plotX >= px(265) {
		drawDetailKnot(dc, px(26), px(236), min(plotX-px(48), px(200)), p.scale)
	}
}
