package main

import (
	"math"
	"unsafe"
)

var paperClipRegion = gdi.NewProc("SelectClipRgn")

const diagonalPasses = 7

type paintedPage struct {
	paint, frame paperSheet
	pigment      sketchPigments
	path         diagonalBrush
}

func brushJitter(seed uint32) int {
	seed = (seed ^ (seed >> 16)) * 0x7feb352d
	seed = (seed ^ (seed >> 15)) * 0x846ca68b
	return int((seed ^ (seed >> 16)) & 255)
}

func (p *paintedPage) prepare(dc uintptr, w, h, scale int, pigment sketchPigments) bool {
	if !p.paint.size(dc, w, h) || !p.frame.size(dc, w, h) {
		return false
	}
	p.pigment = pigment
	p.path = newDiagonalBrush(w, h)
	ink := p.paint.dc
	px := func(n int) int { return sketchScale(scale, n) }
	ground := pencilMix(colorPaper, pigment.wash, 62)
	fillWorkspace(ink, materialRect(0, 0, w, h), ground)
	path := &p.path
	// Align the pencil grain with the crosswise passes, including at the corners.
	for i, u := 0, -px(20); u < int(path.length)+px(20); i, u = i+1, u+px(9) {
		seed := brushJitter(uint32(i + 231))
		var points [23]pencilPoint
		for j := range points {
			f := float64(j) / float64(len(points)-1)
			grain := (brushJitter(uint32(i*39+j*7))%31 - 15) * scale / 96
			bend := float64(px(14)) * math.Sin(f*6.7+float64(i)*.19)
			points[j] = path.point(float64(u+grain)+bend, (2*f-1)*(path.extent+float64(px(55))))
		}
		tone := pencilMix(ground, pigment.ink, 24+seed%55)
		if i%4 == 1 {
			tone = pencilMix(ground, colorPaper, 48+seed%32)
		}
		pencilLines(ink, points[:], []uint32{23}, tone, px(3+seed%14))
	}
	for i := range max(75, (w+h)/px(5)) {
		seed := uint32(i*97 + 1)
		x, y := brushJitter(seed)*w/255, brushJitter(seed+33)*h/255
		length := float64(px(12 + brushJitter(seed+2)%65))
		dx, dy := int(length*path.dx), int(length*path.dy)
		line := []pencilPoint{{int32(x), int32(y)}, {int32(x + dx/2), int32(y + dy/2 + px(i%7))}, {int32(x + dx), int32(y + dy)}}
		tone := pencilMix(ground, pigment.ink, 51)
		if i%3 == 0 {
			tone = pencilMix(ground, colorPaper, 72)
		}
		pencilLines(ink, line, []uint32{3}, tone, px(1+i%3))
	}
	return true
}

func (p *paintedPage) present(layer *paperLayer, old, next paperSheet, x, y, w, h, scale int, progress float64) {
	erase := progress >= .5
	sweep := min(1, progress*2)
	scene := old
	if erase {
		if next.dc != 0 {
			scene = next
		}
		sweep = 2 - 2*progress
	}
	// Follow one path in both directions, with an opaque frame between scenes.
	stroke := p.path.strokeAt(sweep)
	dc := p.frame.dc
	drawingBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), scene.dc, uintptr(x), uintptr(y), 0xcc0020)
	p.path.paintEdge(dc, p.paint.dc, w, h, scale, sweep, stroke)
	drawPageTool(dc, scale, p.pigment, sweep, stroke, erase)
	layer.repaint(dc)
}

type brushStroke struct {
	lane          int
	fraction      float64
	x, y, heading float64
}

type diagonalLane struct {
	u, from, to, heading float64
	start, sweep, turn   float64
}

type diagonalBrush struct {
	width, height, length, extent, dx, dy float64
	durationScale                         float64
	lanes                                 [diagonalPasses]diagonalLane
}

func newDiagonalBrush(width, height int) diagonalBrush {
	w, h := float64(width), float64(height)
	length := math.Hypot(w, h)
	p := diagonalBrush{width: w, height: h, length: length, extent: w * h / length, dx: w / length, dy: h / length}
	for i := range p.lanes {
		u := (float64(i) + .5) * length / diagonalPasses
		low, high := p.crossRange(u)
		lane := diagonalLane{u: u, from: high, to: low, heading: math.Atan2(p.dx, -p.dy), sweep: .36*p.extent + .72*(high-low)}
		if i%2 != 0 {
			lane.from, lane.to = low, high
			lane.heading = math.Atan2(-p.dx, p.dy)
		}
		p.lanes[i] = lane
	}
	total, previousTotal := 0.0, 0.0
	for i := range p.lanes {
		lane := &p.lanes[i]
		uEnd, vEnd := p.turnEndpoint(i)
		lane.start = total
		previousTurn := .075*p.extent + .63*math.Hypot(uEnd-lane.u, vEnd-lane.to)
		lane.turn = .58 * previousTurn
		previousTotal += lane.sweep + previousTurn
		total += lane.sweep + lane.turn
	}
	p.durationScale = total / previousTotal
	for i := range p.lanes {
		p.lanes[i].start /= total
		p.lanes[i].sweep /= total
		p.lanes[i].turn /= total
	}
	return p
}

// u follows the upper-left to lower-right diagonal. v runs perpendicular to
// it. These limits are where a crosswise line hits the viewport edges.
func (p *diagonalBrush) crossRange(u float64) (low, high float64) {
	return max(-u*p.dx/p.dy, (u*p.dy-p.height)/p.dx), min((p.width-u*p.dx)/p.dy, u*p.dy/p.dx)
}

func (p *diagonalBrush) point(u, v float64) pencilPoint {
	return pencilPoint{int32(math.Round(p.dx*u + p.dy*v)), int32(math.Round(p.dy*u - p.dx*v))}
}

func (p *diagonalBrush) turnEndpoint(i int) (u, v float64) {
	if i+1 < len(p.lanes) {
		return p.lanes[i+1].u, p.lanes[i+1].from
	}
	return p.length, 0
}

func (p *diagonalBrush) strokeAt(travel float64) brushStroke {
	i := 0
	for i+1 < len(p.lanes) && travel >= p.lanes[i+1].start {
		i++
	}
	lane := p.lanes[i]
	elapsed := travel - lane.start
	stroke := brushStroke{lane: i, heading: lane.heading, fraction: min(1, elapsed/lane.sweep)}
	u := lane.u
	v := lane.from + (lane.to-lane.from)*stroke.fraction
	if elapsed > lane.sweep {
		t := min(1, (elapsed-lane.sweep)/lane.turn)
		t = .68*t + .32*t*t*(3-2*t)
		uEnd, vEnd := p.turnEndpoint(i)
		if i+1 < len(p.lanes) {
			next := p.lanes[i+1]
			stroke.heading += (next.heading - stroke.heading) * t
		}
		u += (uEnd - u) * t
		v += (vEnd - v) * t
	}
	// Ease the pencil in from the very corner while the first short pass starts.
	if i == 0 {
		entry := min(1, elapsed/(lane.sweep*.20))
		u *= entry
		v *= entry
	}
	stroke.x, stroke.y = p.dx*u+p.dy*v, p.dy*u-p.dx*v
	return stroke
}

func (p *diagonalBrush) paintEdge(dc, pigment uintptr, w, h, scale int, travel float64, stroke brushStroke) {
	if travel <= 0 {
		return
	}
	if travel >= 1 {
		drawingBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), pigment, 0, 0, 0xcc0020)
		return
	}
	size := p.length / diagonalPasses
	near, far := float64(stroke.lane)*size, float64(stroke.lane+1)*size
	extent := p.extent + float64(sketchScale(scale, 60))
	step := float64(sketchScale(scale, 13))
	points := make([]pencilPoint, 0, int(2*extent/step)+25)
	points = append(points, p.point(0, -extent))
	appendRim := func(u, v float64) {
		if u > .01 && u < p.length-.01 {
			index := (v + extent) / step
			i := int(index)
			seed := int(math.Round(u/size)) * 53
			tooth := func(n int) float64 { return float64((brushJitter(uint32(n+seed))%35-17)*scale) / 96 }
			a, b := tooth(i), tooth(i+1)
			u += a + (b-a)*(index-float64(i))
		}
		points = append(points, p.point(u, v))
	}
	rim := func(u, from, to float64) {
		appendRim(u, from)
		for v := math.Ceil((from+extent)/step)*step - extent; v < to; v += step {
			appendRim(u, v)
		}
		appendRim(u, to)
	}
	if stroke.fraction == 0 {
		rim(near, -extent, extent)
	} else if stroke.fraction >= 1 {
		rim(far, -extent, extent)
	} else {
		left, right, fraction := near, far, 1-stroke.fraction
		if stroke.lane%2 != 0 {
			left, right, fraction = far, near, stroke.fraction
		}
		cut := func(u float64) float64 {
			low, high := p.crossRange(u)
			return low + (high-low)*fraction
		}
		rim(left, -extent, cut(left))
		count := max(1, int(size/step))
		for i := 1; i < count; i++ {
			f := float64(i) / float64(count)
			u := left + (right-left)*f
			low, high := p.crossRange(u)
			jitterLimit := min(float64(sketchScale(scale, 19)), .09*(high-low))
			jitter := jitterLimit * float64(brushJitter(uint32(i+stroke.lane*79))%35-17) / 17
			taper := min(1, 7*min(f, 1-f), 8*min(fraction, 1-fraction))
			points = append(points, p.point(u, low+(high-low)*fraction+jitter*taper))
		}
		rim(right, cut(right), extent)
	}
	points = append(points, p.point(0, extent))
	rgn, _, _ := paperPolygonRegion.Call(uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)), 2)
	if rgn != 0 {
		paperClipRegion.Call(dc, rgn)
		drawingBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), pigment, 0, 0, 0xcc0020)
		paperClipRegion.Call(dc, 0)
		deleteGDI.Call(rgn)
	}
}

func drawPageTool(dc uintptr, scale int, pigment sketchPigments, travel float64, stroke brushStroke, erase bool) {
	if travel <= 0 || travel >= 1 {
		return
	}
	fade := min(1, min(travel, 1-travel)*11)
	x, y := stroke.x, stroke.y
	size := float64(scale) / 96 * 1.86
	angle := stroke.heading
	if erase {
		angle += math.Pi
		size *= 1.31
	}
	c, s := math.Cos(angle), math.Sin(angle)
	outline := uintptr(colorInk)
	if erase {
		outline = pencilMix(colorInk, colorClay, 20)
	}
	point := func(a, b float64) pencilPoint {
		return pencilPoint{int32(x + (a*c-b*s)*size), int32(y + (a*s+b*c)*size)}
	}
	shape := func(color uintptr, pairs ...[2]float64) {
		line := make([]pencilPoint, len(pairs))
		for i, xy := range pairs {
			line[i] = point(xy[0], xy[1])
		}
		paperPolygon(dc, line, color)
		line = append(line, line[0])
		pencilLines(dc, line, []uint32{uint32(len(line))}, outline, max(1, int(size*1.4)))
	}
	if erase {
		shape(0xbbc4e6, [2]float64{-36, -13}, [2]float64{-8, -15}, [2]float64{2, -9}, [2]float64{1, 9}, [2]float64{-8, 14}, [2]float64{-36, 14}, [2]float64{-40, 6}, [2]float64{-40, -7})
		shape(0x8789c2, [2]float64{-40, -7}, [2]float64{-36, -13}, [2]float64{-18, -14}, [2]float64{-18, 14}, [2]float64{-36, 14}, [2]float64{-40, 6})
		line := []pencilPoint{point(-34, -7), point(-21, -8), point(-23, -3), point(-36, 1), point(-22, 4), point(-34, 7)}
		pencilLines(dc, line, []uint32{6}, 0xd4d6ef, max(1, int(size*1.05)))
	} else {
		shape(pigment.ink, [2]float64{-94, -6}, [2]float64{-90, -11}, [2]float64{-43, -10}, [2]float64{-18, -7}, [2]float64{-18, 7}, [2]float64{-90, 10}, [2]float64{-94, 5})
		shape(0x8cb5dc, [2]float64{-29, -8}, [2]float64{-13, -8}, [2]float64{1, 0}, [2]float64{-15, 8}, [2]float64{-29, 8})
		shape(pigment.wash, [2]float64{-11, -5}, [2]float64{2, 0}, [2]float64{-11, 5})
		shimmer := []pencilPoint{point(-87, -5), point(-59, -5), point(-34, -4), point(-36, 0), point(-65, 2), point(-90, 4)}
		pencilLines(dc, shimmer, []uint32{6}, pencilMix(colorPaper, pigment.wash, 38), max(1, int(size*1.3)))
	}
	for i := range 7 {
		t := float64(brushJitter(uint32(i*77 + 18)))
		a, b := float64(7+i*4), float64(i-3)*8*fade
		if erase {
			a = -a
		}
		line := []pencilPoint{point(a, b), point(a+float64(2+i%4), b+t/82)}
		pencilLines(dc, line, []uint32{2}, pencilMix(colorPaper, pigment.ink, 65), max(1, int(size*1.4)))
	}
}

func (p *paintedPage) close() {
	p.paint.close()
	p.frame.close()
}
