package main

import (
	"slices"
	"time"
)

type timeRange struct {
	from, to time.Time
}

func (r timeRange) intersection(other timeRange) timeRange {
	if other.from.After(r.from) {
		r.from = other.from
	}
	if other.to.Before(r.to) {
		r.to = other.to
	}
	return r
}

type usageBucket struct {
	timeRange
	elapsed, observed, foreground, unknown time.Duration
}

type usageData struct {
	everyday      []appUsage
	dailyPieces   []usagePiece
	bars          []usageBucket
	coverage      []timeRange
	now, from, to time.Time
}

func unionDuration(ranges []timeRange) time.Duration {
	slices.SortFunc(ranges, func(a, b timeRange) int { return a.from.Compare(b.from) })
	var total time.Duration
	var last time.Time
	for _, item := range ranges {
		if item.from.Before(last) {
			item.from = last
		}
		if item.to.After(item.from) {
			total += item.to.Sub(item.from)
			last = item.to
		}
	}
	return total
}

func spansDuring(spans []span, r timeRange) []span {
	var result []span
	for _, item := range spans {
		intersection := r.intersection(timeRange{item.start, item.end})
		if intersection.to.After(intersection.from) {
			item.start, item.end = intersection.from, intersection.to
			result = append(result, item)
		}
	}
	return result
}

func bucketUsage(period timeRange, now time.Time, perHour bool, spans []span, coverage []timeRange) []usageBucket {
	var bars []usageBucket
	for from := period.from; from.Before(period.to); {
		to := from.AddDate(0, 0, 1)
		if perHour {
			to = from.Add(time.Hour)
		}
		slot := period.intersection(timeRange{from, to})
		bar := usageBucket{timeRange: slot}
		elapsed := slot.intersection(timeRange{slot.from, now})
		if elapsed.to.After(elapsed.from) {
			bar.elapsed = elapsed.to.Sub(elapsed.from)
			var observed, foreground, unknown []timeRange
			for _, item := range coverage {
				clipped := elapsed.intersection(item)
				if clipped.to.After(clipped.from) {
					observed = append(observed, clipped)
				}
			}
			for _, item := range spansDuring(spans, elapsed) {
				switch item.kind {
				case "foreground":
					foreground = append(foreground, timeRange{item.start, item.end})
				case "unknown":
					unknown = append(unknown, timeRange{item.start, item.end})
				}
			}
			bar.observed = unionDuration(observed)
			bar.foreground = unionDuration(foreground)
			bar.unknown = unionDuration(unknown)
		}
		bars = append(bars, bar)
		from = to
	}
	return bars
}

func previousSevenDays(day time.Time) timeRange {
	from, end := periodToday.bounds(day)
	return timeRange{from.AddDate(0, 0, -6), end}
}
