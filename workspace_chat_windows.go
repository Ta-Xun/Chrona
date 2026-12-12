package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	settingsSaveID    = 402
	chatSendID        = 403
	chatConfigureID   = 404
	chatSuggestion1   = 405
	chatSuggestion2   = 406
	settingsStartupID = 408
	settingsMotionID  = 409
	chatSuggestion3   = 416
	chatSuggestion4   = 417
	chatNewID         = 418
	settingsModelID   = 419
	chatHistoryID     = 420
)

var getWindowTextLength = user.NewProc("GetWindowTextLengthW")
var chatRichEdit = syscall.NewLazyDLL("Msftedit.dll")

type aiReply struct {
	turn      aiTurn
	compacted bool
	err       error
}

type chatPane struct {
	picker                                                  datePicker
	title, hint, settings, transcript, prompt, send, status uintptr
	intro, introNote                                        uintptr
	newChat                                                 uintptr
	historyButton                                           uintptr
	history                                                 chatHistory
	historyErr                                              error
	suggestions                                             [4]uintptr
	turns                                                   []aiTurn
	archive                                                 []aiTurn
	pending                                                 aiTurn
	cancel                                                  context.CancelFunc
	replies                                                 chan aiReply
	notes                                                   []transcriptNote
	transcriptPaper                                         paperSheet
}

type settingsPane struct {
	title, subtitle, section, note, status, save uintptr
	startupLabel, startup, startupNote           uintptr
	appearanceLabel, appearanceNote, motion      uintptr
	modelSelect                                  uintptr
	labels, fields                               [3]uintptr
	config                                       aiConfig
	err                                          error
	loaded                                       bool
	modelReplies                                 chan modelDiscoveryReply
	modelLoading                                 bool
}

type modelDiscoveryReply struct {
	address string
	key     [32]byte
	models  []aiModel
	err     error
}

var suggestedQuestions = [...]string{"我最常用哪些软件？", "我通常在几点用电脑？", "哪些应用一直在后台？", "用量有什么变化？"}
var suggestionIDs = [...]uintptr{chatSuggestion1, chatSuggestion2, chatSuggestion3, chatSuggestion4}

func controlText(handle uintptr) string {
	length, _, _ := getWindowTextLength.Call(handle)
	if length == 0 {
		return ""
	}
	buffer := make([]uint16, int(length)+1)
	getWindowText.Call(handle, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	return syscall.UTF16ToString(buffer)
}

func (ui *workspaceUI) initChat() error {
	chat := &ui.chat
	chat.replies = make(chan aiReply, 1)
	chat.title = ui.label(pageChat, "AI 对话", false, true)
	chat.hint = ui.label(pageChat, "发送问题时，会附上所选日期的用量汇总。", true, false)
	chat.settings = ui.action(pageChat, "模型设置", chatConfigureID, false)
	chat.newChat = ui.action(pageChat, "新对话", chatNewID, false)
	chat.historyButton = ui.action(pageChat, "历史对话", chatHistoryID, false)
	chat.picker = ui.createPicker(pageChat, periodMonth)
	ui.whiteLabels[chat.picker.dates] = true
	chat.intro = ui.control(ui.body, "Static", "最近的电脑时间花在哪儿了？", 1, 0, ui.titleFont)
	chat.introNote = ui.control(ui.body, "Static", "选一个统计范围，或者从下面的问题开始。", 1, 0, ui.font)
	ui.groups[pageChat] = append(ui.groups[pageChat], chat.intro, chat.introNote)
	ui.mutedLabels[chat.introNote] = true
	for i, question := range suggestedQuestions {
		chat.suggestions[i] = ui.action(pageChat, question, suggestionIDs[i], false)
	}
	if err := chatRichEdit.Load(); err != nil {
		return fmt.Errorf("加载聊天显示组件: %w", err)
	}
	const editMultiline = 0x00200000 | 0x0004 | 0x0040 | 0x1000
	chat.transcript = ui.edit(pageChat, "RICHEDIT50W", editMultiline|0x0800, 414, 0)
	if chat.transcript == 0 {
		return errors.New("创建聊天消息区失败")
	}
	sendMessage.Call(chat.transcript, 0x0443, 0, colorPaper) // EM_SETBKGNDCOLOR
	styleNotebookTranscript(chat.transcript, chat, ui.scale)
	chat.prompt = ui.edit(pageChat, "Edit", editMultiline&^0x00200000, 415, 4096)
	styleEditCue(chat.prompt, 1)
	sendMessage.Call(chat.prompt, 0x00D3, 3, uintptr(ui.px(8))|uintptr(ui.px(8))<<16) // EM_SETMARGINS
	chat.send = ui.action(pageChat, "发送", chatSendID, true)
	chat.status = ui.label(pageChat, "", true, false)
	chat.history, chat.historyErr = loadChatHistory(chatHistoryPath(ui.database))
	if chat.historyErr == nil {
		for _, session := range chat.history.Sessions {
			if session.ID == chat.history.Active {
				ui.restoreChat(session)
				break
			}
		}
	} else {
		setControlText(chat.status, "历史对话暂时无法读取，原文件已保留。")
	}
	return nil
}

func (ui *workspaceUI) layoutChat(width, height int) {
	chat := &ui.chat
	x, inner := ui.centered(width, 820)
	px := ui.px
	moveControl(chat.title, x, px(25), min(px(155), inner-px(300)), px(42))
	moveControl(chat.historyButton, x+inner-px(298), px(33), px(99), px(34))
	moveControl(chat.newChat, x+inner-px(195), px(33), px(86), px(34))
	moveControl(chat.settings, x+inner-px(103), px(33), px(103), px(34))
	moveControl(chat.hint, x, px(65), min(inner, px(317)), px(21))
	ui.layoutPicker(&chat.picker, x+px(13), px(113))
	compose := height - px(106)
	moveControl(chat.transcript, x+px(13), px(162), inner-px(26), compose-px(172))
	introTop := px(227) + max(0, (compose-px(365))/7)
	moveControl(chat.intro, x+px(16), introTop, inner-px(32), px(40))
	moveControl(chat.introNote, x+px(16), introTop+px(43), inner-px(32), px(25))
	starterWidth := min(px(245), (inner-px(56))/2)
	for i, h := range chat.suggestions {
		left := x + (inner-2*starterWidth-px(12))/2 + i%2*(starterWidth+px(12))
		moveControl(h, left, introTop+px(75+i/2*57), starterWidth, px(50))
	}
	fieldLeft := x + px(16)
	moveControl(chat.prompt, fieldLeft+px(11), compose+px(9), inner-px(155), px(43))
	moveControl(chat.send, x+inner-px(105), compose+px(13), px(78), px(34))
	moveControl(chat.status, fieldLeft+px(22), compose+px(68), inner-px(56), px(22))
}

func (ui *workspaceUI) centered(width, maxWidth int) (x, inner int) {
	margin := ui.px(27)
	if width < ui.px(590) {
		margin = ui.px(18)
	}
	inner = max(0, min(ui.px(maxWidth), width-2*margin))
	return (width - inner) / 2, inner
}

func (ui *workspaceUI) panel(dc uintptr, x, y, width, height int) {
	if width < 2 || height < 2 {
		return
	}
	if ui.liveLayout {
		drawResizeCard(dc, materialRect(x, y, width, height), colorPaper, ui.scale)
		return
	}
	sketchPanel(dc, materialRect(x, y, width, height), ui.scale)
}

func (ui *workspaceUI) paintChat(dc uintptr, width, height int) {
	x, inner := ui.centered(width, 820)
	px := ui.px
	ui.panel(dc, x, px(100), inner, px(54))
	compose := height - px(106)
	ui.paintField(dc, ui.chat.prompt, materialRect(x+px(16), compose, inner-px(32), px(60)))
	sketchTape(dc, x+px(36), compose-px(4), px(45), px(9), ui.scale)
	if len(ui.chat.turns) == 0 && ui.chat.pending.Question == "" {
		y := px(185) + max(0, (compose-px(365))/7)
		l := x + (inner-px(39))/2
		box := materialRect(l, y-px(2), px(39), px(33))
		sketchHatch(dc, box, colorSage, ui.scale, 0, 51)
		paintGlyph(dc, l+px(7), y+px(2), px(24), colorInk, glyphChat)
	}
}

func (ui *workspaceUI) chatActivityRect() [4]int32 {
	w, h := clientSize(ui.body)
	x, _ := ui.centered(w, 820)
	return materialRect(x+ui.px(17), h-ui.px(31), ui.px(22), ui.px(13))
}

func (ui *workspaceUI) initSettings() {
	form := &ui.settings
	form.modelReplies = make(chan modelDiscoveryReply, 1)
	ui.loadModelSettings()
	form.title = ui.label(pageSettings, "设置", false, true)
	form.subtitle = ui.label(pageSettings, "启动、手绘动效和 AI 模型", true, false)
	if ui.startupOption {
		form.startupLabel = ui.label(pageSettings, "登录 Windows 时启动", false, false)
		form.startup = ui.control(ui.body, "Button", "登录 Windows 时启动", wsTabStop|3, settingsStartupID, ui.font)
		form.startupNote = ui.label(pageSettings, "登录后静默记录，主窗口从托盘打开。", true, false)
		ui.groups[pageSettings] = append(ui.groups[pageSettings], form.startup)
		for _, h := range []uintptr{form.startupLabel, form.startup, form.startupNote} {
			ui.whiteLabels[h] = true
		}
	}
	form.appearanceLabel = ui.label(pageSettings, "手绘煮线动效", false, false)
	form.appearanceNote = ui.label(pageSettings, "关闭后使用静态手绘界面。", true, false)
	form.motion = ui.action(pageSettings, "手绘煮线动效", settingsMotionID, false)
	if !pencilMotionOff {
		sendMessage.Call(form.motion, 0x00f1, 1, 0)
	}
	ui.whiteLabels[form.appearanceLabel], ui.whiteLabels[form.appearanceNote] = true, true
	sendMessage.Call(form.appearanceLabel, wmSetFont, ui.strong, 0)
	form.section = ui.label(pageSettings, "AI 模型", false, false)
	sendMessage.Call(form.section, wmSetFont, ui.strong, 0)
	sendMessage.Call(form.startupLabel, wmSetFont, ui.strong, 0)
	form.note = ui.label(pageSettings, "密钥加密保存在本机。本机模型无需密钥时可留空。", true, false)
	form.status = ui.label(pageSettings, "", true, false)
	form.save = ui.action(pageSettings, "保存设置", settingsSaveID, true)
	form.modelSelect = ui.action(pageSettings, "选择 ▾", settingsModelID, false)
	const edit = 0x0080
	values := [...]string{form.config.Address, form.config.Model, form.config.Key}
	limits := [...]uintptr{2048, 256, 4096}
	for i, text := range []string{"接口地址", "模型名称", "API 密钥"} {
		form.labels[i] = ui.label(pageSettings, text, false, false)
		style := uintptr(edit)
		if i == 2 {
			style |= 0x0020 // ES_PASSWORD
		}
		form.fields[i] = ui.edit(pageSettings, "Edit", style, 410+uintptr(i), limits[i])
		setControlText(form.fields[i], values[i])
	}
	for _, h := range append([]uintptr{form.section, form.note}, form.labels[:]...) {
		ui.whiteLabels[h] = true
	}
	if form.err != nil {
		setControlText(form.status, form.err.Error())
	}
}

func (ui *workspaceUI) changeDrawingMotion() {
	next := "off"
	if pencilMotionOff {
		next = "on"
	}
	if err := os.WriteFile(motionPreference(ui.database), []byte(next), 0600); err != nil {
		setControlText(ui.settings.status, "动效设置保存失败。")
		return
	}
	pencilMotionOff = next == "off"
	mark := uintptr(1)
	if pencilMotionOff {
		mark = 0
	}
	sendMessage.Call(ui.settings.motion, 0x00f1, mark, 0)
	ui.onDrawingPreference(true)
	invalidateRect.Call(ui.sidebar, 0, 0)
	for _, button := range ui.nav {
		invalidateRect.Call(button, 0, 0)
	}
	setControlText(ui.settings.status, "")
}

func (ui *workspaceUI) loadModelSettings() {
	if !ui.settings.loaded {
		ui.settings.config, ui.settings.err = loadAISettings(aiSettingsPath(ui.database))
		ui.settings.config = ui.settings.config.normalized()
		ui.settings.loaded = true
	}
}

func (ui *workspaceUI) refreshStartup() {
	if ui.settings.startup == 0 {
		return
	}
	manager, err := currentStartupManager()
	var state startupState
	if err == nil {
		state, err = manager.state()
	}
	if err != nil {
		setControlText(ui.settings.startupNote, "无法读取 Windows 的登录启动设置。")
		return
	}
	var mark uintptr
	if state.enabled {
		mark = 1
	}
	sendMessage.Call(ui.settings.startup, 0x00F1, mark, 0) // BM_SETCHECK
	setControlText(ui.settings.startupNote, state.note)
}

func (ui *workspaceUI) changeStartup() {
	if ui.settings.startup == 0 {
		return
	}
	mark, _, _ := sendMessage.Call(ui.settings.startup, 0x00F0, 0, 0) // BM_GETCHECK
	if err := setStartup(mark != 1); err != nil {
		ui.refreshStartup()
		setControlText(ui.settings.startupNote, "无法保存登录启动设置。")
		return
	}
	ui.refreshStartup()
}

func (ui *workspaceUI) layoutSettings(width int) {
	f := &ui.settings
	x, inner := ui.settingsBody(width)
	px := ui.px
	l, r := x+px(19), x+inner-px(19)
	moveControl(f.title, x, px(25), min(inner, px(172)), px(42))
	moveControl(f.subtitle, x, px(65), min(inner, px(235)), px(25))
	toggleLabelWidth := inner - px(152)
	if ui.startupOption {
		moveControl(f.startupLabel, l, px(105), toggleLabelWidth, px(23))
		moveControl(f.startupNote, l, px(130), inner-px(208), px(22))
		moveControl(f.startup, r-px(102), px(108), px(102), px(35))
	}
	motionY := ui.settingsMotionTop()
	moveControl(f.appearanceLabel, l, px(motionY), toggleLabelWidth, px(23))
	moveControl(f.appearanceNote, l, px(motionY+25), inner-px(208), px(22))
	moveControl(f.motion, r-px(102), px(motionY+3), px(102), px(35))
	y := ui.settingsModelTop()
	moveControl(f.section, l, px(y+16), inner-px(45), px(25))
	labelSpace := min(px(166), inner/4)
	for i := range f.fields {
		row := y + 49 + 48*i
		moveControl(f.labels[i], l, px(row+8), labelSpace-px(12), px(22))
		width := r - l - labelSpace - px(19)
		if i == 1 {
			width -= px(84)
			moveControl(f.modelSelect, r-px(77), px(row+4), px(70), px(28))
		}
		moveControl(f.fields[i], l+labelSpace+px(10), px(row+8), width, px(22))
	}
	moveControl(f.note, l, px(y+191), inner-px(37), px(25))
	moveControl(f.save, r-px(107), px(y+229), px(107), px(35))
	moveControl(f.status, x, px(y+266), inner, px(23))
}

func (ui *workspaceUI) paintSettings(dc uintptr, width int) {
	x, inner := ui.settingsBody(width)
	px := ui.px
	y := ui.settingsModelTop()
	ui.panel(dc, x, px(93), inner, px(y-110))
	if ui.startupOption {
		left, right, line := int32(x+px(17)), int32(x+inner-px(17)), int32(px(158))
		pencilSegment(dc, pencilPoint{left, line}, pencilPoint{right, line}, colorBorder, ui.scale, 4)
	}
	ui.panel(dc, x, px(y), inner, px(222))
	labelSpace := min(px(166), inner/4)
	for i, h := range ui.settings.fields {
		row := y + 49 + 48*i
		ui.paintField(dc, h, materialRect(x+px(19)+labelSpace, px(row), inner-px(38)-labelSpace, px(37)))
	}
}

func (ui *workspaceUI) settingsBody(width int) (int, int) {
	return ui.centered(width, 960)
}

func (ui *workspaceUI) paintField(dc, h uintptr, rect [4]int32) {
	line := uintptr(colorMuted)
	focus, _, _ := getFocus.Call()
	if focus == h {
		line = colorInk
	}
	if ui.liveLayout {
		drawResizeCard(dc, rect, colorField, ui.scale)
	} else {
		markerSurface(dc, rect, ui.scale, 5, 0, colorField, 0, 1.1, false)
	}
	rule := pencilMix(colorField, colorMuted, 38)
	pencilSegment(dc, pencilPoint{rect[0] + int32(ui.px(6)), rect[1] + 2}, pencilPoint{rect[2] - int32(ui.px(7)), rect[1] + 3}, rule, ui.scale, 4)
	if focus == h {
		y := rect[3] - int32(ui.px(4))
		pencilSegment(dc, pencilPoint{rect[0] + int32(ui.px(6)), y}, pencilPoint{rect[2] - int32(ui.px(7)), y}, line, ui.scale, 7)
	}
}

func (ui *workspaceUI) settingsModelTop() int {
	if ui.startupOption {
		return 232
	}
	return 169
}

func (ui *workspaceUI) settingsMotionTop() int {
	if ui.startupOption {
		return 165
	}
	return 105
}

func (ui *workspaceUI) refreshFieldOutline(field uintptr) {
	var r [4]int32
	drawingWindowRect.Call(field, uintptr(unsafe.Pointer(&r)))
	drawingMapPoints.Call(0, ui.body, uintptr(unsafe.Pointer(&r)), 2)
	for i := range 2 {
		r[i] -= int32(ui.px(12))
		r[i+2] += int32(ui.px(12))
	}
	if field == ui.chat.prompt {
		r[2] += int32(ui.px(124))
	}
	invalidateDrawing(ui.body, r)
}

func (ui *workspaceUI) chooseModel() {
	form := &ui.settings
	if form.modelLoading {
		return
	}
	config := aiConfig{Address: strings.TrimSpace(controlText(form.fields[0])), Key: strings.TrimSpace(controlText(form.fields[2]))}
	endpoint, err := config.serviceEndpoint("/models")
	if err != nil {
		setControlText(form.status, err.Error())
		return
	}
	form.modelLoading = true
	enableWindow.Call(form.modelSelect, 0)
	setControlText(form.status, "正在向接口获取模型列表…")
	ctx, body, replies := ui.ctx, ui.body, form.modelReplies
	go func() {
		models, err := discoverAIModels(ctx, endpoint, config)
		replies <- modelDiscoveryReply{config.Address, sha256.Sum256([]byte(config.Key)), models, err}
		postMessage.Call(body, workspaceModels, 0, 0)
	}()
}

func (ui *workspaceUI) receiveModels() {
	form := &ui.settings
	select {
	case reply := <-form.modelReplies:
		form.modelLoading = false
		enableWindow.Call(form.modelSelect, 1)
		if ui.suspended || ui.page != pageSettings {
			setControlText(form.status, "")
			return
		}
		if reply.address != strings.TrimSpace(controlText(form.fields[0])) ||
			reply.key != sha256.Sum256([]byte(strings.TrimSpace(controlText(form.fields[2])))) {
			setControlText(form.status, "接口配置已变化，请重新获取模型列表。")
			return
		}
		if reply.err != nil {
			setControlText(form.status, reply.err.Error())
			return
		}
		if len(reply.models) == 0 {
			setControlText(form.status, "此接口未返回可用模型，可手动输入模型 ID。")
			return
		}
		aliases := deepSeekModelAliases(reply.address, reply.models)
		message := fmt.Sprintf("接口返回 %d 个模型。", len(reply.models))
		if len(aliases) > 0 {
			message = fmt.Sprintf("接口返回 %d 个模型，另有 %d 个官方兼容 ID。", len(reply.models), len(aliases))
		}
		setControlText(form.status, message)
		ui.showModelMenu(reply.models, aliases)
	default:
	}
}

func (ui *workspaceUI) showModelMenu(models, aliases []aiModel) {
	form := &ui.settings
	current := controlText(form.fields[1])
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		setKeyboardFocus.Call(form.fields[1])
		return
	}
	defer destroyMenu.Call(menu)
	entries := append(models, aliases...)
	add := func(id, flags uintptr, name string) {
		text, _ := syscall.UTF16PtrFromString(name)
		appendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(text)))
		runtime.KeepAlive(text)
	}
	for i, model := range entries {
		if i == len(models) {
			appendMenu.Call(menu, 0x0800, 0, 0)
		}
		var flags uintptr
		if current == model.ID {
			flags = 8 // MF_CHECKED
		}
		label := model.ID
		if model.Name != "" && !strings.EqualFold(model.Name, model.ID) && !strings.ContainsRune(model.Name, 0) {
			label = model.Name + "  ·  " + model.ID
		}
		add(uintptr(i+1), flags, strings.ReplaceAll(label, "&", "&&"))
	}
	if len(entries) > 0 {
		appendMenu.Call(menu, 0x0800, 0, 0) // MF_SEPARATOR
	}
	add(uintptr(len(entries)+1), 0, "手动输入模型 ID")
	var position [4]int32
	drawingWindowRect.Call(form.modelSelect, uintptr(unsafe.Pointer(&position)))
	const anchoredMenu = 0x418a // NOANIMATION | RETURNCMD | NONOTIFY | RIGHTALIGN | RIGHTBUTTON
	choice, _, _ := trackPopupMenu.Call(menu, anchoredMenu, uintptr(position[2]), uintptr(position[3]), 0, ui.host, 0)
	if choice > 0 && choice <= uintptr(len(entries)) {
		setControlText(form.fields[1], entries[choice-1].ID)
		setControlText(form.status, "已选择模型，点「保存设置」应用。")
	} else if choice == uintptr(len(entries)+1) {
		setKeyboardFocus.Call(form.fields[1])
		sendMessage.Call(form.fields[1], 0x00b1, 0, ^uintptr(0)) // EM_SETSEL
	}
}

func (ui *workspaceUI) saveSettings() {
	form := &ui.settings
	config := (aiConfig{
		Address: strings.TrimSpace(controlText(form.fields[0])),
		Model:   strings.TrimSpace(controlText(form.fields[1])),
		Key:     strings.TrimSpace(controlText(form.fields[2])),
	}).normalized()
	if _, err := config.endpoint(); err != nil {
		setControlText(form.status, err.Error())
		return
	}
	if err := saveAISettings(aiSettingsPath(ui.database), config); err != nil {
		setControlText(form.status, "保存失败，请稍后重试。")
		return
	}
	form.config, form.err = config, nil
	setControlText(form.fields[1], config.Model)
	setControlText(form.status, "已保存。")
	ui.updateChatStatus("")
}

func (ui *workspaceUI) sendChat() {
	chat := &ui.chat
	if chat.cancel != nil {
		chat.cancel()
		setControlText(chat.status, "正在取消…")
		return
	}
	question := strings.TrimSpace(controlText(chat.prompt))
	if question == "" {
		setKeyboardFocus.Call(chat.prompt)
		return
	}
	ui.loadModelSettings()
	config := ui.settings.config
	if _, err := config.endpoint(); err != nil || ui.settings.err != nil {
		ui.navigate(pageSettings)
		setControlText(ui.settings.status, "保存模型设置后，回到「AI 对话」发送刚才的问题。")
		return
	}
	span := chat.picker.span
	turn := aiTurn{Range: modelRangeKey(span.unit(), span.Start), DateLabel: span.caption(),
		Address: config.Address, Model: config.Model, Question: question}
	ctx, cancel := context.WithCancel(ui.ctx)
	chat.cancel, chat.pending = cancel, turn
	setControlText(chat.prompt, "")
	enableWindow.Call(chat.prompt, 0)
	enableWindow.Call(chat.newChat, 0)
	enableWindow.Call(chat.historyButton, 0)
	setControlText(chat.send, "取消")
	ui.updateChatStatus("正在读取用量并等待回答…")
	ui.renderChat()
	turns := append([]aiTurn(nil), chat.turns...)
	archive := append([]aiTurn(nil), chat.archive...)
	database, body, replies := ui.database, ui.body, chat.replies
	go func() {
		var compacted bool
		report, err := queryUsageRange(database, time.Now(), span)
		if err != nil {
			err = errors.New("用量读取失败，请重试。")
		} else {
			turn.Answer, compacted, err = askUsageModelWithArchive(ctx, config, report, archive, turns, question)
		}
		replies <- aiReply{turn: turn, compacted: compacted, err: err}
		postMessage.Call(body, workspaceReply, 0, 0)
	}()
}

func (ui *workspaceUI) newChat() {
	chat := &ui.chat
	if chat.cancel != nil || (len(chat.turns) == 0 && controlText(chat.prompt) == "") {
		return
	}
	if !ui.persistChat() {
		return
	}
	chat.history.Active = ""
	chat.archive, chat.turns, chat.notes = nil, nil, nil
	setControlText(chat.prompt, "")
	setControlText(chat.transcript, "")
	if err := saveChatHistory(chatHistoryPath(ui.database), chat.history); err != nil {
		ui.updateChatStatus("新对话已打开，历史对话暂时无法写入磁盘。")
	}
	ui.updateChatStatus("")
	ui.renderChat()
	setKeyboardFocus.Call(chat.prompt)
}

func (ui *workspaceUI) updateChatStatus(message string) {
	if ui.chat.status == 0 {
		return
	}
	if message == "" {
		if ui.chat.cancel != nil {
			return
		}
		ui.loadModelSettings()
		if _, err := ui.settings.config.endpoint(); err != nil || ui.settings.err != nil {
			message = "首次使用，请在「设置」里连接你的 AI 模型。"
		} else {
			message = "Ctrl + Enter 发送"
		}
	}
	setControlText(ui.chat.status, message)
}

func (ui *workspaceUI) receiveChat() {
	chat := &ui.chat
	select {
	case reply := <-chat.replies:
		chat.cancel()
		chat.cancel, chat.pending = nil, aiTurn{}
		invalidateDrawing(ui.body, ui.chatActivityRect())
		enableWindow.Call(chat.prompt, 1)
		enableWindow.Call(chat.newChat, 1)
		enableWindow.Call(chat.historyButton, 1)
		setControlText(chat.send, "发送")
		switch {
		case errors.Is(reply.err, context.Canceled):
			ui.updateChatStatus("已取消发送。")
			setControlText(chat.prompt, reply.turn.Question)
		case reply.err != nil:
			ui.updateChatStatus(reply.err.Error())
			setControlText(chat.prompt, reply.turn.Question)
		default:
			for i := range chat.history.Sessions {
				if chat.history.Sessions[i].ID == chat.history.Active {
					chat.history.Sessions[i].Turns = append(chat.history.Sessions[i].Turns, reply.turn)
					break
				}
			}
			chat.turns = append(chat.turns, reply.turn)
			if len(chat.turns) > 30 {
				chat.archive = append(chat.archive, archiveAITurn(chat.turns[0]))
				if len(chat.archive) > aiArchiveLimit {
					chat.archive[0] = aiTurn{}
					chat.archive = chat.archive[1:]
				}
				chat.turns[0] = aiTurn{}
				chat.turns = chat.turns[1:]
			}
			if reply.compacted {
				ui.updateChatStatus("较早对话已在本地压缩 · Ctrl + Enter 发送")
			} else {
				ui.updateChatStatus("")
			}
			ui.persistChat()
		}
		ui.renderChat()
		if ui.page == pageChat && !ui.suspended && controlText(chat.prompt) == "" {
			setKeyboardFocus.Call(chat.prompt)
		}
	default:
	}
}

func (ui *workspaceUI) renderChat() {
	if ui.page != pageChat || ui.suspended {
		return
	}
	chat := &ui.chat
	ui.renderPicker(&chat.picker)
	empty := len(chat.turns) == 0 && chat.pending.Question == ""
	if empty != ui.muralChatEmpty {
		invalidateRect.Call(ui.body, 0, 0)
	}
	for _, h := range append([]uintptr{chat.intro, chat.introNote}, chat.suggestions[:]...) {
		setControlVisible(h, empty)
	}
	setControlVisible(chat.transcript, !empty)
	if controlText(chat.status) == "" {
		ui.updateChatStatus("")
	}
	if empty {
		invalidateRect.Call(ui.body, 0, 0)
		return
	}
	var doc strings.Builder
	doc.WriteString(`{\rtf1\ansi\uc1\deff0{\fonttbl{\f0 `)
	writeRTF(&doc, paperFaces.body)
	doc.WriteString(`;}}{\colortbl ;\red29\green24\blue21;\red75\green67\blue59;}\f0 `)
	chat.notes = chat.notes[:0]
	position := 0
	message := func(right bool, label, body string) {
		doc.WriteString(`\pard\ql\li390\ri1150`)
		if right {
			doc.WriteString(`\pard\ql\li1150\ri390`)
		}
		doc.WriteString(`\sb200\sa280\cf2\fs20\b `)
		writeRTF(&doc, label)
		doc.WriteString(`\line\cf1\fs23 `)
		writeRTF(&doc, body)
		doc.WriteString(`\par `)
		length := len(utf16.Encode([]rune(label))) + 1 + len(utf16.Encode([]rune(strings.ReplaceAll(body, "\r\n", "\n"))))
		chat.notes = append(chat.notes, transcriptNote{position, position + max(0, length-1), right})
		position += length + 1
	}
	for _, turn := range chat.turns {
		message(true, "你 · "+turn.DateLabel, turn.Question)
		message(false, "用量助手", turn.Answer)
	}
	if chat.pending.Question != "" {
		message(true, "你 · "+chat.pending.DateLabel, chat.pending.Question)
		message(false, "用量助手", "正在整理这段时间的用量…")
	}
	doc.WriteByte('}')
	text := append([]byte(doc.String()), 0)
	settings := [2]uint32{0, 0}
	sendMessage.Call(chat.transcript, 0x0461, uintptr(unsafe.Pointer(&settings)), uintptr(unsafe.Pointer(&text[0])))
	runtime.KeepAlive(text)
	setTranscriptFace(chat.transcript)
	sendMessage.Call(chat.transcript, 0x0115, 7, 0) // WM_VSCROLL, SB_BOTTOM
}

func writeRTF(doc *strings.Builder, text string) {
	for _, char := range utf16.Encode([]rune(strings.ReplaceAll(text, "\r\n", "\n"))) {
		switch char {
		case '\\', '{', '}':
			doc.WriteByte('\\')
			doc.WriteByte(byte(char))
		case '\n', '\r':
			doc.WriteString(`\line `)
		case '\t':
			doc.WriteString(`\tab `)
		default:
			if char >= ' ' && char < 127 {
				doc.WriteByte(byte(char))
			} else if char >= 127 {
				fmt.Fprintf(doc, "\\u%d?", int16(char))
			}
		}
	}
}
