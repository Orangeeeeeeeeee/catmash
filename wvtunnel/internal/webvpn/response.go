package webvpn

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type LoginResponse struct {
	Success bool
	Error   string
	Message string
	URL     string
	Phone   string
}

var localePrefixRE = regexp.MustCompile(`(?i)^\s*\[[a-z][a-z0-9_-]{0,15}\]:\s*`)

func parseLoginResponse(body string) (LoginResponse, error) {
	var raw struct {
		Success bool            `json:"success"`
		Error   string          `json:"error"`
		Message string          `json:"message"`
		URL     string          `json:"url"`
		Data    json.RawMessage `json:"data"`
		Phone   string          `json:"phone"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &raw); err != nil {
		return LoginResponse{}, fmt.Errorf("解析登录响应失败: %w", err)
	}
	dataURL := ""
	if len(raw.Data) > 0 {
		var s string
		if err := json.Unmarshal(raw.Data, &s); err == nil {
			dataURL = s
		}
	}
	url := strings.TrimSpace(raw.URL)
	if url == "" {
		url = strings.TrimSpace(dataURL)
	}
	message := strings.TrimSpace(raw.Message)
	message = strings.TrimSpace(localePrefixRE.ReplaceAllString(message, ""))
	return LoginResponse{
		Success: raw.Success,
		Error:   strings.TrimSpace(raw.Error),
		Message: message,
		URL:     url,
		Phone:   strings.TrimSpace(raw.Phone),
	}, nil
}
