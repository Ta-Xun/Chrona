package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestChatHistoryPersistsIndependentConversationsEncrypted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile", "chat-history.dat")
	date := time.Date(2026, 12, 7, 16, 10, 0, 0, time.UTC)
	span := newUsageReportRange(periodMonth, date)
	history := chatHistory{Version: 1, Active: "second", Sessions: []chatSession{
		{ID: "first", Updated: date, Span: span, Turns: []aiTurn{{Range: "month/2026-12-01", Question: "私人对话甲", Answer: "分析甲"}}},
		{ID: "second", Updated: date.Add(time.Minute), Span: span, Draft: "待发送的问题", Turns: []aiTurn{{Question: "私人对话乙", Answer: "分析乙"}}},
	}}
	if err := saveChatHistory(path, history); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("私人对话")) {
		t.Fatal("history should be Windows-encrypted", err)
	}
	got, err := loadChatHistory(path)
	if err != nil || !reflect.DeepEqual(got, history) {
		t.Fatalf("reopened history = %+v, error = %v", got, err)
	}
	history.Active = "first"
	if err := saveChatHistory(path, history); err != nil {
		t.Fatal(err)
	}
	got, err = loadChatHistory(path)
	if err != nil || !reflect.DeepEqual(got, history) {
		t.Fatalf("updated history = %+v, error = %v", got, err)
	}
}
