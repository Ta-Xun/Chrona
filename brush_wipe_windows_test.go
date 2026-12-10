package main

import (
	"math"
	"testing"
)

func TestBrushCrossesThePageDiagonal(t *testing.T) {
	for _, size := range [][2]int{{1600, 1000}, {660, 820}} {
		path := newDiagonalBrush(size[0], size[1])
		first, last := path.strokeAt(0), path.strokeAt(1)
		if math.Hypot(first.x, first.y) > .01 || math.Hypot(last.x-path.width, last.y-path.height) > .01 {
			t.Fatalf("sweep must run corner to corner, got %+v and %+v", first, last)
		}
		for i, lane := range path.lanes {
			a := path.strokeAt(lane.start + .25*lane.sweep)
			b := path.strokeAt(lane.start + .72*lane.sweep)
			dx, dy := b.x-a.x, b.y-a.y
			direction := float64(1 - 2*(i%2))
			if a.lane != i || b.lane != i || dx*direction >= 0 || dy*direction <= 0 || math.Abs(path.dx*dx+path.dy*dy) > .01 {
				t.Errorf("pass %d must alternate perpendicular to the diagonal: %+v to %+v", i+1, a, b)
			}
		}
		previous := first
		for i := 1; i <= 400; i++ {
			next := path.strokeAt(float64(i) / 400)
			if next.x < -.01 || next.x > path.width+.01 || next.y < -.01 || next.y > path.height+.01 {
				t.Fatalf("brush left the viewport at sample %d: %+v", i, next)
			}
			if next.lane < previous.lane || next.lane == previous.lane && next.fraction < previous.fraction {
				t.Fatalf("coverage moved backwards at sample %d: %+v to %+v", i, previous, next)
			}
			if math.Hypot(next.x-previous.x, next.y-previous.y) > path.length*.046 {
				t.Fatalf("brush jumped at sample %d: %+v to %+v", i, previous, next)
			}
			previous = next
		}
	}
}
