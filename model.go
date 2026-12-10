package main

import (
	"sort"
	"strings"
	"time"
)

type application struct {
	key, name string
	birth     time.Time
}

type span struct {
	app        application
	kind       string
	start, end time.Time
}

const residentUnobserved = "resident_unobserved"

type event struct {
	at, observed time.Time
	app          application
	kind, detail string
}

type recorder struct {
	apps      map[string]application
	active    map[string]span
	spans     []span
	idle      []timeRange
	events    []event
	suspended bool
	last      time.Time
}

func newRecorder() *recorder {
	return &recorder{apps: make(map[string]application), active: make(map[string]span)}
}

// observe receives a complete set of applications. Focus may be absent even when the desktop is known.
func (r *recorder) observe(at time.Time, apps map[string]application, focus string, known bool) {
	at = r.advance(at)
	if r.suspended {
		return
	}
	for _, key := range sortedKeys(r.apps) {
		if _, present := apps[key]; !present {
			r.events = append(r.events, event{at, at, r.apps[key], "exit", "observed"})
			r.extend(key, at)
			delete(r.active, key)
		}
	}
	for _, key := range sortedKeys(apps) {
		app := apps[key]
		if _, present := r.apps[key]; !present {
			started, detail := app.birth, "process_creation"
			if started.IsZero() || started.After(at) {
				started, detail = at, "first_seen"
			}
			r.events = append(r.events, event{started, at, app, "detected", detail})
		}
		kind := "background"
		if !known {
			kind = "unknown"
		} else if key == focus {
			kind = "foreground"
		}
		current, open := r.active[key]
		if !open || current.kind != kind {
			r.extend(key, at)
			r.active[key] = span{app, kind, at, at}
		}
	}
	r.apps = apps
}

func (r *recorder) checkpoint(at time.Time) time.Time {
	at = r.advance(at)
	for _, key := range sortedKeys(r.active) {
		r.extend(key, at)
	}
	return at
}

func (r *recorder) advance(at time.Time) time.Time {
	if at.Before(r.last) {
		return r.last
	}
	r.last = at
	return at
}

func (r *recorder) extend(key string, at time.Time) {
	current, open := r.active[key]
	if open && at.After(current.end) {
		current.end = at
		r.active[key] = current
		r.spans = append(r.spans, current)
	}
}

func (r *recorder) pause(at time.Time, reason string) {
	at = r.checkpoint(at)
	clear(r.active)
	r.suspended = true
	r.note(at, reason)
}

func (r *recorder) resume(at time.Time, reason string) {
	r.suspended = false
	r.note(r.checkpoint(at), reason)
}

func (r *recorder) note(at time.Time, kind string) {
	r.events = append(r.events, event{at: at, observed: at, kind: kind})
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func matchingApp(app, name, filter string) bool {
	filter = strings.ToLower(filter)
	return strings.Contains(strings.ToLower(app), filter) || strings.Contains(strings.ToLower(name), filter)
}

type appUsage struct {
	key, name                       string
	firstSeen, firstLaunch          time.Time
	foreground, background, unknown time.Duration
	resident, backfilled            time.Duration
	pending                         time.Duration
}

func summarizeUsage(spans []span, events []event) []appUsage {
	totals := make(map[string]appUsage)
	for _, period := range spans {
		row := totals[period.app.key]
		row.key = period.app.key
		row.name = period.app.name
		if row.firstSeen.IsZero() || period.start.Before(row.firstSeen) {
			row.firstSeen = period.start
		}
		duration := period.end.Sub(period.start)
		row.resident += duration
		switch period.kind {
		case "foreground":
			row.foreground += duration
		case "background":
			row.background += duration
		case residentUnobserved:
			row.backfilled += duration
		default:
			row.unknown += duration
		}
		totals[period.app.key] = row
	}
	for _, entry := range events {
		if entry.kind != "detected" {
			continue
		}
		row := totals[entry.app.key]
		row.key = entry.app.key
		row.name = entry.app.name
		if row.firstSeen.IsZero() || entry.observed.Before(row.firstSeen) {
			row.firstSeen = entry.observed
		}
		if entry.detail == "process_creation" && (row.firstLaunch.IsZero() || entry.at.Before(row.firstLaunch)) {
			row.firstLaunch = entry.at
		}
		totals[entry.app.key] = row
	}
	rows := make([]appUsage, 0, len(totals))
	for _, key := range sortedKeys(totals) {
		rows = append(rows, totals[key])
	}
	sortUsage(rows, false)
	return rows
}

func sortUsage(rows []appUsage, backgroundFirst bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if backgroundFirst && a.background != b.background {
			return a.background > b.background
		}
		if a.foreground != b.foreground {
			return a.foreground > b.foreground
		}
		if a.background != b.background {
			return a.background > b.background
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
}
