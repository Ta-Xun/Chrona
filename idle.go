package main

import (
	"sort"
	"time"
)

const idleThreshold = 5 * time.Minute

// idleDetector works on the last-input timestamp within a continuous observation.
type idleDetector struct {
	inputTick           uint32
	inputAt, lastSample time.Time
}

func (d *idleDetector) sample(at time.Time, inputTick uint32, inputAge time.Duration) []timeRange {
	if d.lastSample.IsZero() {
		d.inputAt, d.lastSample, d.inputTick = at, at, inputTick
		return nil
	}
	if at.Before(d.lastSample) {
		return nil
	}
	var result []timeRange
	inputAt := at.Add(-inputAge)
	// Windows can occasionally report an older input tick. Keep the newer observation.
	if inputTick != d.inputTick && inputAt.After(d.inputAt) {
		if inputAt.Sub(d.inputAt) >= idleThreshold {
			result = append(result, timeRange{d.inputAt, inputAt})
		}
		d.inputTick, d.inputAt = inputTick, inputAt
	}
	if at.Sub(d.inputAt) >= idleThreshold {
		result = append(result, timeRange{d.inputAt, at})
	}
	d.lastSample = at
	return result
}

type idleChoice string

const (
	idlePending idleChoice = ""
	idleKeep    idleChoice = "keep"
	idleExclude idleChoice = "exclude"
)

type idleWindow struct {
	timeRange
	run     string
	choices map[string]idleChoice
}

type idleReviewKey struct {
	run, app string
	started  int64
}

type idleReviewCommand struct {
	key    idleReviewKey
	choice idleChoice
}

type usagePiece struct {
	span
	review idleReviewKey
	choice idleChoice
}

func splitByIdle(spans []span, windows []idleWindow) []usagePiece {
	pieces := make([]usagePiece, 0, len(spans))
	latestEnds := make([]time.Time, len(windows))
	var latest time.Time
	for i, window := range windows {
		if window.to.After(latest) {
			latest = window.to
		}
		latestEnds[i] = latest
	}
	for _, item := range spans {
		if item.kind != "foreground" {
			pieces = append(pieces, usagePiece{span: item})
			continue
		}
		first := sort.Search(len(latestEnds), func(i int) bool { return latestEnds[i].After(item.start) })
		for _, window := range windows[first:] {
			if !window.from.Before(item.end) {
				break
			}
			overlap := window.timeRange.intersection(timeRange{item.start, item.end})
			if !overlap.to.After(overlap.from) {
				continue
			}
			if overlap.from.After(item.start) {
				before := item
				before.end = overlap.from
				pieces = append(pieces, usagePiece{span: before})
			}
			idle := item
			idle.start, idle.end = overlap.from, overlap.to
			pieces = append(pieces, usagePiece{
				span:   idle,
				review: idleReviewKey{window.run, item.app.key, window.from.UnixNano()},
				choice: window.choices[item.app.key],
			})
			item.start = overlap.to
		}
		if item.end.After(item.start) {
			pieces = append(pieces, usagePiece{span: item})
		}
	}
	return pieces
}

func piecesDuring(pieces []usagePiece, period timeRange) []usagePiece {
	var result []usagePiece
	for _, item := range pieces {
		clipped := period.intersection(timeRange{item.start, item.end})
		if clipped.to.After(clipped.from) {
			item.start, item.end = clipped.from, clipped.to
			result = append(result, item)
		}
	}
	return result
}

func countedSpans(pieces []usagePiece) []span {
	result := make([]span, 0, len(pieces))
	for _, item := range pieces {
		if item.choice != idleExclude {
			result = append(result, item.span)
		}
	}
	return result
}

func summarizeReviewedUsage(pieces []usagePiece, events []event) []appUsage {
	spans := make([]span, 0, len(pieces))
	pending := make(map[string]time.Duration)
	removed := make(map[string]time.Duration)
	for _, item := range pieces {
		value := item.span
		if item.choice == idleExclude {
			removed[value.app.key] += value.end.Sub(value.start)
			// Keep the app in the list even when its entire foreground time was excluded.
			value.end = value.start
		}
		spans = append(spans, value)
		if item.review.run != "" && item.choice == idlePending {
			pending[item.app.key] += item.end.Sub(item.start)
		}
	}
	rows := summarizeUsage(spans, events)
	for i := range rows {
		rows[i].pending = pending[rows[i].key]
		rows[i].resident += removed[rows[i].key]
	}
	return rows
}
