package upstream

import (
	"encoding/json"
	"testing"
)

func TestFilterTextModelsPassThroughByDefault(t *testing.T) {
	body := []byte(`{"object":"list","data":[{"id":"grok-4.1-fast"},{"id":"grok-imagine-1.0-video"}]}`)
	got := FilterTextModels(body, nil)

	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(got, &payload); err != nil {
		t.Fatalf("解析模型列表失败: %v", err)
	}
	if len(payload.Data) != 2 {
		t.Fatalf("默认不应过滤模型，got %d", len(payload.Data))
	}
	if payload.Data[1].ID != "grok-imagine-1.0-video" {
		t.Fatalf("默认模型列表缺少视频模型: %#v", payload.Data)
	}
}

func TestFilterTextModelsUsesAllowListWhenConfigured(t *testing.T) {
	body := []byte(`{"object":"list","data":[{"id":"grok-4.1-fast"},{"id":"grok-imagine-1.0-video"}]}`)
	got := FilterTextModels(body, []string{"grok-4.1-fast"})

	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(got, &payload); err != nil {
		t.Fatalf("解析模型列表失败: %v", err)
	}
	if len(payload.Data) != 1 || payload.Data[0].ID != "grok-4.1-fast" {
		t.Fatalf("allow list 过滤结果不符合预期: %#v", payload.Data)
	}
}
