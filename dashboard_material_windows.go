package main

import (
	"strconv"
	"strings"
)

type overviewGeometry struct {
	x, width, metric, right int
	card, tools, table      int
}

func (view *dashboardWindow) overviewGeometry(width int) overviewGeometry {
	rail := view.workspace.railWidth(width)
	x, inner := view.workspace.centered(width-rail, 1420)
	g := overviewGeometry{x: x + rail, width: inner, right: x + rail + inner, metric: max(view.px(202), min(view.px(360), inner*39/100)), card: 122, tools: 350, table: 394}
	if inner < view.px(625) {
		g.metric = max(view.px(193), inner*41/100)
	}
	if view.industrial {
		g.tools, g.table = 254, 298
	}
	if view.detail.key != "" {
		inset := view.px(28)
		g.x += inset
		g.width -= inset
	}
	return g
}

func (view *dashboardWindow) layoutOverview(width, height int) {
	g := view.overviewGeometry(width)
	px := view.px
	caption := px(sketchCaptionHeight)
	move := func(h uintptr, x, y, w, hgt int) { moveControl(h, x, px(y)+caption, w, px(hgt)) }
	detail, chart := view.detail.key != "", !view.industrial
	for _, h := range []uintptr{view.dailyTab, view.industrialTab, view.search, view.sort} {
		setControlVisible(h, !detail)
	}
	setControlVisible(view.back, detail)
	setControlVisible(view.reportButton, chart && !detail)
	setControlVisible(view.metricNote, chart)
	for _, h := range []uintptr{view.chart.handle, view.chartLabel, view.chartStatus} {
		setControlVisible(h, chart)
	}
	title := "用量总览"
	if detail {
		title = view.detail.name
	}
	writeDisplayText(view.pageTitle, title)
	captionWidth := min(px(176), g.width-px(210))
	if detail {
		captionWidth = g.width - px(125)
	}
	move(view.pageTitle, g.x, 25, captionWidth, 42)
	move(view.dailyTab, g.right-px(205), 29, px(94), 34)
	move(view.industrialTab, g.right-px(105), 29, px(105), 34)
	move(view.back, g.right-px(110), 29, px(110), 34)
	for i, tab := range view.periodTabs {
		setControlVisible(tab, !detail)
		move(tab, g.x+px(64*i+4), 78, px(60), 30)
	}
	move(view.reportButton, g.right-px(108), 76, px(108), 34)
	metricWidth := g.metric - px(33)
	if !chart {
		metricWidth = min(g.width-px(36), px(238))
		move(view.metricLabel, g.x+px(19), g.card+12, metricWidth, 22)
		move(view.total, g.x+px(19), g.card+36, metricWidth, 52)
	} else {
		move(view.metricLabel, g.x+px(19), g.card+26, metricWidth, 22)
		move(view.total, g.x+px(19), g.card+49, metricWidth, 53)
		move(view.metricNote, g.x+px(19), g.card+109, metricWidth, 26)
	}
	statusY := 315
	if !chart {
		statusY = 224
	}
	move(view.status, g.x+px(24), statusY, g.width-px(24), 24)
	chartX := g.x + g.metric + px(31)
	chartWidth := g.right - chartX - px(17)
	if chart {
		move(view.chartLabel, chartX, g.card+17, chartWidth, 22)
		move(view.chart.handle, chartX-px(4), g.card+43, chartWidth+px(8), 112)
		move(view.chartStatus, chartX, g.card+159, chartWidth, 19)
		move(view.clearBucket, g.x+px(19), g.card+137, px(125), 29)
	}
	move(view.listTitle, g.x+px(13), g.tools+9, px(117), 24)
	if detail {
		writeDisplayText(view.listTitle, "记录片段")
	} else {
		writeDisplayText(view.listTitle, "应用排行")
		sw := view.overviewSearchWidth(g)
		searchLeft := g.right - px(152) - sw
		move(view.listTitle, g.x+px(13), g.tools+9, min(px(117), searchLeft-g.x-px(20)), 24)
		move(view.search, g.right-px(124)-sw, g.tools+11, sw-px(42), 20)
		move(view.sort, g.right-px(143), g.tools+2, px(143), 33)
	}
	moveControl(view.list, g.x+px(8), px(g.table+5)+caption, g.width-px(16), height-px(g.table+22)-caption)
	room := g.width - px(37)
	cols := [7]int{room * 28 / 100, room * 20 / 100, room * 13 / 100, room * 13 / 100, room * 13 / 100, room * 13 / 100, 0}
	compact := g.width < px(600)
	if view.rankingPlot {
		cols = [7]int{room * 28 / 100, room * 16 / 100, room * 12 / 100, room * 12 / 100, room * 12 / 100, room * 11 / 100, room * 9 / 100}
	}
	if compact {
		start, duration := room*19/100, room*14/100
		bar := 0
		if view.rankingPlot {
			bar = max(px(34), room*12/100)
		}
		cols = [7]int{max(px(58), room-start-4*duration-bar), start, duration, duration, duration, duration, bar}
	}
	if !view.rankingOther {
		released := cols[5]
		cols[5] = 0
		cols[0] += released / 2
		if view.rankingPlot {
			cols[6] += released - released/2
		} else {
			cols[1] += released - released/2
		}
	}
	if !detail && !view.industrial {
		heading := "应用（点击查看）"
		if compact {
			heading = "应用"
		}
		setListHeading(view.list, 0, heading, false)
	}
	if detail {
		cols = [7]int{room * 22 / 100, room * 22 / 100, room * 19 / 100, room * 37 / 100, 0, 0, 0}
	} else {
		heads := [...]string{"运行时长", "前台使用", "后台时长", "其他时长"}
		if compact {
			heads = [...]string{"运行", "前台", "后台", "其他"}
		}
		for i, heading := range heads {
			setListHeading(view.list, i+2, heading, false)
		}
	}
	for i, n := range cols {
		setMaterialColumnWidth(view.list, i, n)
	}
}

func (view *dashboardWindow) paintMetric(item *workspaceDrawItem) {
	box := item.rect
	sketchControlPaper(item.dc, item.handle, box, colorPaper, view.scale)
	pen := uintptr(colorInk)
	caption := controlText(item.handle)
	parts := strings.Fields(caption)
	fallback := func() {
		font := view.titleFont
		if pencilTextWidth(item.dc, font, caption) > int(box[2]-box[0]) {
			font = view.strong
		}
		materialText(item.dc, font, pen, box, caption, 0)
	}
	if len(parts) == 0 || len(parts)%2 != 0 || view.metricNumber == 0 || view.metricUnit == 0 {
		fallback()
		return
	}
	for i, part := range parts {
		if i%2 == 0 {
			if _, err := strconv.Atoi(part); err != nil {
				fallback()
				return
			}
		}
	}
	number, unit, spacing, shift := view.metricNumber, view.metricUnit, view.px(6), view.px(15)
	size := func() int {
		width := 0
		for i, part := range parts {
			font := [...]uintptr{number, unit}[i%2]
			width += pencilTextWidth(item.dc, font, part) + spacing
		}
		return width
	}
	if size()+view.px(4) > int(box[2]-box[0]) {
		number, unit, spacing, shift = view.metricCompact, view.strong, view.px(4), view.px(9)
		if size() > int(box[2]-box[0]) {
			fallback()
			return
		}
	}
	x := int(box[0])
	for i, part := range parts {
		font, ink, b := number, pen, box
		if i%2 == 1 {
			font, ink = unit, colorMuted
			b[1] += int32(shift)
		}
		w := pencilTextWidth(item.dc, font, part)
		b[0] = int32(x)
		materialText(item.dc, font, ink, b, part, 0)
		x += w + spacing
	}
	lineY := box[3] - int32(view.px(3))
	accent := []pencilPoint{{box[0] + 4, lineY}, {box[0] + int32((x-int(box[0]))/3), lineY - 3}, {box[0] + int32((x-int(box[0]))*2/3), lineY + 1}, {int32(x - 4), lineY - 1}}
	pencilLines(item.dc, accent, []uint32{4}, colorClay, sketchScale(view.scale, 3))
}

func (view *dashboardWindow) paintMetricNote(item *workspaceDrawItem) {
	box := item.rect
	sketchControlPaper(item.dc, item.handle, box, colorPaper, view.scale)
	text := controlText(item.handle)
	if text == "" {
		return
	}
	materialText(item.dc, view.font, colorMuted, box, text, 0)
}

func (view *dashboardWindow) overviewSearchWidth(g overviewGeometry) int {
	return min(view.px(230), g.width-view.px(271))
}

func (view *dashboardWindow) paintOverview(dc uintptr) {
	width, height := clientSize(view.handle)
	view.paintNotebookPaper(dc, width, height)
	view.paintCaption(dc, width)
	if view.workspace.page != pageOverview {
		return
	}
	if view.loading {
		pencilThinking(dc, view.activityRect(), view.scale)
	}
	if focus, _, _ := getFocus.Call(); focus == view.search && view.detail.key == "" {
		g, px := view.overviewGeometry(width), view.px
		sw := view.overviewSearchWidth(g)
		x, y := g.right-px(152)-sw, px(g.tools+sketchCaptionHeight+35)-1
		pencilSegment(dc, pencilPoint{int32(x + 6), int32(y)}, pencilPoint{int32(x + sw - 6), int32(y)}, colorInk, view.scale, 39)
	}
}

func (view *dashboardWindow) paintNotebookPaper(dc uintptr, width, height int) {
	sheet := &view.ground
	overview := view.workspace.page == pageOverview
	if overview {
		sheet = &view.overviewPaper
		if view.overviewPaperIndustrial != view.industrial {
			sheet.close()
			view.overviewPaperIndustrial = view.industrial
		}
	}
	sheet.paint(dc, width, height, func(stock uintptr) {
		sketchPaper(stock, materialRect(0, 0, width, height), colorCanvas, view.scale)
		if overview {
			view.paintOverviewStock(stock, width, height)
		}
	})
}

func (view *dashboardWindow) paintOverviewStock(dc uintptr, width, height int) {
	caption := view.px(sketchCaptionHeight)
	saved, _, _ := saveSketchDC.Call(dc)
	sketchViewport.Call(dc, 0, uintptr(caption), 0)
	defer restoreSketchDC.Call(dc, saved)
	height -= caption
	g, px := view.overviewGeometry(width), view.px
	muralEnd := g.right - px(215)
	muralStart := max(g.x+px(149), muralEnd-px(300))
	sketchChapter(dc, muralStart, px(11), muralEnd-muralStart, view.scale, pageOverview)
	gestureLeft := g.x + px(188)
	sketchHeaderGesture(dc, gestureLeft, muralStart-px(6), px(27), view.scale, pageOverview)
	if view.liveResize.active {
		hero := px(184)
		if view.industrial {
			drawResizeCard(dc, materialRect(g.x, px(g.card), g.width, px(95)), colorPaper, view.scale)
		} else {
			drawResizeCard(dc, materialRect(g.x, px(g.card), g.metric, hero), colorPaper, view.scale)
			drawResizeCard(dc, materialRect(g.x+g.metric+px(19), px(g.card), g.width-g.metric-px(19), hero), colorPlot, view.scale)
		}
		drawResizeCard(dc, materialRect(g.x, px(g.tools-6), g.width, height-px(g.tools+10)), colorLedger, view.scale)
		if view.detail.key == "" {
			sw := view.overviewSearchWidth(g)
			sx := g.right - px(152) - sw
			drawResizeCard(dc, materialRect(sx, px(g.tools+2), sw, px(33)), colorField, view.scale)
			paintPencilGlyph(dc, sx+px(9), px(g.tools+10), px(15), colorMuted, glyphSearch, 0)
		}
		return
	}
	heroHeight := 184
	if view.industrial {
		heroHeight = 95
	}
	if view.industrial {
		sketchPanel(dc, materialRect(g.x, px(g.card), g.width, px(heroHeight)), view.scale)
		if g.width >= px(495) {
			drawWorkshopMarks(dc, g.x+g.width-px(245), px(g.card+9), px(220), view.scale)
		}
		if g.width >= px(795) {
			span := min(px(305), g.width-px(490))
			drawFoldedBands(dc, g.x+g.width/2-span/2, px(g.card+13), span, view.scale)
		}
	} else {
		card := materialRect(g.x, px(g.card), g.metric, px(heroHeight))
		stock := materialRect(g.x+px(4), px(g.card+3), g.metric-px(3), px(heroHeight-3))
		under := materialRect(g.x-px(3), px(g.card+8), g.metric+px(5), px(heroHeight-1))
		sketchTilt(dc, under, -1.25, func() {
			markerSurface(dc, under, view.scale, 3, 0, pencilMix(colorBacking, pagePigments[pageOverview].wash, 27), 0, .55, false)
		})
		sketchTilt(dc, stock, 1.8, func() { markerSurface(dc, stock, view.scale, 5, 4, colorBacking, 0, 0, false) })
		markerSurface(dc, card, view.scale, 6, 8, colorPaper, 0, .95, false)
		tape := materialRect(g.x+px(32), px(g.card-6), px(64), px(13))
		sketchTilt(dc, tape, -3, func() {
			markerSurface(dc, tape, view.scale, 2, 0, pencilMix(colorBacking, colorSage, 24), colorSage, 0, false)
		})
		markerRecess(dc, materialRect(g.x+g.metric+px(19), px(g.card), g.width-g.metric-px(19), px(heroHeight)), view.scale)
	}
	markerSurface(dc, materialRect(g.x, px(g.tools-6), g.width, height-px(g.tools+10)), view.scale, 6, 3, colorLedger, 0, .65, false)
	if view.detail.key == "" {
		sw := view.overviewSearchWidth(g)
		sx := g.right - px(152) - sw
		box := materialRect(sx, px(g.tools+2), sw, px(33))
		markerSurface(dc, box, view.scale, 5, 0, colorField, 0, 1.0, false)
		paintPencilGlyph(dc, sx+px(9), px(g.tools+10), px(15), colorMuted, glyphSearch, 0)
	}
}

func (view *dashboardWindow) activityRect() [4]int32 {
	width, _ := clientSize(view.handle)
	g := view.overviewGeometry(width)
	y := 323
	if view.industrial {
		y = 232
	}
	return materialRect(g.x+view.px(1), view.px(y+sketchCaptionHeight), view.px(22), view.px(15))
}

func (view *dashboardWindow) overviewControlColor(dc, h uintptr) uintptr {
	bg, fg, brush := uintptr(colorCanvas), uintptr(colorInk), view.workspace.canvas
	switch h {
	case view.search:
		bg, brush = colorField, view.workspace.field
	case view.metricLabel, view.metricNote:
		bg, fg, brush = colorPaper, colorMuted, view.workspace.white
	case view.total:
		bg, brush = colorPaper, view.workspace.white
	case view.chartLabel, view.chartStatus:
		bg, brush = colorPlot, view.workspace.plot
	case view.listTitle:
		bg, brush = colorLedger, view.workspace.ledger
	case view.status:
		fg = colorMuted
	}
	setTextColor.Call(dc, fg)
	if view.detail.key != "" && h != view.search {
		bg, brush = colorPaper, view.workspace.white
	}
	setBkColor.Call(dc, bg)
	if h != view.search {
		offset := 0
		if brush == view.workspace.white {
			offset = view.px(sketchCaptionHeight)
		}
		alignPaperBrush(dc, h, view.handle, offset)
	}
	return brush
}

func (view *dashboardWindow) paintOverviewButton(item *workspaceDrawItem) {
	mode, surface := buttonOutlined, uintptr(colorCanvas)
	active := materialButtons[item.handle].check == 1
	switch item.id {
	case dashboardReportID:
		mode = buttonFilled
	case dashboardClearBucketID:
		mode, surface = buttonOutlined, colorPaper
	case dashboardEverydayID, dashboardIndustrialID:
		mode = buttonPill
	case dashboardPeriodID, dashboardPeriodID + 1, dashboardPeriodID + 2, dashboardMonthID:
		mode, surface = buttonPill, colorCanvas
	case dashboardSortID:
		surface = colorLedger
	}
	drawMaterialButton(item, view.strong, view.scale, surface, mode, active)
}
