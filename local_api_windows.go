package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const defaultAPIPort = 8765

type localAPI struct {
	server   *http.Server
	listener net.Listener
}

func ensureAPIToken(path string) (string, error) {
	read := func() (string, error) {
		payload, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		token := strings.TrimSpace(string(payload))
		decoded, err := hex.DecodeString(token)
		if err != nil || len(decoded) != 32 {
			return "", errors.New("API 令牌文件格式无效")
		}
		return token, nil
	}
	if token, err := read(); !errors.Is(err, os.ErrNotExist) {
		return token, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(random[:])
	temp, err := os.CreateTemp(dir, ".appclock-token-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.WriteString(token + "\n")
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return "", err
	}
	// Linking publishes the complete token without replacing any existing token.
	if err := os.Link(temp.Name(), path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return read()
		}
		return "", err
	}
	return token, nil
}

func openLocalAPI(filename, tokenPath string, port int) (*localAPI, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return nil, fmt.Errorf("无法监听本机 API: %w", err)
	}
	token, err := ensureAPIToken(tokenPath)
	if err != nil {
		listener.Close()
		return nil, fmt.Errorf("无法加载本机 API 令牌: %w", err)
	}
	return &localAPI{
		listener: listener,
		server: &http.Server{
			Handler:           apiHandler(filename, token, time.Now),
			ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
			WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8 << 10,
		},
	}, nil
}

func (api *localAPI) serve() error {
	err := api.server.Serve(api.listener)
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

func (api *localAPI) close() {
	_ = api.server.Close()
	_ = api.listener.Close()
}

func runLocalAPI(ctx context.Context, filename, tokenPath string, port int) error {
	api, err := openLocalAPI(filename, tokenPath, port)
	if err != nil {
		return err
	}
	defer api.close()
	fmt.Printf("本机 API  http://%s\n令牌文件  %s\n按 Ctrl+C 结束。\n", api.listener.Addr(), tokenPath)
	done := make(chan error, 1)
	go func() { done <- api.serve() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return nil
	}
}

type apiError struct {
	Code    string `json:"error"`
	Message string `json:"message"`
}

func apiHandler(filename, token string, clock func() time.Time) http.Handler {
	bearer := []byte("Bearer " + token)
	queries := make(chan struct{}, 2)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		send := func(status int, payload any) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(payload)
		}
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "127.0.0.1" && !strings.EqualFold(host, "localhost") {
			send(http.StatusForbidden, apiError{"invalid_host", "请通过 127.0.0.1 或 localhost 访问"})
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), bearer) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			send(http.StatusUnauthorized, apiError{"unauthorized", "需要有效的 API 令牌"})
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			send(http.StatusMethodNotAllowed, apiError{"method_not_allowed", "本机 API 支持 GET 查询"})
			return
		}
		select {
		case queries <- struct{}{}:
			defer func() { <-queries }()
		default:
			send(http.StatusServiceUnavailable, apiError{"busy", "正在查询，请稍后重试"})
			return
		}
		now := clock()
		switch r.URL.Path {
		case "/v1/usage/month":
			month, err := parseUsageDate(r.URL.Query().Get("month"), now, periodMonth)
			if err != nil {
				send(http.StatusBadRequest, apiError{"invalid_month", err.Error()})
				return
			}
			report, err := queryUsageMonth(filename, now, month)
			if err != nil {
				send(http.StatusInternalServerError, apiError{"read_failed", "无法读取月度用量"})
				return
			}
			send(http.StatusOK, report)
		case "/v1/usage/day":
			date, err := parseUsageDate(r.URL.Query().Get("date"), now, periodToday)
			if err != nil {
				send(http.StatusBadRequest, apiError{"invalid_date", err.Error()})
				return
			}
			appID := r.URL.Query().Get("app_id")
			if appID != "" {
				decoded, err := hex.DecodeString(appID)
				if err != nil || len(decoded) != 12 {
					send(http.StatusBadRequest, apiError{"invalid_app_id", "请使用月度报告中返回的应用 ID"})
					return
				}
				appID = strings.ToLower(appID)
			}
			report, found, err := queryUsageDay(filename, now, date, appID)
			if err != nil {
				send(http.StatusInternalServerError, apiError{"read_failed", "无法读取当日用量"})
				return
			}
			if !found {
				send(http.StatusNotFound, apiError{"app_not_found", "该应用在所选日期没有记录"})
				return
			}
			send(http.StatusOK, report)
		default:
			send(http.StatusNotFound, apiError{"not_found", "找不到该接口"})
		}
	})
}
