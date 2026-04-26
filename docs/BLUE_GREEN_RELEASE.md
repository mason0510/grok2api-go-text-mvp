# Go 文本 MVP 蓝绿发布说明

测试日期：2026-04-08  
文档版本：v1.0

## 原则

- 新域名先起，不碰旧域名
- 新服务只监听本机：`127.0.0.1:<port>`
- 由反向代理单独把新域名转到新服务

## 推荐步骤

1. 在新机器或同机新端口部署 Go 文本 MVP
2. 确认服务只监听：

```bash
lsof -nP -iTCP:<port> -sTCP:LISTEN
```

3. 本机执行 smoke test，确认 `/healthz`、`/readyz`、`/v1/models`、chat、responses` 正常
4. 新建新域名，例如：
   - `grok-text-green.tap365.org`
5. Caddy / Nginx 只给新域名加一条新 upstream，不改旧域名
6. 浏览器 / curl / 业务方先切少量流量到新域名
7. 观察成功率、流中断率、账号错误率，再决定是否替换旧域名

## 反向代理示例

```caddy
https://grok-text-green.tap365.org {
    reverse_proxy 127.0.0.1:18035
}
```

## 禁止项

- 禁止把新服务直接绑定到 `0.0.0.0`
- 禁止先改旧域名再验收
- 禁止把旧媒体链路一并搬过来
