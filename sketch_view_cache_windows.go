package main

import "time"

type dashboardKey struct {
	period usagePeriod
	detail dashboardDetail
}

func (view *dashboardWindow) cacheDashboard(snapshot dashboardSnapshot) {
	if snapshot.err != nil || !view.visible {
		return
	}
	if view.dashboardCache == nil {
		view.dashboardCache = make(map[dashboardKey]savedDashboard)
	}
	key := dashboardKey{snapshot.period, snapshot.detail}
	if _, exists := view.dashboardCache[key]; !exists && len(view.dashboardCache) >= 12 {
		var oldestKey dashboardKey
		var oldest time.Time
		for k, entry := range view.dashboardCache {
			if oldest.IsZero() || entry.savedAt.Before(oldest) {
				oldestKey, oldest = k, entry.savedAt
			}
		}
		delete(view.dashboardCache, oldestKey)
	}
	view.dashboardCache[key] = savedDashboard{snapshot: snapshot, savedAt: time.Now()}
}

func (view *dashboardWindow) useDashboardCache() {
	cached, ok := view.dashboardCache[dashboardKey{view.period, view.detail}]
	if !ok || time.Since(cached.savedAt) > 4*time.Minute {
		return
	}
	if view.detail.key == "" {
		now := time.Now()
		if from, _ := view.period.bounds(now); !from.Equal(cached.snapshot.from) {
			return
		}
	}
	view.latest = cached.snapshot
	view.loading = false
}
