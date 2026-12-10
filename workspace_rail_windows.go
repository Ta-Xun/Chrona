package main

import (
	"math"
	"unsafe"
)

func (ui *workspaceUI) railWidth(width int) int {
	if width < ui.px(835) {
		return ui.px(72)
	}
	return ui.px(208)
}

func (ui *workspaceUI) layoutRail(width, height int) {
	rail, top := ui.railWidth(width), ui.px(sketchCaptionHeight)
	px := ui.px
	moveControl(ui.sidebar, 0, top, rail+px(10), height-top)
	moveControl(ui.body, rail, top, width-rail, height-top)
	if !notebookLiveReflow {
		paperWindowPos.Call(ui.sidebar, 0, 0, 0, 0, 0, 0x0013)
	}
	for i, tab := range ui.nav {
		y, h := 115+i*54, 47
		if rail <= px(100) {
			y, h = 82+i*54, 48
		}
		moveControl(tab, px(9), px(y), rail-px(1), px(h))
	}
	for i, tab := range ui.stickers {
		x, y, w, h := px(19+[]int{0, 26, 9}[i]), px(349+i*44), px(126), px(40)
		if rail <= px(100) {
			x, y, w, h = px(8), px(308+i*46), rail-px(14), px(42)
		}
		moveControl(tab, x, y, w, h)
	}
	invalidateRect.Call(ui.sidebar, 0, 0)
}

func (ui *workspaceUI) paintRail(dc uintptr, width, height int) {
	if dc == 0 || width <= ui.px(10) || height <= 0 {
		return
	}
	px := ui.px
	rail := width - px(10)
	wide := rail > px(100)
	ui.railSheet.paint(dc, width, height, func(stock uintptr) {
		sketchPaper(stock, materialRect(0, 0, width, height), colorCanvas, ui.scale)
		sketchPaper(stock, materialRect(0, 0, rail, height), colorRail, ui.scale)
		for d := px(12); d >= 0; d-- {
			line := rail - d
			strength := 19 * (px(12) - d) / max(1, px(12))
			fillWorkspace(stock, materialRect(line, 0, 1, height), pencilMix(colorRail, colorInk, strength))
		}
		for pass := range 3 {
			x := int32(rail - px(2+pass))
			pencilSegment(stock, pencilPoint{x, -4}, pencilPoint{x + int32(pass), int32(height + 4)}, pencilMix(colorRail, colorInk, 41+13*pass), ui.scale, pass)
		}
		for y := px(105); y < height-px(54); y += px(111) {
			pin := materialRect(rail-px(14), y, px(8), px(7))
			sketchLoop(stock, pin, pencilMix(colorRail, colorInk, 42), ui.scale, y/px(111), false)
			pencilSegment(stock, pencilPoint{pin[0] + 1, pin[1] + 2}, pencilPoint{pin[2] - 1, pin[3] - 1}, colorMuted, ui.scale, 2)
		}
		sketchCross(stock, materialRect(rail-px(8), 0, px(8), height), colorInk, ui.scale, 0, 26)
		size, y := px(41), px(19)
		if !wide {
			size, y = px(29), px(22)
		}
		paintGlyph(stock, (rail-size)/2, y, size, colorInk, glyphClock)
		if wide {
			materialText(stock, ui.titleFont, colorInk, materialRect(px(8), px(65), rail-px(16), px(36)), "Chrona", 1)
			drawRailScraps(stock, rail, height, ui.scale)
		}
	})
	caption, active := "本地使用记录", false
	if ui.collectorState != nil {
		caption, active = ui.collectorState()
	}
	x := px(18)
	if !wide {
		x = rail/2 - px(6)
	}
	dot := materialRect(x, height-px(36), px(11), px(11))
	marker := uintptr(colorMuted)
	if active {
		marker = colorSage
	}
	frame := pencilSeed(active)
	sketchCross(dc, dot, marker, ui.scale, frame, 90)
	sketchLoop(dc, dot, marker, ui.scale, frame, false)
	if wide {
		materialText(dc, ui.font, colorMuted, materialRect(px(39), height-px(43), rail-px(48), px(24)), caption, 0)
	}
}

func drawRailScraps(dc uintptr, width, height, scale int) {
	px := func(n int) int { return sketchScale(scale, n) }
	if height < px(610) {
		return
	}
	y := height - px(158)
	top := px(494)
	space := y - top
	if space >= px(75) {
		dots := marginSketch{dc: dc, x: float64(px(25)), y: float64(top), size: float64(scale) / 96}
		for i := range 28 {
			t := float64(i) / 27
			x := 61 + 45*math.Sin(t*5.63)
			yy := t * float64(space) / dots.size
			dots.stroke(detailLake, 31+i%4*5, [2]float64{x, yy}, [2]float64{x + 2 + float64(i%3), yy + 2})
			if i%7 == 2 {
				dots.star(detailBerry, x+15, yy, 6)
			}
			if i%9 == 3 {
				dots.loop(detailMoss, 45, x-11, yy, 7, 4)
			}
		}
	}
	stock := materialRect(px(29), y, px(126), px(86))
	sketchTilt(dc, stock, -10, func() {
		paperPolygon(dc, []pencilPoint{{stock[0], stock[1]}, {stock[2] - int32(px(10)), stock[1] - 2}, {stock[2], stock[1] + int32(px(23))}, {stock[2] - int32(px(4)), stock[3] - int32(px(9))}, {stock[0] + int32(px(11)), stock[3]}, {stock[0] - 2, stock[3] - int32(px(15))}}, 0xc4d5c9)
	})
	s := marginSketch{dc: dc, x: float64(px(18)), y: float64(y - px(17)), size: float64(scale) / 96}
	s.wash(0x7594c8, 11, 7, 128, 63, 22)
	s.stroke(detailBerry, 75, [2]float64{53, 52}, [2]float64{43, 32}, [2]float64{31, 16}, [2]float64{40, 3}, [2]float64{61, 6}, [2]float64{77, 23}, [2]float64{90, 52}, [2]float64{64, 41}, [2]float64{53, 52})
	s.stroke(detailLake, 73, [2]float64{91, 50}, [2]float64{91, 22}, [2]float64{107, 4}, [2]float64{133, 11}, [2]float64{140, 25}, [2]float64{123, 45}, [2]float64{106, 48}, [2]float64{146, 53}, [2]float64{154, 65}, [2]float64{138, 82}, [2]float64{116, 83}, [2]float64{92, 53})
	s.stroke(detailMoss, 79, [2]float64{58, 80}, [2]float64{76, 63}, [2]float64{91, 50}, [2]float64{99, 33})
	s.star(detailLake, 145, 1, 6)
	s.star(detailBerry, 18, 69, 5)
}

func (ui *workspaceUI) paintRailSticker(item *workspaceDrawItem, index int) {
	px := ui.px
	box := item.rect
	var origin pencilPoint
	drawingMapPoints.Call(item.handle, ui.sidebar, uintptr(unsafe.Pointer(&origin)), 1)
	if ui.railSheet.dc != 0 {
		drawingBitBlt.Call(item.dc, 0, 0, uintptr(box[2]), uintptr(box[3]), ui.railSheet.dc, uintptr(origin.x), uintptr(origin.y), 0xcc0020)
	} else {
		sketchControlPaper(item.dc, item.handle, box, colorRail, ui.scale)
	}
	state := materialButtons[item.handle]
	oldTone := [...]uintptr{0x9cc7e5, 0xc9b4dc, 0xb6ccb1}[index]
	ink := [...]uintptr{0x426887, detailBerry, detailMoss}[index]
	active := state.hover || item.state&0x10 != 0
	y := px(4)
	if item.state&1 != 0 {
		y += px(3)
	}
	left, right, bottom := px(7), int(box[2])-px(7), int(box[3])-px(8)+y-px(4)
	if active {
		left -= px(2)
		right += px(2)
		oldTone = pencilMix(oldTone, ink, 14)
	}
	q := func(x, y int) pencilPoint { return pencilPoint{int32(x), int32(y)} }
	pts := [...][]pencilPoint{
		{q(left, y+px(5)), q(right-px(16), y-px(1)), q(right, y+px(8)), q(right-px(3), bottom), q(left+px(2), bottom+px(1))},
		{q(left+px(4), y), q(right-px(2), y+px(3)), q(right-px(8), y+px(14)), q(right, bottom-px(1)), q(left, bottom-px(2))},
		{q(left, y+px(3)), q(right-px(3), y), q(right, bottom-px(5)), q(right-px(9), bottom), q(left+px(3), bottom+px(2))},
	}[index]
	shadow := make([]pencilPoint, len(pts))
	for i, p := range pts {
		shadow[i] = q(int(p.x)+px(2), int(p.y)+px(4))
	}
	paperPolygon(item.dc, shadow, pencilMix(colorRail, colorInk, 26))
	paperPolygon(item.dc, pts, oldTone)
	pts = append(pts, pts[0])
	pencilLines(item.dc, pts, []uint32{uint32(len(pts))}, pencilMix(colorInk, ink, 42), px(1))
	if active {
		pencilBurst(item.dc, materialRect(left, y, right-left, bottom-y), ui.scale, pencilSeed(true))
	}
	wide := right-left >= px(78)
	if wide {
		icon := [...]glyph{glyphClock, glyphOverview, glyphTrend}[index]
		paintPencilGlyph(item.dc, left+px(9), y+px(8), px(15), ink, icon, pencilSeed(active))
	}
	label := box
	label[1], label[3] = int32(y), int32(bottom)
	if wide {
		label[0] = int32(left + px(35))
	}
	align := uintptr(1)
	if wide {
		align = 0
	}
	materialText(item.dc, ui.strong, colorInk, label, controlText(item.handle), align)
}

func (ui *workspaceUI) paintRailButton(item *workspaceDrawItem) {
	px := ui.px
	width, _ := clientSize(ui.sidebar)
	wide := width-px(10) > px(100)
	index := int(item.id) - navOverviewID
	if index < 0 || index >= len(ui.nav) {
		return
	}
	icon := [...]glyph{glyphOverview, glyphChat, glyphReport, glyphSettings}[index]
	active := workspacePage(index) == ui.page
	state := materialButtons[item.handle]
	focused := item.state&0x10 != 0
	frame := pencilSeed(state.hover || focused)
	box := item.rect
	var origin pencilPoint
	drawingMapPoints.Call(item.handle, ui.sidebar, uintptr(unsafe.Pointer(&origin)), 1)
	if ui.railSheet.dc != 0 {
		drawingBitBlt.Call(item.dc, 0, 0, uintptr(box[2]), uintptr(box[3]), ui.railSheet.dc, uintptr(origin.x), uintptr(origin.y), 0x00cc0020)
	} else {
		sketchControlPaper(item.dc, item.handle, box, colorRail, ui.scale)
	}
	pull := 0
	if active {
		pull = 8
	} else if state.hover || focused {
		pull = 5
	}
	pressed := item.state&1 != 0
	push := 0
	if pressed {
		pull += 2
		push = 2
	}
	mark := [4]int32{box[0] + int32(px(4+pull)), box[1] + int32(px(5+push)), box[2] - int32(px(22-pull*2)), box[3] - int32(px(7-push))}
	tone := uintptr(colorPaper)
	line := pencilMix(colorRail, colorInk, 46)
	if active {
		pigment := pagePigments[index]
		markerSurface(item.dc, mark, ui.scale, 3, max(1, 5-push), pencilMix(tone, pigment.wash, 63), pigment.ink, 1.6, false, frame)
		sketchBox(item.dc, mark, pencilMix(colorInk, pigment.ink, 32), ui.scale, frame, 3)
		line = colorInk
	} else {
		depth := 2
		if state.hover || focused {
			depth = 4
		}
		markerSurface(item.dc, mark, ui.scale, 3, depth, pencilMix(tone, colorRail, 31), 0, 0, false)
		y := mark[3] - int32(px(4))
		for x := mark[0] + int32(px(7)); x < mark[2]-int32(px(9)); x += int32(px(11)) {
			pencilSegment(item.dc, pencilPoint{x, y}, pencilPoint{x + int32(px(6)), y}, pencilMix(colorRail, colorMuted, 27), ui.scale, 0)
		}
		if state.hover || focused {
			tag := [4]int32{mark[0] + int32(px(2)), mark[1] + int32(px(3)), mark[0] + int32(px(7)), mark[3] - int32(px(3))}
			markerSurface(item.dc, tag, ui.scale, 2, 0, colorSage, colorSage, 0, false)
		}
	}
	x, y := (int(mark[0]+mark[2])-px(16))/2, int(mark[1])+px(3)
	if wide {
		x = int(mark[0]) + px(12)
		y = int(mark[1]) + (int(mark[3]-mark[1])-px(16))/2
	}
	sketchBox(item.dc, materialRect(x-2, y-2, px(16)+4, px(16)+4), line, ui.scale, frame, 1)
	paintPencilGlyph(item.dc, x, y, px(16), colorInk, icon, frame)
	if wide {
		box[0] = mark[0] + int32(px(43))
		box[1] += int32(px(push))
		materialText(item.dc, ui.strong, colorInk, box, controlText(item.handle), 0)
	} else {
		label := controlText(item.handle)
		switch item.id {
		case navChatID:
			label = "AI"
		case navReportID:
			label = "报告"
		}
		mark[1] += int32(px(18))
		mark[3] += int32(px(1))
		materialText(item.dc, ui.font, colorInk, mark, label, 1)
	}
}

type glyph uint8

const (
	glyphOverview glyph = iota
	glyphChat
	glyphReport
	glyphSettings
	glyphClock
	glyphSearch
	glyphTrend
	glyphSend
	glyphMinimize
	glyphMaximize
	glyphRestore
	glyphClose
)

func paintGlyph(dc uintptr, x, y, size int, color uintptr, kind glyph) {
	paintPencilGlyph(dc, x, y, size, color, kind, 0)
}

func paintPencilGlyph(dc uintptr, x, y, size int, color uintptr, kind glyph, frame int) {
	coord := func(n int) int { return n * size / 18 }
	scale := max(96, min(192, size*96/18))
	part := 0
	line := func(values ...int) {
		part++
		paths := bakedPencil(pencilPathKey{size, 0, scale, part, int(kind) + 10}, frame, func(frame int) (result [3]pencilPath) {
			for pass := range 2 {
				points := make([]pencilPoint, len(values)/2)
				for i := range points {
					noise := pencilNoise(i*29 + pass*79 + frame*61 + values[0]*13)
					points[i] = pencilPoint{int32(coord(values[2*i]) + noise%3 - 1), int32(coord(values[2*i+1]) + (noise>>4)%3 - 1)}
				}
				result[pass] = pencilPath{points, []uint32{uint32(len(points))}}
			}
			return
		})
		sketchOffset.Call(dc, uintptr(x), uintptr(y), 0)
		for pass, path := range paths[:2] {
			strength := 49 + 43*pass
			pencilLines(dc, path.points, path.lengths, pencilMix(colorPaper, color, strength), 1)
		}
		sketchOffset.Call(dc, uintptr(-x), uintptr(-y), 0)
	}
	ring := func(a, b, c, d int) {
		sketchLoop(dc, materialRect(x+coord(a), y+coord(b), coord(c-a), coord(d-b)), color, scale, frame, false)
	}
	switch kind {
	case glyphOverview:
		line(2, 14, 3, 3, 16, 4, 15, 14, 2, 14)
		line(6, 11, 6, 8)
		line(9, 11, 9, 6)
		line(12, 11, 12, 9)
	case glyphChat:
		line(3, 4, 15, 4, 15, 12, 8, 12, 4, 15, 4, 12, 3, 12, 3, 4)
		line(6, 7, 12, 7)
		line(6, 9, 10, 9)
	case glyphReport:
		line(4, 2, 11, 2, 15, 6, 15, 16, 4, 16, 4, 2)
		line(11, 2, 11, 6, 15, 6)
		line(7, 9, 12, 9)
		line(7, 12, 12, 12)
	case glyphSettings:
		line(3, 5, 15, 5)
		line(3, 9, 15, 9)
		line(3, 13, 15, 13)
		line(6, 3, 6, 7)
		line(11, 7, 11, 11)
		line(8, 11, 8, 15)
	case glyphClock:
		ring(1, 1, 17, 17)
		line(9, 4, 9, 9, 13, 11)
	case glyphSearch:
		ring(2, 2, 12, 12)
		line(10, 10, 16, 16)
	case glyphTrend:
		line(3, 12, 7, 8, 10, 10, 15, 4)
		line(11, 4, 15, 4, 15, 8)
	case glyphSend:
		line(9, 15, 9, 3)
		line(4, 8, 9, 3, 14, 8)
	case glyphMinimize:
		line(3, 9, 15, 9)
	case glyphMaximize:
		line(4, 4, 14, 4, 14, 14, 4, 14, 4, 4)
	case glyphRestore:
		line(6, 6, 6, 3, 15, 3, 15, 12, 11, 12)
		line(3, 6, 12, 6, 12, 15, 3, 15, 3, 6)
	case glyphClose:
		line(4, 4, 14, 14)
		line(14, 4, 4, 14)
	}
}
