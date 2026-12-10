package main

import (
	"fmt"
	"time"
)

func parseUsageDate(value string, now time.Time, period usagePeriod) (time.Time, error) {
	layout := time.DateOnly
	if period == periodMonth {
		layout = "2006-01"
	}
	if value == "" {
		value = now.Format(layout)
	}
	date, err := time.ParseInLocation(layout, value, now.Location())
	if err != nil {
		return time.Time{}, fmt.Errorf("日期格式无效，使用 %s", layout)
	}
	from, to := period.bounds(date)
	if !time.Unix(0, from.UnixNano()).Equal(from) || !time.Unix(0, to.UnixNano()).Equal(to) {
		return time.Time{}, fmt.Errorf("日期超出计时数据支持的范围")
	}
	return date, nil
}

func queryUsageMonth(filename string, now, month time.Time) (monthlyUsageReport, error) {
	snapshot := readDashboardRequest(filename, now, dashboardRequest{period: periodMonth, reference: month}, cachedMetadata())
	if snapshot.err != nil {
		return monthlyUsageReport{}, snapshot.err
	}
	return buildMonthlyUsageReport(snapshot.usageData), nil
}

// The desktop report and chat share the same date range and daily aggregation.
type usageReportRange struct {
	Period usagePeriod
	Start  time.Time
}

func newUsageReportRange(period usagePeriod, date time.Time) usageReportRange {
	from, _ := period.bounds(date)
	return usageReportRange{period, from}
}

func (span usageReportRange) move(step int) usageReportRange {
	switch span.Period {
	case periodWeek:
		return newUsageReportRange(span.Period, span.Start.AddDate(0, 0, 7*step))
	case periodMonth:
		return newUsageReportRange(span.Period, span.Start.AddDate(0, step, 0))
	default:
		return newUsageReportRange(span.Period, span.Start.AddDate(0, 0, step))
	}
}

func (span usageReportRange) caption() string {
	switch span.Period {
	case periodWeek:
		return span.Start.Format("2006.01.02") + " – " + span.Start.AddDate(0, 0, 6).Format("01.02")
	case periodMonth:
		return span.Start.Format("2006 年 1 月")
	default:
		return span.Start.Format("2006 年 1 月 2 日")
	}
}

func (span usageReportRange) unit() string {
	switch span.Period {
	case periodWeek:
		return "week"
	case periodMonth:
		return "month"
	default:
		return "day"
	}
}

type rangeUsageReport struct {
	SchemaVersion       int       `json:"schema_version"`
	Period              string    `json:"period"`
	From                time.Time `json:"from"`
	ToExclusive         time.Time `json:"to_exclusive"`
	AsOf                time.Time `json:"as_of"`
	Scope               string    `json:"scope"`
	IncludesPendingIdle bool      `json:"foreground_includes_pending_idle"`
	usageBreakdown
}

func queryUsageRange(filename string, now time.Time, span usageReportRange) (rangeUsageReport, error) {
	snapshot := readDashboardRequest(filename, now, dashboardRequest{period: span.Period, reference: span.Start}, cachedMetadata())
	if snapshot.err != nil {
		return rangeUsageReport{}, snapshot.err
	}
	data := snapshot.usageData
	if span.Period.byHour() {
		data.bars = bucketUsage(timeRange{data.from, data.to}, now, false, snapshot.dailySpans, data.coverage)
	}
	return rangeUsageReport{
		SchemaVersion: 1, Period: span.unit(), From: data.from, ToExclusive: data.to, AsOf: now,
		Scope: "everyday", IncludesPendingIdle: true, usageBreakdown: buildUsageBreakdown(data),
	}, nil
}

type dailyUsageReport struct {
	SchemaVersion       int       `json:"schema_version"`
	Scope               string    `json:"scope"`
	IncludesPendingIdle bool      `json:"foreground_includes_pending_idle"`
	From                time.Time `json:"from"`
	ToExclusive         time.Time `json:"to_exclusive"`
	AsOf                time.Time `json:"as_of"`
	monthDay
	Apps     []monthApp    `json:"apps"`
	Hours    [24]monthHour `json:"local_hour_profile"`
	AppID    string        `json:"app_id,omitempty"`
	Segments *[]daySegment `json:"segments,omitempty"`
}

type daySegment struct {
	From            time.Time `json:"from"`
	ToExclusive     time.Time `json:"to_exclusive"`
	DurationSeconds float64   `json:"duration_seconds"`
	Kind            string    `json:"kind"`
	IdleReview      string    `json:"idle_review,omitempty"`
}

func queryUsageDay(filename string, now, date time.Time, appID string) (dailyUsageReport, bool, error) {
	snapshot := readDashboardRequest(filename, now, dashboardRequest{period: periodToday, reference: date}, cachedMetadata())
	if snapshot.err != nil {
		return dailyUsageReport{}, false, snapshot.err
	}
	data := snapshot.usageData
	var segments *[]daySegment
	if appID != "" {
		var row appUsage
		for _, app := range data.everyday {
			if opaqueAppID(app.key) == appID {
				row = app
				break
			}
		}
		if row.key == "" {
			return dailyUsageReport{}, false, nil
		}
		data.everyday = []appUsage{row}
		pieces := make([]usagePiece, 0)
		details := make([]daySegment, 0)
		for _, piece := range data.dailyPieces {
			if piece.app.key != row.key {
				continue
			}
			pieces = append(pieces, piece)
			marker := ""
			if piece.review.run != "" {
				marker = "pending"
				if piece.choice != idlePending {
					marker = string(piece.choice)
				}
			}
			details = append(details, daySegment{
				From: piece.start.In(date.Location()), ToExclusive: piece.end.In(date.Location()),
				DurationSeconds: seconds(piece.end.Sub(piece.start)), Kind: piece.kind, IdleReview: marker,
			})
		}
		data.dailyPieces = pieces
		segments = &details
	}
	data.bars = bucketUsage(timeRange{data.from, data.to}, now, false, countedSpans(data.dailyPieces), data.coverage)
	usage := buildUsageBreakdown(data)
	return dailyUsageReport{
		SchemaVersion: 1, Scope: "everyday", IncludesPendingIdle: true,
		From: data.from, ToExclusive: data.to, AsOf: now, monthDay: usage.Days[0],
		Apps: usage.Apps, Hours: usage.Hours, AppID: appID, Segments: segments,
	}, true, nil
}
