package accounts

import (
	"strings"
	"time"
)

type Status string

const (
	StatusActive   Status = "active"
	StatusLimited  Status = "limited"
	StatusCooling  Status = "cooling"
	StatusDisabled Status = "disabled"
	StatusIsolated Status = "isolated"
)

type Account struct {
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	AccessToken       string     `json:"-"`
	Pool              string     `json:"pool"`
	ProxyURL          *string    `json:"proxy_url,omitempty"`
	Status            Status     `json:"status"`
	Isolated          bool       `json:"isolated"`
	FailCount         int        `json:"fail_count"`
	CheckedCount      int64      `json:"checked_count"`
	SuccessCount      int64      `json:"success_count"`
	RequestCount      int64      `json:"request_count"`
	InFlight          int        `json:"in_flight"`
	LastError         *string    `json:"last_error,omitempty"`
	LastCheckedAt     *time.Time `json:"last_checked_at,omitempty"`
	LastUsedAt        *time.Time `json:"last_used_at,omitempty"`
	VideoCapable      bool       `json:"video_capable"`
	VideoSuspect      bool       `json:"video_suspect"`
	VideoRemarkHint   bool       `json:"video_remark_hint"`
	VideoCheckedAt    *time.Time `json:"video_checked_at,omitempty"`
	VideoLastError    *string    `json:"video_last_error,omitempty"`
	VideoSuccessCount int64      `json:"video_success_count"`
	VideoFailCount    int64      `json:"video_fail_count"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type AccountUpdate struct {
	Name        string
	Pool        string
	ProxyURL    *string
	Status      Status
	Isolated    bool
	AccessToken string
}

type ProbeResult struct {
	HTTPStatus int
	Error      string
}

type VideoProbeResult struct {
	HTTPStatus int
	Capable    bool
	Suspect    bool
	Error      string
}

type RequestPurpose string

const (
	RequestPurposeText  RequestPurpose = "text"
	RequestPurposeVideo RequestPurpose = "video"
)

func (p RequestPurpose) RequiresPaidPool() bool {
	return p == RequestPurposeVideo
}

// IsPaidVideoPool 判断账号池是否允许承接视频生成请求。
//
// 线上导入的 Grok 账号池通常用 ssoBasic / ssoSuper 区分账号类型。
// 视频生成只允许 SuperGrok / paid 类型，明确排除 free/basic，避免上游免费号
// 因能力不足被调度后反复失败。
func IsPaidVideoPool(pool string) bool {
	normalized := strings.ToLower(strings.TrimSpace(pool))
	if normalized == "" {
		return false
	}
	if strings.Contains(normalized, "basic") || strings.Contains(normalized, "free") {
		return false
	}
	return normalized == "ssosuper" ||
		normalized == "supergrok" ||
		strings.Contains(normalized, "super") ||
		strings.Contains(normalized, "paid")
}

// IsVideoCapabilityFailure 判断一次视频请求失败是否属于“账号不具备视频能力 / 视频额度异常”。
//
// 线上旧 Python 网关会把上游内层 429 包装成外层 502 upstream_error，所以这里不能只看
// HTTP 状态码；必须同时解析错误正文里的 quota / unsupported / 429 等关键词。
func IsVideoCapabilityFailure(httpStatus int, message string) bool {
	normalized := strings.ToLower(strings.TrimSpace(message))
	if httpStatus == 429 {
		return true
	}
	if normalized == "" {
		return false
	}
	keywords := []string{
		"429",
		"quota",
		"unsupported",
		"not support",
		"not_supported",
		"limit",
		"rate limit",
		"too many requests",
		"appchatreverse: chat failed",
		"video generation is not available",
		"video is not available",
		"not eligible",
		"permission",
	}
	for _, keyword := range keywords {
		if strings.Contains(normalized, keyword) {
			return true
		}
	}
	return false
}
