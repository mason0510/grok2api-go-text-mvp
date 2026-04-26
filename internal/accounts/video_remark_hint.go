package accounts

import "strings"

// HasVideoRemarkHint 判断 remark / note 中是否明确出现“视频可用”提示。
//
// 这里只做 probe 候选 hint，不得作为 /v1/videos 运行时真值。
func HasVideoRemarkHint(note string) bool {
	normalized := strings.ToLower(strings.TrimSpace(note))
	if normalized == "" {
		return false
	}
	keywords := []string{
		"video",
		"视频",
		"movie",
		"clip",
		"grok-imagine-1.0-video",
		"video-capable",
		"video capable",
	}
	for _, keyword := range keywords {
		if strings.Contains(normalized, keyword) {
			return true
		}
	}
	return false
}
