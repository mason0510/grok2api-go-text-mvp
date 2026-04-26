package httpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func httpStatusLabel(code int) string {
	return fmt.Sprintf("%d", code)
}

func statusClass(code int) string {
	switch {
	case code >= 200 && code < 300:
		return "2xx"
	case code >= 300 && code < 400:
		return "3xx"
	case code >= 400 && code < 500:
		return "4xx"
	case code >= 500:
		return "5xx"
	default:
		return "0xx"
	}
}

func copyUpstreamHeaders(dst http.Header, src http.Header) {
	for key, values := range src {
		lower := strings.ToLower(key)
		if lower == "content-length" || lower == "connection" || lower == "transfer-encoding" {
			continue
		}
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

func rejectMediaPayload(body []byte) error {
	if len(body) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var payload any
	if err := decoder.Decode(&payload); err != nil {
		return errors.New("请求体必须是合法 JSON")
	}
	if containsMediaKey(payload) {
		return errors.New("当前 Go MVP 只开放文本 API，媒体/多模态字段已禁用")
	}
	return nil
}

func containsMediaKey(node any) bool {
	switch value := node.(type) {
	case map[string]any:
		for k, v := range value {
			key := strings.ToLower(k)
			if strings.Contains(key, "image") || strings.Contains(key, "audio") || strings.Contains(key, "video") || key == "modalities" || key == "attachments" {
				return true
			}
			if containsMediaKey(v) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if containsMediaKey(item) {
				return true
			}
		}
	case string:
		lower := strings.ToLower(value)
		if strings.Contains(lower, "grok-imagine") || strings.Contains(lower, "image/") || strings.Contains(lower, "video/") || strings.Contains(lower, "input_image") {
			return true
		}
	}
	return false
}

func jsonNewDecoder(body io.Reader) *json.Decoder {
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	return decoder
}
