package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestDiscoverAIModelsListsAllAvailablePages(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Errorf("unexpected models request: %s %s", r.Method, r.URL.RequestURI())
		}
		cursor := r.URL.Query().Get("after")
		requests = append(requests, cursor)
		if cursor == "" {
			fmt.Fprint(w, `{"data":[{"id":"beta","name":"Beta"},{"id":"alpha"},{"id":"delta"}],"has_more":true,"last_id":"delta"}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"delta"},{"id":"epsilon"},{"id":"gamma"},{"id":"zeta"}]}`)
	}))
	defer server.Close()
	config := aiConfig{Address: server.URL + "/v1/chat/completions", Key: "fixture-key"}
	endpoint, err := config.serviceEndpoint("/models")
	if err != nil {
		t.Fatal(err)
	}
	models, err := discoverAIModels(context.Background(), endpoint, config)
	want := []aiModel{{ID: "alpha"}, {ID: "beta", Name: "Beta"}, {ID: "delta"}, {ID: "epsilon"}, {ID: "gamma"}, {ID: "zeta"}}
	if err != nil || !reflect.DeepEqual(models, want) || !reflect.DeepEqual(requests, []string{"", "delta"}) {
		t.Fatalf("models = %+v, cursors = %v, err = %v", models, requests, err)
	}
	deepSeek := aiConfig{Address: "https://api.deepseek.com", Key: "fixture-key"}
	if got, err := deepSeek.serviceEndpoint("/models"); err != nil || got != "https://api.deepseek.com/models" {
		t.Fatalf("DeepSeek model catalog endpoint = %q, %v", got, err)
	}
}

func TestDeepSeekCatalogAddsOnlyDocumentedCompatibilityIDs(t *testing.T) {
	catalog := []aiModel{{ID: deepSeekModel}, {ID: "deepseek-v4-pro"}}
	const official = "https://api.deepseek.com/v1"
	want := []aiModel{{ID: deepSeekLegacyFlash, Name: "Flash 兼容 ID"}, {ID: deepSeekLegacyVision, Name: "Flash 兼容 ID"}}
	if got := deepSeekModelAliases(official, catalog); !reflect.DeepEqual(got, want) {
		t.Fatalf("aliases = %+v", got)
	}
	if got := deepSeekModelAliases(official, append(catalog, want[0])); !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("duplicate aliases = %+v", got)
	}
	if got := deepSeekModelAliases("https://other.example/v1", catalog); len(got) != 0 {
		t.Fatalf("aliases on another provider = %+v", got)
	}
}

type fixtureModelTransport func(*http.Request) (*http.Response, error)

func (transport fixtureModelTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestDeepSeekDisplayNameResolvesToOfficialChatModel(t *testing.T) {
	previous := aiHTTPClient
	t.Cleanup(func() { aiHTTPClient = previous })
	aiHTTPClient = &http.Client{Transport: fixtureModelTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "https://api.deepseek.com/chat/completions" || request.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("expected the official DeepSeek Chat Completions endpoint and test authorization")
		}
		var body struct {
			Model    string
			Messages []aiMessage
			Thinking struct{ Type string }
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body.Model != "deepseek-flash" || body.Thinking.Type != "disabled" || len(body.Messages) != 3 ||
			!strings.Contains(body.Messages[1].Content, `"period":"week"`) || body.Messages[2].Content != "我最常用哪些软件？" {
			t.Errorf("unexpected DeepSeek request: %+v", body)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"根据这周的记录，最常用的是浏览器。"}}]}`))}, nil
	})}
	config := aiConfig{Address: "https://api.deepseek.com", Model: "DeepSeek", Key: "fixture-key"}
	if other := (aiConfig{Address: "https://another.example", Model: "DeepSeek"}).normalized(); other.Model != "DeepSeek" {
		t.Fatal("preserve the exact model name on custom providers")
	}
	got, err := askUsageModel(context.Background(), config, rangeUsageReport{Period: "week"}, nil, "我最常用哪些软件？")
	if err != nil || got != "根据这周的记录，最常用的是浏览器。" {
		t.Fatalf("unexpected answer or error: %q, %v", got, err)
	}
}

func TestAskUsageModelSendsSelectedMonthAndRelatedTurns(t *testing.T) {
	const fixtureKey = "fixture-test-credential"
	const answer = "根据 12 月的采集，前台时长为 1200 秒。"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Model    string      `json:"model"`
			Messages []aiMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Errorf("decode model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+fixtureKey {
			t.Error("expected a POST to the Chat Completions endpoint with the test credential")
		}
		if input.Model != "fixture-model" || len(input.Messages) != 5 {
			t.Errorf("unexpected model or number of messages: %q, %d", input.Model, len(input.Messages))
		} else {
			stats := input.Messages[1].Content
			if !strings.Contains(stats, `"period":"month"`) || !strings.Contains(stats, `"from":"2026-12-01`) || !strings.Contains(stats, `"foreground_seconds":1200`) {
				t.Error("expected selected month's usage in the prompt")
			}
			if input.Messages[2].Content != "第一问" || input.Messages[3].Content != "第一答" || input.Messages[4].Content != "这个月前台用了多久？" {
				t.Error("expected only related turns before the new question")
			}
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, answer)
	}))
	defer server.Close()

	config := aiConfig{Address: server.URL, Model: "fixture-model", Key: fixtureKey}
	report := rangeUsageReport{Period: "month", From: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		usageBreakdown: usageBreakdown{Totals: monthTotals{ForegroundSeconds: 1200}}}
	turns := []aiTurn{
		{Range: "month/2026-11-01", Address: config.Address, Model: config.Model, Question: "另一个月"},
		{Range: "day/2026-12-01", Address: config.Address, Model: config.Model, Question: "另一个范围"},
		{Range: "month/2026-12-01", Address: "http://localhost:1234", Model: config.Model, Question: "另一个接口"},
		{Range: "month/2026-12-01", Address: config.Address, Model: config.Model, Question: "第一问", Answer: "第一答"},
	}
	got, err := askUsageModel(context.Background(), config, report, turns, "这个月前台用了多久？")
	if err != nil || got != answer {
		t.Fatalf("model reply = %q, %v", got, err)
	}
}

func TestLongChatCompactsAndRetriesOnProviderContextLimit(t *testing.T) {
	var requests [][]aiMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Messages []aiMessage }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Errorf("decode model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests = append(requests, input.Messages)
		if len(requests) == 1 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"code":"context_length_exceeded"}}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"保留星河绘图的约定。"}}]}`)
	}))
	defer server.Close()
	config := aiConfig{Address: server.URL, Model: "fixture-model"}
	report := rangeUsageReport{Period: "month", From: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	scope := aiTurn{Range: modelRangeKey(report.Period, report.From), Address: config.Address, Model: config.Model}
	first := scope
	first.Question, first.Answer = "星河绘图归到创作类", "记住星河绘图归到创作类。"
	foreign := first
	foreign.Range, foreign.Answer = "month/2026-11-01", "其他月份的测试文本"
	archive := []aiTurn{archiveAITurn(first), foreign}
	var turns []aiTurn
	for i := range 14 {
		turn := scope
		turn.Question, turn.Answer = fmt.Sprintf("问题 %d", i), fmt.Sprintf("回答 %d", i)
		turns = append(turns, turn)
	}
	question := "继续按星河绘图的归类总结"
	answer, compacted, err := askUsageModelWithArchive(context.Background(), config, report, archive, turns, question)
	if err != nil || answer != "保留星河绘图的约定。" || !compacted || len(requests) != 2 {
		t.Fatalf("answer = %q, compacted = %v, requests = %d, error = %v", answer, compacted, len(requests), err)
	}
	if len(requests[1]) >= len(requests[0]) || requests[0][1] != requests[1][1] {
		t.Fatal("retry must shorten history and keep identical usage data")
	}
	for _, messages := range requests {
		if !strings.Contains(messages[2].Content, first.Answer) || strings.Contains(messages[2].Content, foreign.Answer) ||
			messages[len(messages)-2].Content != "回答 13" || messages[len(messages)-1].Content != question {
			t.Fatalf("request lost context or scope: %+v", messages[2:])
		}
	}
	long := scope
	long.Question, long.Answer = "结合最新数据", strings.Repeat("早期重点🎨", 1700)+"最后约定"
	scope.Question = question
	history, shortened := selectAIContext(nil, []aiTurn{long}, scope, smallAIContext)
	if !shortened || len(history) != 2 || !utf8.ValidString(history[1].Content) ||
		len(history[0].Content)+len(history[1].Content) > smallAIContext.recentBytes || !strings.HasSuffix(history[1].Content, "最后约定") {
		t.Fatalf("oversized reply was not shortened safely, compacted = %v, messages = %d", shortened, len(history))
	}
}

func TestSaveAISettingsProtectsKeyAndCanReplaceIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile", "ai-settings.json")
	config := aiConfig{Address: "http://localhost:12345/v1", Model: "fixture-model", Key: "fixture-test-credential"}
	if err := saveAISettings(path, config); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(config.Key)) || !bytes.Contains(raw, []byte(`"protected_key"`)) {
		t.Fatal("expected encrypted credential in settings")
	}
	if got, err := loadAISettings(path); err != nil || got != config {
		t.Fatal("saved settings failed to round-trip")
	}
	config.Key = ""
	if err := saveAISettings(path, config); err != nil {
		t.Fatal(err)
	}
	if got, err := loadAISettings(path); err != nil || got != config {
		t.Fatal("clearing the saved key failed")
	}
}
