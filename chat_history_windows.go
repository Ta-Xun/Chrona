package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type chatSession struct {
	ID      string
	Updated time.Time
	Draft   string
	Span    usageReportRange
	Turns   []aiTurn
}

type chatHistory struct {
	Version  int
	Active   string
	Sessions []chatSession
}

func chatHistoryPath(database string) string {
	return filepath.Join(filepath.Dir(database), "chat-history.dat")
}

func loadChatHistory(path string) (chatHistory, error) {
	history := chatHistory{Version: 1}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return history, nil
	}
	if err != nil {
		return history, err
	}
	plain, err := windowsKey(unprotectKey, raw)
	if err != nil {
		return history, err
	}
	defer clear(plain)
	if err = json.Unmarshal(plain, &history); err != nil {
		return history, err
	}
	if history.Version != 1 {
		return history, errors.New("历史对话文件版本无法识别")
	}
	return history, nil
}

func saveChatHistory(path string, history chatHistory) error {
	plain, err := json.Marshal(history)
	if err != nil {
		return err
	}
	defer clear(plain)
	protected, err := windowsKey(protectKey, plain)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".chat-history-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(protected)
	if err = errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (ui *workspaceUI) persistChat() bool {
	chat := &ui.chat
	if chat.historyErr != nil {
		ui.updateChatStatus("历史对话无法读取，请保留 chat-history.dat 文件以便恢复。")
		return false
	}
	var session *chatSession
	for i := range chat.history.Sessions {
		if chat.history.Sessions[i].ID == chat.history.Active {
			session = &chat.history.Sessions[i]
			break
		}
	}
	draft := controlText(chat.prompt)
	if session == nil {
		if len(chat.turns) == 0 && draft == "" {
			return true
		}
		chat.history.Active = fmt.Sprintf("%d", time.Now().UnixNano())
		chat.history.Sessions = append(chat.history.Sessions, chatSession{ID: chat.history.Active, Turns: append([]aiTurn(nil), chat.turns...)})
		session = &chat.history.Sessions[len(chat.history.Sessions)-1]
	}
	session.Draft, session.Span = draft, chat.picker.span
	session.Updated = time.Now()
	if err := saveChatHistory(chatHistoryPath(ui.database), chat.history); err != nil {
		ui.updateChatStatus("历史对话保存失败，本次对话仍保留在窗口中。")
		return false
	}
	return true
}

func (ui *workspaceUI) restoreChat(session chatSession) {
	chat := &ui.chat
	chat.history.Active = session.ID
	chat.turns, chat.archive, chat.notes = append([]aiTurn(nil), session.Turns...), nil, nil
	chat.picker.span = session.Span
	setControlText(chat.prompt, session.Draft)
	if ui.page == pageChat {
		ui.renderChat()
	}
}

func (ui *workspaceUI) showChatHistory() {
	chat := &ui.chat
	if chat.cancel != nil || !ui.persistChat() {
		return
	}
	if len(chat.history.Sessions) == 0 {
		ui.updateChatStatus("还没有历史对话，发送消息后会自动保存在本机。")
		return
	}
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	for i := len(chat.history.Sessions) - 1; i >= 0; i-- {
		s := chat.history.Sessions[i]
		title := s.Draft
		if len(s.Turns) > 0 {
			title = s.Turns[0].Question
		}
		title = strings.Join(strings.Fields(title), " ")
		runes := []rune(title)
		if len(runes) > 24 {
			title = string(runes[:24]) + "…"
		}
		label := s.Updated.Local().Format("01-02 15:04") + "  " + title
		text, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(label, "&", "&&"))
		flags := uintptr(0)
		if s.ID == chat.history.Active {
			flags = 8
		}
		appendMenu.Call(menu, flags, uintptr(i+1), uintptr(unsafe.Pointer(text)))
		runtime.KeepAlive(text)
	}
	var r [4]int32
	drawingWindowRect.Call(chat.historyButton, uintptr(unsafe.Pointer(&r[0])))
	setForeground.Call(ui.host)
	choice, _, _ := trackPopupMenu.Call(menu, 0x418a, uintptr(r[2]), uintptr(r[3]), 0, ui.host, 0)
	if choice > 0 && choice <= uintptr(len(chat.history.Sessions)) {
		ui.restoreChat(chat.history.Sessions[choice-1])
		ui.updateChatStatus("")
		ui.persistChat()
	}
}
