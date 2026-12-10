package main

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"time"
)

type monthlyUsageReport struct {
	SchemaVersion       int       `json:"schema_version"`
	Month               string    `json:"month"`
	From                time.Time `json:"from"`
	ToExclusive         time.Time `json:"to_exclusive"`
	AsOf                time.Time `json:"as_of"`
	Scope               string    `json:"scope"`
	IncludesPendingIdle bool      `json:"foreground_includes_pending_idle"`
	usageBreakdown
}

type usageBreakdown struct {
	Coverage monthCoverage `json:"coverage"`
	Totals   monthTotals   `json:"totals"`
	Average  *float64      `json:"average_foreground_seconds_per_recorded_day"`
	Days     []monthDay    `json:"days"`
	Apps     []monthApp    `json:"apps"`
	Hours    [24]monthHour `json:"local_hour_profile"`
}

type monthCoverage struct {
	ElapsedDays     int     `json:"elapsed_days"`
	RecordedDays    int     `json:"recorded_days"`
	RecordedSeconds float64 `json:"recorded_seconds"`
	MissingSeconds  float64 `json:"missing_seconds"`
}

type monthTotals struct {
	ForegroundSeconds        float64 `json:"foreground_seconds"`
	PendingIdleSeconds       float64 `json:"pending_idle_seconds"`
	ExcludedIdleSeconds      float64 `json:"excluded_idle_seconds"`
	UnknownForegroundSeconds float64 `json:"unknown_foreground_seconds"`
}

type monthDay struct {
	Date            string        `json:"date"`
	Coverage        string        `json:"coverage"`
	RecordedSeconds float64       `json:"recorded_seconds"`
	MissingSeconds  float64       `json:"missing_seconds"`
	Totals          monthTotals   `json:"totals"`
	FirstForeground *time.Time    `json:"first_foreground_at,omitempty"`
	LastForeground  *time.Time    `json:"last_foreground_end,omitempty"`
	TopApps         []monthTopApp `json:"top_apps"`
}

type monthTopApp struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	ForegroundSeconds float64 `json:"foreground_seconds"`
}

type monthApp struct {
	monthTopApp
	ForegroundDays         int     `json:"foreground_days"`
	BackgroundSeconds      float64 `json:"background_seconds"`
	RunningSeconds         float64 `json:"running_seconds"`
	InferredRunningSeconds float64 `json:"inferred_running_seconds"`
	PendingIdleSeconds     float64 `json:"pending_idle_seconds"`
	ExcludedIdleSeconds    float64 `json:"excluded_idle_seconds"`
}

type monthHour struct {
	Hour              int     `json:"hour"`
	RecordedSeconds   float64 `json:"recorded_seconds"`
	ForegroundSeconds float64 `json:"foreground_seconds"`
}

func seconds(value time.Duration) float64 {
	return float64(value.Truncate(time.Millisecond)) / float64(time.Second)
}

func opaqueAppID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return fmt.Sprintf("%x", sum[:12])
}

func buildMonthlyUsageReport(data usageData) monthlyUsageReport {
	return monthlyUsageReport{
		SchemaVersion: 1, Month: data.from.Format("2006-01"),
		From: data.from, ToExclusive: data.to, AsOf: data.now, Scope: "everyday",
		IncludesPendingIdle: true,
		usageBreakdown:      buildUsageBreakdown(data),
	}
}

func buildUsageBreakdown(data usageData) usageBreakdown {
	report := usageBreakdown{
		Days: make([]monthDay, 0, len(data.bars)),
		Apps: make([]monthApp, 0, len(data.everyday)),
	}
	appDays := make(map[string]int)
	excludedByApp := make(map[string]time.Duration)
	var observed, missing, front, pending, excluded, unknown time.Duration
	var frontRanges []timeRange
	for _, bar := range data.bars {
		unrecorded := max(0, bar.elapsed-bar.observed)
		if bar.elapsed > 0 {
			report.Coverage.ElapsedDays++
		}
		if bar.observed > 0 {
			report.Coverage.RecordedDays++
		}
		observed += bar.observed
		missing += unrecorded
		front += bar.foreground
		unknown += bar.unknown
		day := monthDay{
			Date: bar.from.Format(time.DateOnly), Coverage: dayCoverage(bar, unrecorded),
			RecordedSeconds: seconds(bar.observed), MissingSeconds: seconds(unrecorded),
			TopApps: make([]monthTopApp, 0, 3),
		}
		through := bar.from.Add(bar.elapsed)
		pieces := piecesDuring(data.dailyPieces, timeRange{bar.from, through})
		var pendingRanges, excludedRanges []timeRange
		for _, item := range pieces {
			if item.kind != "foreground" {
				continue
			}
			window := timeRange{item.start, item.end}
			if item.choice == idleExclude {
				excludedRanges = append(excludedRanges, window)
				excludedByApp[item.app.key] += item.end.Sub(item.start)
				continue
			}
			frontRanges = append(frontRanges, window)
			if day.FirstForeground == nil || item.start.Before(*day.FirstForeground) {
				start := item.start.In(bar.from.Location())
				day.FirstForeground = &start
			}
			if day.LastForeground == nil || item.end.After(*day.LastForeground) {
				end := item.end.In(bar.from.Location())
				day.LastForeground = &end
			}
			if item.review.run != "" && item.choice == idlePending {
				pendingRanges = append(pendingRanges, window)
			}
		}
		dayPending := unionDuration(pendingRanges)
		dayExcluded := unionDuration(excludedRanges)
		pending += dayPending
		excluded += dayExcluded
		day.Totals = monthTotals{seconds(bar.foreground), seconds(dayPending), seconds(dayExcluded), seconds(bar.unknown)}
		for _, row := range summarizeReviewedUsage(pieces, nil) {
			if row.foreground <= 0 {
				continue
			}
			appDays[row.key]++
			if len(day.TopApps) < 3 {
				day.TopApps = append(day.TopApps, monthTopApp{opaqueAppID(row.key), row.name, seconds(row.foreground)})
			}
		}
		report.Days = append(report.Days, day)
	}
	for _, row := range data.everyday {
		report.Apps = append(report.Apps, monthApp{
			monthTopApp:    monthTopApp{opaqueAppID(row.key), row.name, seconds(row.foreground)},
			ForegroundDays: appDays[row.key], BackgroundSeconds: seconds(row.background),
			RunningSeconds: seconds(row.resident), InferredRunningSeconds: seconds(row.backfilled),
			PendingIdleSeconds: seconds(row.pending), ExcludedIdleSeconds: seconds(excludedByApp[row.key]),
		})
	}
	report.Coverage.RecordedSeconds, report.Coverage.MissingSeconds = seconds(observed), seconds(missing)
	report.Totals = monthTotals{seconds(front), seconds(pending), seconds(excluded), seconds(unknown)}
	if report.Coverage.RecordedDays != 0 {
		average := seconds(front / time.Duration(report.Coverage.RecordedDays))
		report.Average = &average
	}
	end := data.to
	if data.now.Before(end) {
		end = data.now
	}
	window := timeRange{data.from, end}
	coverageByHour := byLocalHour(data.coverage, window)
	foregroundByHour := byLocalHour(frontRanges, window)
	for hour := range report.Hours {
		report.Hours[hour] = monthHour{hour, seconds(coverageByHour[hour]), seconds(foregroundByHour[hour])}
	}
	return report
}

func dayCoverage(bar usageBucket, missing time.Duration) string {
	switch {
	case bar.elapsed == 0:
		return "future"
	case bar.observed == 0:
		return "unobserved"
	case missing > 0:
		return "partial"
	default:
		return "recorded"
	}
}

func byLocalHour(windows []timeRange, month timeRange) [24]time.Duration {
	ordered := slices.Clone(windows)
	slices.SortFunc(ordered, func(a, b timeRange) int { return a.from.Compare(b.from) })
	var result [24]time.Duration
	var last time.Time
	for _, item := range ordered {
		item = item.intersection(month)
		if item.from.Before(last) {
			item.from = last
		}
		if !item.from.Before(item.to) {
			continue
		}
		for at := item.from.In(month.from.Location()); at.Before(item.to); {
			intoHour := time.Duration(at.Minute())*time.Minute + time.Duration(at.Second())*time.Second + time.Duration(at.Nanosecond())
			end := at.Add(time.Hour - intoHour)
			if end.After(item.to) {
				end = item.to
			}
			result[at.Hour()] += end.Sub(at)
			at = end.In(month.from.Location())
		}
		last = item.to
	}
	return result
}
