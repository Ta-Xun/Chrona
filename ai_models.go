package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type aiModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const (
	deepSeekLegacyFlash  = "deepseek-v4-flash"
	deepSeekLegacyVision = "deepseek-v4-flash-vision-exp"
)

// DeepSeek documents these IDs as compatibility routes to the same Flash
// service. Keep them separate from the account's discovered catalog.
func deepSeekModelAliases(address string, models []aiModel) []aiModel {
	provider, err := url.Parse(address)
	if err != nil || !strings.EqualFold(provider.Hostname(), deepSeekHost) {
		return nil
	}
	hasModel := func(id string) bool {
		return slices.ContainsFunc(models, func(model aiModel) bool { return model.ID == id })
	}
	if !hasModel(deepSeekModel) {
		return nil
	}
	var aliases []aiModel
	for _, id := range []string{deepSeekLegacyFlash, deepSeekLegacyVision} {
		if !hasModel(id) {
			aliases = append(aliases, aiModel{ID: id, Name: "Flash 兼容 ID"})
		}
	}
	return aliases
}

func discoverAIModels(ctx context.Context, endpoint string, config aiConfig) ([]aiModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var models []aiModel
	seenModels, seenCursors := make(map[string]bool), make(map[string]bool)
	address, err := url.Parse(endpoint)
	if err != nil {
		return nil, errors.New("模型列表地址无效")
	}
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
		if err != nil {
			return nil, errors.New("无法构建模型列表请求")
		}
		if config.Key != "" {
			request.Header.Set("Authorization", "Bearer "+config.Key)
		}
		response, err := aiHTTPClient.Do(request)
		if err != nil {
			if ctx.Err() != nil {
				return nil, errors.New("获取模型列表超时，请重试")
			}
			return nil, errors.New("无法连接模型接口，请检查地址和网络")
		}
		var page struct {
			Data    []aiModel `json:"data"`
			HasMore bool      `json:"has_more"`
			LastID  string    `json:"last_id"`
		}
		if response.StatusCode == http.StatusOK {
			err = json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&page)
		}
		response.Body.Close()
		switch response.StatusCode {
		case http.StatusOK:
			if err != nil || page.Data == nil {
				return nil, errors.New("接口返回了无法读取的模型列表")
			}
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, errors.New("无法读取模型列表，请检查 API 密钥和权限")
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			return nil, errors.New("此接口未提供模型列表，可手动输入模型 ID")
		default:
			return nil, fmt.Errorf("获取模型列表失败（HTTP %d）", response.StatusCode)
		}
		for _, model := range page.Data {
			if model.ID == "" || strings.ContainsRune(model.ID, 0) || seenModels[model.ID] {
				continue
			}
			seenModels[model.ID] = true
			models = append(models, model)
		}
		if !page.HasMore {
			break
		}
		if page.LastID == "" && len(page.Data) > 0 {
			page.LastID = page.Data[len(page.Data)-1].ID
		}
		if page.LastID == "" || seenCursors[page.LastID] {
			return nil, errors.New("服务商返回了重复的模型列表分页")
		}
		seenCursors[page.LastID] = true
		query := address.Query()
		query.Set("after", page.LastID)
		address.RawQuery = query.Encode()
	}
	slices.SortFunc(models, func(a, b aiModel) int { return strings.Compare(a.ID, b.ID) })
	return models, nil
}
