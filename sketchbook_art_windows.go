package main

import (
	"math"
	"unsafe"
)

var paintPaperPolygon = gdi.NewProc("Polygon")

func paperPolygon(dc uintptr, points []pencilPoint, color uintptr) {
	brush, _, _ := createBrush.Call(color)
	null, _, _ := getStockObject.Call(8) // NULL_PEN
	oldBrush, _, _ := selectGDI.Call(dc, brush)
	oldPen, _, _ := selectGDI.Call(dc, null)
	paintPaperPolygon.Call(dc, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)))
	selectGDI.Call(dc, oldPen)
	selectGDI.Call(dc, oldBrush)
	deleteGDI.Call(brush)
}

type sketchPigments struct{ ink, wash uintptr }

var pagePigments = [...]sketchPigments{
	{0x3476a7, 0x629fd0}, // ochre and golden pastel
	{0x936384, 0xa384bc}, // mulberry and lilac
	{0x5260ae, 0x778dd5}, // brick and warm coral
	{0x5b765a, 0x7b9c83}, // moss and celadon
}

// Each illustration is drawn in its own small coordinate system and baked
// into the page's backing sheet. The paths describe marks, not controls.
type marginSketch struct {
	dc         uintptr
	x, y, size float64
}

func (s marginSketch) stroke(ink uintptr, pressure int, points ...[2]float64) {
	if len(points) < 2 {
		return
	}
	for pass := range 2 {
		var line []pencilPoint
		for i, p := range points {
			dx := math.Sin(float64(i*5+pass*3)) * float64(pass+1) * .8
			dy := math.Cos(float64(i*4+pass*5)) * float64(pass+1) * 1.3
			line = append(line, pencilPoint{int32(s.x + s.size*(p[0]+dx)), int32(s.y + s.size*(p[1]+dy))})
		}
		color := pencilMix(colorCanvas, ink, max(10, pressure-pass*24))
		pencilLines(s.dc, line, []uint32{uint32(len(line))}, color, max(1, int(s.size*float64(2-pass))))
	}
}

func (s marginSketch) loop(ink uintptr, pressure int, cx, cy, rx, ry float64) {
	path := make([][2]float64, 0, 27)
	for i := range 27 {
		t := float64(i) * 2.04 * math.Pi / 26
		path = append(path, [2]float64{cx + rx*math.Cos(t), cy + ry*math.Sin(t)})
	}
	s.stroke(ink, pressure, path...)
}

func (s marginSketch) star(ink uintptr, x, y, size float64) {
	s.stroke(ink, 63, [2]float64{x - size, y + 1}, [2]float64{x + size, y - 1})
	s.stroke(ink, 63, [2]float64{x + 1, y - size}, [2]float64{x - 1, y + size})
}

func (s marginSketch) wash(ink uintptr, x, y, w, h float64, density int) {
	for i := range density {
		t := float64(i) / float64(max(1, density-1))
		bend := math.Sin(float64(i) * 2.45)
		thickness := .56 + .42*math.Sin(t*math.Pi)
		floor := y + h*(.42+.55*thickness)
		s.stroke(ink, 24+i%5*5, [2]float64{x + t*w*.71 + bend*4, floor + bend*6}, [2]float64{x + t*w*.78 + 9, y + h*.65}, [2]float64{x + t*w*.82 + 16 + bend*3, y + h*.36}, [2]float64{x + t*w*.79 + 22, y + h*(1-thickness)*.38 + bend*7})
	}
}

func sketchChapter(dc uintptr, x, y, span, scale int, page workspacePage) {
	if span < sketchScale(scale, 115) {
		return
	}
	size := math.Min(float64(span)/235, float64(scale)/96*1.55)
	s := marginSketch{dc: dc, x: float64(x), y: float64(y), size: size}
	p := pagePigments[page]
	switch page {
	case pageOverview:
		s.wash(p.wash, 6, 15, 188, 53, 29)
		s.loop(p.ink, 74, 85, 40, 31, 29)
		s.loop(p.ink, 41, 85, 39, 36, 34)
		s.stroke(p.ink, 86, [2]float64{85, 22}, [2]float64{84, 41}, [2]float64{100, 49})
		for _, a := range [][2]float64{{85, 13}, {85, 66}, {57, 40}, {113, 40}} {
			s.star(p.ink, a[0], a[1], 3)
		}
		s.stroke(p.ink, 61, [2]float64{11, 62}, [2]float64{43, 57}, [2]float64{70, 66}, [2]float64{117, 64}, [2]float64{160, 42}, [2]float64{195, 25}, [2]float64{220, 29})
		s.stroke(p.ink, 74, [2]float64{207, 19}, [2]float64{221, 28}, [2]float64{209, 35})
		s.star(p.ink, 139, 15, 6)
		s.star(p.ink, 183, 49, 5)
	case pageChat:
		s.wash(p.wash, 28, 10, 186, 61, 30)
		s.stroke(p.ink, 79, [2]float64{92, 32}, [2]float64{199, 8}, [2]float64{151, 61}, [2]float64{139, 43}, [2]float64{199, 8}, [2]float64{118, 43}, [2]float64{92, 32})
		s.stroke(p.ink, 69, [2]float64{118, 44}, [2]float64{122, 62}, [2]float64{139, 43})
		s.stroke(p.ink, 52, [2]float64{5, 63}, [2]float64{34, 52}, [2]float64{52, 56}, [2]float64{62, 66}, [2]float64{53, 76}, [2]float64{40, 70}, [2]float64{48, 58}, [2]float64{78, 56}, [2]float64{100, 60})
		s.star(p.ink, 204, 51, 6)
		s.star(p.ink, 71, 16, 6)
	case pageReport:
		s.wash(p.wash, 12, 19, 182, 53, 27)
		s.stroke(p.ink, 67, [2]float64{31, 13}, [2]float64{24, 64}, [2]float64{144, 69})
		for i, h := range []float64{18, 34, 26, 45} {
			x := float64(40 + i*22)
			s.stroke(p.ink, 69, [2]float64{x, 62}, [2]float64{x + 2, 62 - h}, [2]float64{x + 13, 61 - h}, [2]float64{x + 15, 64})
			s.stroke(p.ink, 38, [2]float64{x + 2, 58}, [2]float64{x + 11, 52}, [2]float64{x + 4, 48 - h*.3}, [2]float64{x + 13, 43 - h*.3})
		}
		s.stroke(p.ink, 81, [2]float64{45, 38}, [2]float64{75, 21}, [2]float64{100, 31}, [2]float64{137, 12}, [2]float64{168, 21}, [2]float64{194, 9})
		s.stroke(p.ink, 69, [2]float64{181, 7}, [2]float64{195, 8}, [2]float64{187, 21})
		s.star(p.ink, 185, 54, 7)
	case pageSettings:
		s.wash(p.wash, 12, 16, 198, 61, 32)
		for i := range 2 {
			x, y, r := 69.+float64(i)*54, 45.-float64(i)*14, 26.-float64(i)*6
			var teeth [25][2]float64
			for tooth := range teeth {
				a := float64(tooth) * math.Pi / 12
				radius := r - float64((tooth+1)%4/2)*6
				teeth[tooth] = [2]float64{x + radius*math.Cos(a), y + radius*math.Sin(a)}
			}
			s.stroke(p.ink, 72, teeth[:]...)
			s.loop(p.ink, 63, x, y, r*.42, r*.39)
		}
		s.stroke(p.ink, 70, [2]float64{154, 63}, [2]float64{177, 41}, [2]float64{172, 32}, [2]float64{174, 19}, [2]float64{187, 13}, [2]float64{183, 26}, [2]float64{192, 30}, [2]float64{202, 21}, [2]float64{203, 33}, [2]float64{193, 44}, [2]float64{183, 46}, [2]float64{161, 69}, [2]float64{154, 63})
		s.star(p.ink, 25, 43, 6)
		s.star(p.ink, 215, 63, 5)
	}
}

func sketchMarginWash(dc uintptr, width, height, scale int, page workspacePage) {
	px := func(n int) int { return sketchScale(scale, n) }
	p := pagePigments[page]
	s := marginSketch{dc: dc, x: float64(width - px(238)), y: float64(height - px(92)), size: float64(scale) / 96}
	s.wash(p.wash, 8, 12, 225, 43, 21)
	s.stroke(p.ink, 35, [2]float64{8, 64}, [2]float64{54, 58}, [2]float64{77, 68}, [2]float64{138, 52}, [2]float64{203, 51}, [2]float64{232, 39})
	s.star(p.ink, 202, 18, 6)
}

func sketchHeaderGesture(dc uintptr, left, right, y, scale int, page workspacePage) {
	room := right - left
	if room < sketchScale(scale, 132) {
		return
	}
	s := marginSketch{dc: dc, x: float64(left), y: float64(y), size: math.Min(float64(room)/270, float64(scale)/96*1.3)}
	p := pagePigments[page]
	s.wash(p.wash, 10, 0, 239, 44, 42)
	s.stroke(p.ink, 51, [2]float64{0, 39}, [2]float64{34, 33}, [2]float64{58, 39}, [2]float64{90, 25}, [2]float64{131, 33}, [2]float64{160, 19}, [2]float64{216, 27}, [2]float64{259, 12})
	s.stroke(p.ink, 52, [2]float64{249, 8}, [2]float64{262, 12}, [2]float64{254, 21})
	s.star(p.ink, 89, 8, 5)
	s.star(p.ink, 174, 38, 6)
}

func sketchWorktable(dc uintptr, x, y, span, scale int) {
	if span < sketchScale(scale, 274) {
		return
	}
	s := marginSketch{dc: dc, x: float64(x), y: float64(y), size: math.Min(float64(span)/340, float64(scale)/96*1.95)}
	p := pagePigments[pageSettings]
	s.wash(p.wash, 8, 7, 263, 58, 35)
	for i := range 3 {
		x, y := 22.+float64(i)*42, 9.+float64(i%2)*16
		s.stroke(p.ink, 57, [2]float64{x, y}, [2]float64{x + 42, y - 7}, [2]float64{x + 51, y + 30}, [2]float64{x + 7, y + 39}, [2]float64{x - 2, y - 3})
		s.wash(p.wash, x+4, y-2, 29, 35, 10)
	}
	s.stroke(p.ink, 74, [2]float64{175, 51}, [2]float64{263, 4}, [2]float64{270, 10}, [2]float64{183, 58}, [2]float64{167, 62}, [2]float64{175, 51}, [2]float64{183, 58})
	s.stroke(p.ink, 54, [2]float64{180, 52}, [2]float64{260, 10})
	s.loop(p.ink, 48, 281, 40, 19, 14)
	s.loop(p.ink, 33, 281, 40, 13, 9)
	s.star(p.ink, 312, 18, 7)
	s.star(p.ink, 143, 61, 5)
}
