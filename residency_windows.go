package main

import "time"

// A process observed alive proves it existed since the creation time reported by Windows.
// The inferred interval has no foreground or background state and never supplies coverage.
func (db *database) residenceIn(window timeRange, asOf time.Time, unavailable []timeRange) ([]span, error) {
	stmt, err := db.prepare(`SELECT app, MAX(name), MAX(occurred, ?), MIN(MAX(observed), ?)
		FROM events WHERE kind='detected' AND detail='process_creation'
		AND observed > ? AND observed <= ? AND occurred < ? AND occurred < observed
		GROUP BY app, occurred`)
	if err != nil {
		return nil, err
	}
	defer stmt.close()
	if err := stmt.bind(window.from.UnixNano(), window.to.UnixNano(), window.from.UnixNano(), asOf.UnixNano(), window.to.UnixNano()); err != nil {
		return nil, err
	}
	var spans []span
	for {
		found, err := stmt.next()
		if err != nil || !found {
			return spans, err
		}
		app := application{key: stmt.text(0), name: stmt.text(1)}
		if app.key == "" {
			continue
		}
		candidate := timeRange{time.Unix(0, stmt.number(2)), time.Unix(0, stmt.number(3))}
		for _, part := range subtractUnavailable(candidate, unavailable) {
			spans = append(spans, span{app, residentUnobserved, part.from, part.to})
		}
	}
}

func subtractUnavailable(candidate timeRange, unavailable []timeRange) []timeRange {
	parts := []timeRange{candidate}
	for _, cut := range unavailable {
		for i := 0; i < len(parts); i++ {
			current := parts[i]
			overlap := current.intersection(cut)
			if !overlap.to.After(overlap.from) {
				continue
			}
			switch {
			case !overlap.from.After(current.from) && !overlap.to.Before(current.to):
				parts[i] = parts[len(parts)-1]
				parts = parts[:len(parts)-1]
				i--
			case !overlap.from.After(current.from):
				parts[i].from = overlap.to
			case !overlap.to.Before(current.to):
				parts[i].to = overlap.from
			default:
				parts[i].to = overlap.from
				parts = append(parts, timeRange{overlap.to, current.to})
			}
		}
	}
	return parts
}

func withResidence(spans, evidence []span) []span {
	if len(evidence) == 0 {
		return spans
	}
	groups := make(map[string][]span)
	for _, item := range spans {
		groups[item.app.key] = append(groups[item.app.key], item)
	}
	for _, item := range evidence {
		groups[item.app.key] = append(groups[item.app.key], item)
	}
	combined := make([]span, 0, len(spans))
	for _, group := range groups {
		combined = append(combined, combineAppSpans(group)...)
	}
	return combined
}
