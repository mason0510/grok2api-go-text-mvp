package httpserver

import "github.com/prometheus/client_golang/prometheus"

var (
	requestCounter = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "grok2api_http_requests_total", Help: "HTTP 请求总数"},
		[]string{"route", "status"},
	)
	upstreamCounter = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "grok2api_upstream_requests_total", Help: "上游请求总数"},
		[]string{"endpoint", "status_class"},
	)
	streamInterruptCounter = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "grok2api_upstream_stream_interrupt_total", Help: "流式上游中断总数"},
		[]string{"endpoint"},
	)
	accountErrorCounter = prometheus.NewCounterVec(
		prometheus.CounterOpts{Name: "grok2api_account_errors_total", Help: "单账号错误总数"},
		[]string{"account_id", "status_class"},
	)
)

func init() {
	prometheus.MustRegister(requestCounter, upstreamCounter, streamInterruptCounter, accountErrorCounter)
}
