package main

import "math"

const (
	detailMoss  = 0x537a49
	detailLake  = 0x8e7140
	detailBerry = 0x796288
)

func drawWorkshopMarks(dc uintptr, x, y, width, scale int) {
	s := marginSketch{dc: dc, x: float64(x), y: float64(y), size: math.Min(float64(width)/230, float64(scale)/96)}
	s.wash(0x7ba2ba, 14, 4, 158, 58, 24)
	s.stroke(detailLake, 66, [2]float64{12, 51}, [2]float64{35, 12}, [2]float64{58, 18}, [2]float64{39, 58}, [2]float64{12, 51})
	s.stroke(detailLake, 65, [2]float64{57, 42}, [2]float64{83, 23}, [2]float64{115, 41}, [2]float64{89, 62}, [2]float64{57, 42}, [2]float64{84, 48}, [2]float64{89, 62})
	s.stroke(detailLake, 63, [2]float64{84, 48}, [2]float64{115, 41})
	s.loop(detailBerry, 57, 157, 31, 18, 20)
	s.stroke(detailBerry, 68, [2]float64{178, 13}, [2]float64{198, 8}, [2]float64{201, 21}, [2]float64{184, 47}, [2]float64{213, 42}, [2]float64{228, 28})
	s.star(detailLake, 144, 65, 6)
}

func drawFoldedBands(dc uintptr, x, y, width, scale int) {
	s := marginSketch{dc: dc, x: float64(x), y: float64(y), size: math.Min(float64(width)/248, float64(scale)/96)}
	s.wash(0x8e9bc0, 28, 2, 182, 59, 32)
	s.stroke(detailLake, 70, [2]float64{4, 43}, [2]float64{22, 19}, [2]float64{57, 10}, [2]float64{91, 19}, [2]float64{103, 40}, [2]float64{88, 61}, [2]float64{64, 61}, [2]float64{56, 39}, [2]float64{62, 28}, [2]float64{90, 31}, [2]float64{136, 52}, [2]float64{176, 51}, [2]float64{206, 34}, [2]float64{225, 12})
	s.stroke(detailBerry, 71, [2]float64{106, 15}, [2]float64{123, 5}, [2]float64{150, 7}, [2]float64{154, 25}, [2]float64{141, 35}, [2]float64{127, 27}, [2]float64{137, 17}, [2]float64{164, 18}, [2]float64{189, 8})
	s.star(detailMoss, 211, 51, 8)
	s.star(detailBerry, 39, 43, 5)
}

func drawDetailKnot(dc uintptr, x, y, width, scale int) {
	s := marginSketch{dc: dc, x: float64(x), y: float64(y), size: math.Min(float64(width)/220, float64(scale)/96)}
	s.wash(0xa0a6c4, 7, 4, 178, 46, 23)
	s.stroke(detailBerry, 67, [2]float64{1, 32}, [2]float64{31, 17}, [2]float64{52, 9}, [2]float64{78, 17}, [2]float64{91, 37}, [2]float64{77, 47}, [2]float64{61, 38}, [2]float64{71, 19}, [2]float64{100, 13}, [2]float64{120, 25}, [2]float64{115, 43}, [2]float64{101, 47}, [2]float64{96, 35}, [2]float64{122, 25}, [2]float64{146, 19}, [2]float64{175, 24}, [2]float64{199, 41})
	s.star(detailLake, 193, 12, 6)
	s.star(detailMoss, 145, 46, 5)
}

func drawerLedgerWidth(width, scale int) int {
	if width < sketchScale(scale, 895) {
		return width
	}
	return width - min(width/4, sketchScale(scale, 304))
}

func drawDrawerCollage(dc uintptr, x, y, w, h, scale int) {
	if w <= 0 || h <= 0 {
		return
	}
	px := func(n int) int { return sketchScale(scale, n) }
	back := materialRect(x+px(14), y+px(14), w-px(29), h-px(22))
	sketchTilt(dc, back, -2.0, func() {
		markerSurface(dc, back, scale, 3, 5, 0xb1c5d7, 0, .65, false)
	})
	paper := materialRect(x+px(13), y+px(8), w-px(32), h-px(22))
	markerSurface(dc, paper, scale, 4, 3, 0xe1f0f8, 0, .72, false)
	tape := materialRect(x+px(35), y+px(1), px(64), px(13))
	sketchTilt(dc, tape, 4.5, func() { markerSurface(dc, tape, scale, 0, 1, 0x96b2ca, detailBerry, .52, false) })
	size := math.Min(float64(w-px(39))/207, float64(scale)/96)
	if size <= 0 {
		return
	}
	s := marginSketch{dc: dc, x: float64(x + px(15)), y: float64(y + px(29)), size: size}
	s.wash(0x96b18d, 10, 5, 154, 93, 37)
	s.stroke(detailMoss, 75, [2]float64{18, 105}, [2]float64{52, 97}, [2]float64{76, 82}, [2]float64{106, 48}, [2]float64{148, 13}, [2]float64{187, 2})
	for _, leaf := range [][4]float64{{61, 93, -14, -41}, {87, 69, 34, -1}, {112, 42, -14, -25}, {141, 19, 31, -1}} {
		x, y, dx, dy := leaf[0], leaf[1], leaf[2], leaf[3]
		s.stroke(detailMoss, 71, [2]float64{x, y}, [2]float64{x + dx*.22 - dy*.2, y + dy*.23 + dx*.2}, [2]float64{x + dx, y + dy}, [2]float64{x + dx*.78 + dy*.24, y + dy*.71 - dx*.26}, [2]float64{x, y})
	}
	s.star(detailLake, 46, 30, 8)
	s.star(detailBerry, 163, 81, 11)
	if h < px(220) {
		return
	}
	s.y += size * 126
	s.wash(0xadb8da, 21, 8, 146, 91, 30)
	// A loop of loose film, with perforations and a folded paper corner.
	s.stroke(detailBerry, 76, [2]float64{15, 23}, [2]float64{60, 8}, [2]float64{109, 22}, [2]float64{150, 52}, [2]float64{193, 56}, [2]float64{178, 97}, [2]float64{130, 86}, [2]float64{87, 49}, [2]float64{52, 45}, [2]float64{27, 54}, [2]float64{15, 23})
	for i := range 8 {
		x := 24 + float64(i*19)
		yy := 16 + float64(max(0, i-3)*9)
		s.stroke(detailBerry, 55, [2]float64{x, yy}, [2]float64{x + 6, yy + 1})
		s.stroke(detailBerry, 53, [2]float64{x + 12, yy + 27}, [2]float64{x + 17, yy + 29})
	}
	s.stroke(detailLake, 63, [2]float64{36, 98}, [2]float64{68, 72}, [2]float64{105, 91}, [2]float64{77, 119}, [2]float64{61, 104}, [2]float64{52, 112}, [2]float64{36, 98})
	if h < px(370) {
		return
	}
	s.y += size * 140
	s.wash(0x86adbe, 9, 13, 149, 71, 27)
	s.loop(detailLake, 67, 86, 32, 38, 15)
	s.stroke(detailLake, 75, [2]float64{48, 32}, [2]float64{55, 66}, [2]float64{70, 89}, [2]float64{101, 88}, [2]float64{119, 66}, [2]float64{124, 31})
	s.stroke(detailLake, 67, [2]float64{123, 39}, [2]float64{142, 35}, [2]float64{151, 46}, [2]float64{148, 63}, [2]float64{121, 73})
	s.loop(detailLake, 54, 90, 91, 64, 17)
	s.stroke(detailBerry, 51, [2]float64{73, 7}, [2]float64{67, -6}, [2]float64{80, -20}, [2]float64{80, -31})
	s.stroke(detailBerry, 61, [2]float64{101, 8}, [2]float64{96, -9}, [2]float64{112, -20}, [2]float64{112, -39})
	s.star(detailBerry, 158, 7, 7)
}

func drawDetailLedgerMargin(dc uintptr, area [4]int32, scale int) {
	w, h := int(area[2]-area[0]), int(area[3]-area[1])
	px := func(n int) int { return sketchScale(scale, n) }
	if h < px(90) || w < px(300) {
		return
	}
	top := int(area[1]) + h/3
	s := marginSketch{dc: dc, x: float64(int(area[0]) + w/10), y: float64(top), size: math.Min(float64(w)/490, float64(scale)/96*1.65)}
	s.wash(0x83a9be, 0, 0, 182, 43, 30)
	s.stroke(detailLake, 60, [2]float64{4, 25}, [2]float64{28, 8}, [2]float64{40, 19}, [2]float64{67, 2}, [2]float64{83, 22}, [2]float64{111, 31}, [2]float64{147, 14}, [2]float64{178, 23}, [2]float64{220, 10})
	for i := range 6 {
		s.star(detailBerry, float64(26+i*34), float64((i*7)%29), 4)
	}
	s.x += float64(w / 2)
	s.stroke(detailMoss, 65, [2]float64{0, 22}, [2]float64{79, 2}, [2]float64{162, 25}, [2]float64{92, 48}, [2]float64{0, 22}, [2]float64{92, 48}, [2]float64{95, 26}, [2]float64{79, 2})
	s.stroke(detailLake, 48, [2]float64{21, 37}, [2]float64{45, 54}, [2]float64{56, 48}, [2]float64{78, 57}, [2]float64{121, 47})
	s.star(detailMoss, 169, 1, 7)
}
