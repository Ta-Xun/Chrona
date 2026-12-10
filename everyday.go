package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

type appMetadata struct {
	product, description string
}

var everydayNames = map[string]string{
	"wallpaper-engine": "Wallpaper Engine",
	"chrome":           "Google Chrome", "msedge": "Microsoft Edge", "firefox": "Firefox",
	"brave": "Brave", "opera": "Opera", "vivaldi": "Vivaldi",
	"wechat": "微信", "weixin": "微信", "qq": "QQ", "qqmusic": "QQ 音乐",
	"cloudmusic": "网易云音乐", "kugou": "酷狗音乐", "dingtalk": "钉钉", "feishu": "飞书", "lark": "飞书",
	"spotify": "Spotify", "discord": "Discord", "telegram": "Telegram",
	"winword": "Microsoft Word", "excel": "Microsoft Excel", "powerpnt": "Microsoft PowerPoint",
	"wps": "WPS 文字", "et": "WPS 表格", "wpp": "WPS 演示",
	"photoshop": "Adobe Photoshop", "code": "Visual Studio Code", "obsidian": "Obsidian",
	"steam": "Steam", "snipaste": "Snipaste", "ecopaste": "EcoPaste",
	"bilibili": "哔哩哔哩", "vlc": "VLC", "obs64": "OBS Studio",
	"notepad": "记事本", "calculatorapp": "计算器", "mspaint": "画图",
	"todesk": "ToDesk", "uuremote": "UU 远程",
	"lghub": "Logitech G HUB", "mspcmanager": "微软电脑管家",
}

func summarizeEveryday(spans []span, events []event, readMetadata func(string) appMetadata) []appUsage {
	spans, events = everydayRecords(spans, events, readMetadata)
	return summarizeUsage(spans, events)
}

func everydayRecords(spans []span, events []event, readMetadata func(string) appMetadata) ([]span, []event) {
	used := make(map[string]bool)
	for _, item := range spans {
		if item.kind == "foreground" {
			used[item.app.key] = true
		}
	}
	labels := make(map[string]application)
	getLabel := func(app application) application {
		label, seen := labels[app.key]
		if !seen {
			label = identifyEveryday(app, used[app.key], readMetadata)
			labels[app.key] = label
		}
		return label
	}
	groups := make(map[string][]span)
	for _, item := range spans {
		if label := getLabel(item.app); label.key != "" {
			item.app = label
			groups[label.key] = append(groups[label.key], item)
		}
	}
	var dailyEvents []event
	for _, item := range events {
		if item.kind != "detected" {
			continue
		}
		if label := getLabel(item.app); label.key != "" {
			item.app = label
			dailyEvents = append(dailyEvents, item)
		}
	}
	dailySpans := make([]span, 0, len(spans))
	for _, key := range sortedKeys(groups) {
		dailySpans = append(dailySpans, combineAppSpans(groups[key])...)
	}
	return dailySpans, dailyEvents
}

func identifyEveryday(app application, used bool, readMetadata func(string) appMetadata) application {
	name := strings.ToLower(app.name)
	key := strings.ToLower(app.key)
	if label := everydayNames[name]; label != "" {
		return everydayApp(label)
	}
	if label := everydayNames[key]; label != "" {
		return everydayApp(label)
	}
	if auxiliaryName(name, key) {
		return application{}
	}
	details := readMetadata(app.key)
	product := strings.TrimSpace(details.product)
	description := strings.TrimSpace(details.description)
	switch name {
	case "gameviewer", "gameviewerlauncher":
		if strings.Contains(compactName(product), "uu远程") || strings.Contains(key, `\gameviewer\`) {
			if name == "gameviewerlauncher" && !used {
				return application{}
			}
			return everydayApp("UU 远程")
		}
	case "chatgpt", "codex":
		if strings.EqualFold(product, "Codex") {
			return everydayApp("Codex")
		}
		if name == "chatgpt" {
			return everydayApp("ChatGPT")
		}
	}
	if auxiliaryDescription(description) {
		return application{}
	}
	if used {
		for _, label := range []string{description, product, app.name} {
			if readableLabel(label) {
				return application{key: app.key, name: label}
			}
		}
		return application{}
	}
	switch name {
	case "lghub_agent", "lghub_system_tray", "osdtpdetect", "systraycomponent", "mspcmanagercore", "nahimic3":
		return application{}
	}
	// A background-only entry must identify its own app, not just the suite containing it.
	if readableLabel(product) && compactName(product) == compactName(name) &&
		compactName(description) == compactName(product) {
		return application{key: app.key, name: product}
	}
	return application{}
}

func everydayApp(label string) application {
	return application{key: "app:" + label, name: label}
}

func auxiliaryName(name, path string) bool {
	switch name {
	case "cmd", "powershell", "pwsh", "windowsterminal", "openconsole", "node", "node_repl", "git",
		"git-remote-https", "msedgewebview2", "systemsettings", "lockapp", "tabtip", "chsime", "unsecapp",
		"updater", "shellhost", "powertoys", "microsoft.cmdpal.ui", "nvcontainer", "nvidia overlay",
		"计时器面板", "计时器命令行", "chronacli":
		return true
	}
	return strings.Contains(path, `\windows\system32\`) ||
		strings.Contains(path, `\windows\systemapps\`) ||
		strings.Contains(path, `\resources\`) && name == "codex" ||
		strings.HasPrefix(name, "powertoys.") || strings.HasPrefix(name, "codex-") ||
		strings.HasSuffix(name, "service") || strings.HasSuffix(name, "helper") ||
		strings.HasSuffix(name, "updater") || strings.HasSuffix(name, "_update") ||
		strings.HasSuffix(name, "_renderer") || strings.HasSuffix(name, "_server") ||
		strings.HasSuffix(name, "-startup") || strings.HasSuffix(name, "-native")
}

func everydayDuration(duration time.Duration) string {
	if duration > 0 && duration < time.Second {
		return "不到 1 秒"
	}
	seconds := int(duration.Round(time.Second) / time.Second)
	if seconds >= 3600 {
		return fmt.Sprintf("%d 小时 %02d 分", seconds/3600, seconds/60%60)
	}
	if seconds >= 60 {
		return fmt.Sprintf("%d 分 %02d 秒", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%d 秒", seconds)
}

func auxiliaryDescription(label string) bool {
	label = strings.ToLower(label)
	for _, marker := range []string{
		" crash handler", " renderer", " notification service", " background service", " update service",
		" updater", " runtime broker", " helper", " agent", " system tray", "更新服务", "辅助进程", "后台服务",
	} {
		if strings.Contains(label, marker) {
			return true
		}
	}
	return false
}

func readableLabel(label string) bool {
	switch strings.ToLower(label) {
	case "", "electron", "node.js", "chromium", "microsoft® windows® operating system":
		return false
	}
	return len([]rune(label)) <= 70
}

func compactName(label string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, label)
}

// Overlapping entries for the same app count once, with foreground taking precedence.
func combineAppSpans(spans []span) []span {
	if len(spans) < 2 {
		return spans
	}
	type edge struct {
		at           time.Time
		state, delta int
	}
	edges := make([]edge, 0, 2*len(spans))
	for _, item := range spans {
		if !item.end.After(item.start) {
			continue
		}
		state := 2
		if item.kind == "foreground" {
			state = 0
		} else if item.kind == "background" {
			state = 1
		} else if item.kind == residentUnobserved {
			state = 3
		}
		edges = append(edges, edge{item.start, state, 1}, edge{item.end, state, -1})
	}
	slices.SortFunc(edges, func(a, b edge) int { return a.at.Compare(b.at) })
	var result []span
	var active [4]int
	var previous time.Time
	states := [...]string{"foreground", "background", "unknown", residentUnobserved}
	for _, e := range edges {
		if e.at.After(previous) {
			for state, count := range active {
				if count > 0 {
					kind := states[state]
					last := len(result) - 1
					if last >= 0 && result[last].kind == kind && result[last].end.Equal(previous) {
						result[last].end = e.at
					} else {
						result = append(result, span{spans[0].app, kind, previous, e.at})
					}
					break
				}
			}
		}
		active[e.state] += e.delta
		previous = e.at
	}
	return result
}
