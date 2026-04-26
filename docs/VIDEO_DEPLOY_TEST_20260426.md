# Grok Go MVP 视频模型部署回归测试日志

测试日期：2026-04-26
文档版本：v1.2

## 1. 测试目标

验证 `grok2api-go-text-mvp` 在 74 机器重新编译、部署、重启后：

1. 前端控制台可打开；
2. `GET /v1/models` 能返回完整模型列表，并包含视频模型 `grok-imagine-1.0-video`；
3. `POST /v1/chat/completions` 文本业务链路可用；
4. `POST /v1/videos` 使用 `grok-imagine-1.0-video` 的真实视频生成链路返回真实结果；
5. 线上日志能解释失败阶段，不把 `/healthz` 或模型枚举冒充视频业务通过。

## 2. 测试类型

- 存活检查：systemd active、`GET /console`
- 业务接口实测：`GET /v1/models`、`POST /v1/chat/completions`、`POST /v1/videos`
- 回归复测：`UPSTREAM_AUTH_MODE=config` 修复后、模型列表默认透传修复后各执行一轮

## 3. 测试环境

- 本地仓库：`/Users/houzi/code/06-production-business-money-live/my-reverse-api/grok2api-go-text-mvp`
- 本地分支/提交：`main`，测试前提交 `7a1e2fe`
- 远端机器：`jp-gpu-03-mason1-frp-via-us74-p6002`
- 远端部署目录：`/home/mason1/svr/grok2api-go-text-mvp/current`
- 远端二进制：`/home/mason1/svr/grok2api-go-text-mvp/shared/bin/grok2api-go-text-mvp`
- 远端环境文件：`/home/mason1/svr/grok2api-go-text-mvp/shared/env/grok2api-go-text-mvp.env`
- 远端服务：`systemd --user grok2api-go-text-mvp.service`
- 本机监听：`127.0.0.1:18035`
- 当前约束：公网 `https://grok74.tap365.org` 仍指向旧 Python 服务；本轮只验证并行 Go MVP，未切公网流量。

## 4. 测试对象

| 对象 | 方法 | 路径 | 关键参数 |
|---|---:|---|---|
| 控制台 | `GET` | `http://127.0.0.1:18035/console` | 前端 HTML |
| 模型枚举 | `GET` | `http://127.0.0.1:18035/v1/models` | 需包含 `grok-imagine-1.0-video` |
| 文本生成 | `POST` | `http://127.0.0.1:18035/v1/chat/completions` | `model=grok-4.1-fast`，非流式，提示词要求返回“好” |
| 视频生成 | `POST` | `http://127.0.0.1:18035/v1/videos` | `model=grok-imagine-1.0-video`，`size=1792x1024`，`seconds=6`，`quality=standard` |

## 5. 认证方式

- 客户端调用：`Authorization: Bearer <74/grok2api-go-text-mvp/API_KEY>`，仅脱敏记录。
- 上游调用：`UPSTREAM_AUTH_MODE=config`，使用 `74/grok2api-go-text-mvp/UPSTREAM_API_KEY` 统一调用旧 Python/OpenAI-compatible 上游网关，仅脱敏记录。
- 后台接口：`74/grok2api-go-text-mvp/ADMIN_API_KEY`，仅脱敏记录。

## 6. 本轮代码与配置修复

### 6.1 上游鉴权模式

新增：

```text
UPSTREAM_AUTH_MODE=account|config
```

- `account`：优先用账号池 `access_token` 调上游；
- `config`：强制用 `UPSTREAM_API_KEY` 调上游，适合代理旧 Python/OpenAI-compatible 网关；
- `config` 模式缺 `UPSTREAM_API_KEY` 时启动失败。

修复原因：旧 Python/OpenAI-compatible 网关不接受 Go 账号池里的 Web token 作为 Bearer；未区分鉴权模式时，scheduler 与业务代理会出现上游 `401`。

### 6.2 模型列表默认透传

`/v1/models` 默认不再按 `imagine/image/video/audio/voice` 关键字过滤。只有配置 `ALLOWED_TEXT_MODELS` 时才启用 allowlist。

修复原因：Go MVP 已支持 `/v1/videos`，默认过滤会把 `grok-imagine-1.0-video` 从模型列表隐藏掉，导致文档和真实能力不一致。

## 7. 支持模型清单

第二轮回归 `GET /v1/models` 返回 `200`，共 `15` 个模型，包含 `grok-imagine-1.0-video`：

```text
grok-3
grok-3-mini
grok-3-thinking
grok-4
grok-4-thinking
grok-4-heavy
grok-4.1-mini
grok-4.1-fast
grok-4.1-expert
grok-4.1-thinking
grok-4.20-beta
grok-imagine-1.0-fast
grok-imagine-1.0
grok-imagine-1.0-edit
grok-imagine-1.0-video
```

## 8. 执行步骤

### 8.1 远端编译与重启

```bash
ssh jp-gpu-03-mason1-frp-via-us74-p6002 '
cd /home/mason1/svr/grok2api-go-text-mvp/current
go test -count=1 ./...
go build -trimpath -ldflags="-s -w" -o /home/mason1/svr/grok2api-go-text-mvp/shared/bin/grok2api-go-text-mvp ./cmd/server
go build -trimpath -ldflags="-s -w" -o /home/mason1/svr/grok2api-go-text-mvp/shared/bin/import-live-tokens ./cmd/import_live_tokens
systemctl --user restart grok2api-go-text-mvp.service
systemctl --user is-active grok2api-go-text-mvp.service
'
```

### 8.2 前端控制台检查

```bash
ssh jp-gpu-03-mason1-frp-via-us74-p6002 '
systemctl --user is-active grok2api-go-text-mvp.service
curl -sS -o /tmp/grok2api_console.html -w "console_status=%{http_code} bytes=%{size_download}\n" \
  http://127.0.0.1:18035/console
'
```

### 8.3 业务接口回归

```bash
ssh jp-gpu-03-mason1-frp-via-us74-p6002 '
curl -sS http://127.0.0.1:18035/v1/models \
  -H "Authorization: Bearer <API_KEY>"

curl -sS http://127.0.0.1:18035/v1/chat/completions \
  -H "Authorization: Bearer <API_KEY>" \
  -H "Content-Type: application/json" \
  --data "{\"model\":\"grok-4.1-fast\",\"messages\":[{\"role\":\"user\",\"content\":\"只返回一个字：好\"}],\"stream\":false}"

curl -sS http://127.0.0.1:18035/v1/videos \
  -H "Authorization: Bearer <API_KEY>" \
  -H "Content-Type: application/json" \
  --data "{\"prompt\":\"真实验收：一只橘猫坐在发光服务器机柜前，镜头轻微推进\",\"model\":\"grok-imagine-1.0-video\",\"size\":\"1792x1024\",\"seconds\":6,\"quality\":\"standard\"}"
'
```

## 9. 实际结果

### 9.1 前端控制台

```text
systemd: active
GET /console: HTTP 200
bytes: 10221
HTML 片段: <!doctype html> <html lang="zh-CN">
```

证据：`docs/evidence/20260426_go_mvp_console_after_model_passthrough.txt`

### 9.2 第一轮：`UPSTREAM_AUTH_MODE=config` 修复后

| 接口 | HTTP 状态 | 关键结果 | 证据 |
|---|---:|---|---|
| `GET /v1/models` | `200` | 模型枚举成功，但当时仍缺视频模型 | `docs/evidence/20260426_go_mvp_models_after_authmode.json` |
| `POST /v1/chat/completions` | `200` | 返回文本 `好` | `docs/evidence/20260426_go_mvp_chat_after_authmode.json` |
| `POST /v1/videos` | `502` | 上游返回 `AppChatReverse: Chat failed, 429` | `docs/evidence/20260426_go_mvp_video_after_authmode.json` |

### 9.3 第二轮：模型列表默认透传修复后

| 接口 | HTTP 状态 | 关键结果 | 证据 |
|---|---:|---|---|
| `GET /v1/models` | `200` | `models_count=15`，`has_grok_imagine_video=True` | `docs/evidence/20260426_go_mvp_models_after_model_passthrough.json` |
| `POST /v1/chat/completions` | `200` | `choices[0].message.content=好` | `docs/evidence/20260426_go_mvp_chat_after_model_passthrough.json` |
| `POST /v1/videos` | `502` | `error.message=AppChatReverse: Chat failed, 429`，`error.code=upstream_error` | `docs/evidence/20260426_go_mvp_video_after_model_passthrough.json` |

视频失败响应片段：

```json
{
  "error": {
    "message": "AppChatReverse: Chat failed, 429",
    "type": "server_error",
    "param": null,
    "code": "upstream_error"
  }
}
```

## 10. 日志证据

第二轮视频请求对应日志：

```text
账号调度成功 audit_event=account_acquired endpoint=videos purpose=video account_pool=ssoSuper account_status=active
上游请求完成 audit_event=upstream_request_completed method=POST path=/v1/videos status=502 latency_ms=9371
账号释放完成 audit_event=account_released success=false upstream_status=502 last_error="502 Bad Gateway"
视频代理完成 audit_event=proxy_completed endpoint=videos account_pool=ssoSuper upstream_status=502
HTTP 请求完成 method=POST path=/v1/videos status=502 latency_ms=9381
```

日志文件：

```text
/home/mason1/svr/grok2api-go-text-mvp/shared/logs/server.log
/home/mason1/svr/grok2api-go-text-mvp/shared/logs/server.err.log
```

`server.err.log` 本轮尾部无新增错误输出。

## 11. 结论

- 前端控制台：可用，`GET /console` 返回 `200`。
- 模型枚举：可用，`GET /v1/models` 返回 `200`，已包含 `grok-imagine-1.0-video`。
- 文本生成：可用，`POST /v1/chat/completions` 返回 `200`，正文返回 `好`。
- 视频生成：本轮不可用，`POST /v1/videos` 真实返回 `502 upstream_error`，内层错误为 `AppChatReverse: Chat failed, 429`。

边界判断：

1. Go MVP 的本地鉴权、账号调度、paid/super 视频账号选择、上游转发和日志链路已打通。
2. 视频失败不是 `no active paid video accounts`，也不是 Go 服务本地 `401`。
3. 当前失败点在旧 Python/OpenAI-compatible 上游内部：上游把 `AppChatReverse` 的 `429` 包装成 `502`。
4. 因此本轮只能声明“文本可用、模型列表已包含视频模型、视频链路已打到上游但上游限流失败”，不能声明视频生成业务验收通过。

## 12. 失败信息

| 失败阶段 | 真实错误 | 是否复现 | 判断 |
|---|---|---:|---|
| 上游视频生成 | `AppChatReverse: Chat failed, 429`，外层 `502 upstream_error` | 是 | 上游限流/上游账号侧失败 |

## 13. 证据位置

本地证据：

```text
docs/evidence/20260426_go_mvp_console_after_model_passthrough.txt
docs/evidence/20260426_go_mvp_models_after_authmode.json
docs/evidence/20260426_go_mvp_chat_after_authmode.json
docs/evidence/20260426_go_mvp_video_after_authmode.json
docs/evidence/20260426_go_mvp_models_after_model_passthrough.json
docs/evidence/20260426_go_mvp_chat_after_model_passthrough.json
docs/evidence/20260426_go_mvp_video_after_model_passthrough.json
```

远端证据：

```text
/home/mason1/svr/grok2api-go-text-mvp/current/docs/evidence/20260426_go_mvp_console_after_model_passthrough.txt
/home/mason1/svr/grok2api-go-text-mvp/current/docs/evidence/20260426_go_mvp_models_after_authmode.json
/home/mason1/svr/grok2api-go-text-mvp/current/docs/evidence/20260426_go_mvp_chat_after_authmode.json
/home/mason1/svr/grok2api-go-text-mvp/current/docs/evidence/20260426_go_mvp_video_after_authmode.json
/home/mason1/svr/grok2api-go-text-mvp/current/docs/evidence/20260426_go_mvp_models_after_model_passthrough.json
/home/mason1/svr/grok2api-go-text-mvp/current/docs/evidence/20260426_go_mvp_chat_after_model_passthrough.json
/home/mason1/svr/grok2api-go-text-mvp/current/docs/evidence/20260426_go_mvp_video_after_model_passthrough.json
```

## 14. 第三轮：`grok-imagine-1.0-video` 即时复测

测试日期：2026-04-26
文档版本：v1.1

### 14.1 测试目标

按用户指定模型 `grok-imagine-1.0-video` 再次调用现网 Go MVP 的真实视频业务接口，确认当前不是只看模型列表，而是实际打到 `/v1/videos`。

### 14.2 测试类型

- 业务接口实测：`GET /v1/models`
- 业务接口实测：`POST /v1/videos`
- 日志回溯：按 `X-Request-Id` 关联服务端审计日志

### 14.3 测试环境

- 远端机器：`jp-gpu-03-mason1-frp-via-us74-p6002`
- 远端服务：`systemd --user grok2api-go-text-mvp.service`
- 远端监听：`127.0.0.1:18035`
- 测试入口：`http://127.0.0.1:18035/v1/videos`
- 认证方式：`Authorization: Bearer <74/grok2api-go-text-mvp/API_KEY>`，已脱敏

### 14.4 执行步骤

```bash
curl -sS http://127.0.0.1:18035/v1/models \
  -H "Authorization: Bearer <API_KEY>"

curl -sS -D /tmp/headers -o /tmp/body -w "%{http_code}" \
  http://127.0.0.1:18035/v1/videos \
  -H "Authorization: Bearer <API_KEY>" \
  -H "Content-Type: application/json" \
  --data '{"model":"grok-imagine-1.0-video","prompt":"真实回归测试：一只橘猫坐在发光服务器机柜前，镜头轻微推进，电影感，6秒","size":"1792x1024","seconds":6,"quality":"standard"}'
```

### 14.5 实际结果

| 接口 | HTTP 状态 | 关键结果 | 证据 |
|---|---:|---|---|
| `GET /v1/models` | `200` | `models_count=15`，包含 `grok-imagine-1.0-video` | `docs/evidence/20260426_go_mvp_models_retest_1059.json` |
| `POST /v1/videos` | `502` | `X-Request-Id=f48be640-7dd9-4282-a8da-4ddf812f3c5e`，上游错误 `AppChatReverse: Chat failed, 429` | `docs/evidence/20260426_go_mvp_video_retest_105817.json` |

视频失败响应片段：

```json
{
  "error": {
    "message": "AppChatReverse: Chat failed, 429",
    "type": "server_error",
    "param": null,
    "code": "upstream_error"
  }
}
```

### 14.6 日志证据

按 `X-Request-Id=f48be640-7dd9-4282-a8da-4ddf812f3c5e` 回溯到服务端日志：

```text
账号调度成功 audit_event=account_acquired endpoint=videos purpose=video account_pool=ssoSuper account_status=active
上游请求完成 audit_event=upstream_request_completed method=POST path=/v1/videos status=502 latency_ms=30019
视频代理完成 audit_event=proxy_completed endpoint=videos account_pool=ssoSuper upstream_status=502
HTTP 请求完成 method=POST path=/v1/videos status=502 latency_ms=30023
```

完整日志证据：`docs/evidence/20260426_go_mvp_video_retest_105817_logs.txt`

### 14.7 结论

- `grok-imagine-1.0-video` 当前在模型列表中可见。
- `/v1/videos` 路径、客户端鉴权、视频账号调度、上游转发链路都已进入真实业务执行。
- 本轮视频生成仍未通过业务验收：真实返回 `502 upstream_error`，内层为 `AppChatReverse: Chat failed, 429`。
- 结论边界：可以说“视频模型已暴露、请求已打到上游”；不能说“视频生成可用”。

## 15. 第四轮：`video_capable` 按账号实测调度回归

测试日期：2026-04-26
文档版本：v1.2

### 15.1 测试目标

验证视频调度不再只看 `pool=ssoSuper`，而是只选择已经通过最小 `/v1/videos` 实测并标记 `video_capable=true` 的账号。

本轮具体目标：

1. 每个 `ssoSuper` 账号独立执行最小 `/v1/videos` 探测；
2. 探测成功才写入 `video_capable=true`；
3. 探测返回 `429 / unsupported / quota` 才写入 `video_suspect=true`；
4. 当前没有任何 `video_capable=true` 账号时，业务 `POST /v1/videos` 必须直接返回 `503 no active video capable accounts`，不能继续拿 `ssoSuper` 账号硬打上游。

### 15.2 测试类型

- 回归复测：远端 `go test -count=1 ./...`
- 业务接口实测：`GET /v1/models`
- 业务接口实测：`POST /v1/videos`
- 后台状态核对：`GET /v1/admin/accounts`
- 日志回溯：按 `X-Request-Id` 关联服务端审计日志

### 15.3 测试环境

- 本地仓库：`/Users/houzi/code/06-production-business-money-live/my-reverse-api/grok2api-go-text-mvp`
- 远端机器：`jp-gpu-03-mason1-frp-via-us74-p6002`
- 远端部署目录：`/home/mason1/svr/grok2api-go-text-mvp/current`
- 远端二进制：`/home/mason1/svr/grok2api-go-text-mvp/shared/bin/grok2api-go-text-mvp`
- 远端探测 CLI：`/home/mason1/svr/grok2api-go-text-mvp/shared/bin/probe-video-accounts`
- 远端服务：`systemd --user grok2api-go-text-mvp.service`
- 远端监听：`127.0.0.1:18035`
- 上游鉴权模式：`UPSTREAM_AUTH_MODE=config`
- 认证方式：
  - 业务接口：`Authorization: Bearer <74/grok2api-go-text-mvp/API_KEY>`，已脱敏
  - 后台接口：`Authorization: Bearer <74/grok2api-go-text-mvp/ADMIN_API_KEY>`，已脱敏

### 15.4 执行步骤

#### 15.4.1 远端测试

```bash
ssh jp-gpu-03-mason1-frp-via-us74-p6002 '
cd /home/mason1/svr/grok2api-go-text-mvp/current
go test -count=1 ./...
'
```

#### 15.4.2 按账号视频能力探测

先用单账号 dry-run 确认 `account` 鉴权模式真实行为：

```bash
probe-video-accounts --pool ssoSuper --auth-mode account --limit 1
```

再对全部 `ssoSuper` 账号写入探测结果：

```bash
probe-video-accounts --apply --pool ssoSuper --auth-mode account --timeout 140s --sleep 5s
```

探测请求体：

```json
{
  "model": "grok-imagine-1.0-video",
  "prompt": "video capability probe: a red ball rolling on a desk, cinematic, 6 seconds",
  "seconds": 6,
  "quality": "standard"
}
```

#### 15.4.3 业务回归

```bash
curl -sS http://127.0.0.1:18035/v1/models \
  -H "Authorization: Bearer <API_KEY>"

curl -sS http://127.0.0.1:18035/v1/admin/accounts \
  -H "Authorization: Bearer <ADMIN_API_KEY>"

curl -sS http://127.0.0.1:18035/v1/videos \
  -H "Authorization: Bearer <API_KEY>" \
  -H "Content-Type: application/json" \
  --data '{"model":"grok-imagine-1.0-video","prompt":"video_capable 回归测试：一只橘猫坐在发光服务器机柜前，镜头轻微推进，电影感，6秒","seconds":6,"quality":"standard"}'
```

### 15.5 实际结果

#### 15.5.1 远端测试结果

`go test -count=1 ./...` 通过：

```text
ok github.com/houzi/grok2api-go-text-mvp/internal/accounts
ok github.com/houzi/grok2api-go-text-mvp/internal/config
ok github.com/houzi/grok2api-go-text-mvp/internal/httpserver
ok github.com/houzi/grok2api-go-text-mvp/internal/liveimport
ok github.com/houzi/grok2api-go-text-mvp/internal/upstream
```

证据：`docs/evidence/20260426_video_capable_remote_go_test.txt`

#### 15.5.2 按账号探测结果

单账号 dry-run：

```json
{
  "summary": {
    "applied": 0,
    "capable": 0,
    "failed_unknown": 1,
    "suspect": 0,
    "total": 1
  },
  "results": [
    {
      "http_status": 401,
      "video_capable": false,
      "video_suspect": false,
      "error_summary": "{\"error\":{\"message\":\"Invalid authentication token\",\"type\":\"authentication_error\",\"param\":null,\"code\":\"invalid_api_key\"}}"
    }
  ]
}
```

全量 `ssoSuper` apply：

```json
{
  "summary": {
    "applied": 5,
    "capable": 0,
    "failed_unknown": 5,
    "suspect": 0,
    "total": 5
  }
}
```

解释：

- 逐账号 `--auth-mode account` 探测全部返回 `401 invalid_api_key`。
- 这说明当前旧 Python/OpenAI-compatible 上游不接受 Go 账号池里的单账号 token 作为 Bearer。
- `401 invalid_api_key` 不是 `429 / unsupported / quota`，所以不应标记 `video_suspect=true`，也不应标记 `video_capable=true`。

证据：

```text
docs/evidence/20260426_video_probe_accounts_account_dryrun_limit1.json
docs/evidence/20260426_video_probe_accounts_account_dryrun_limit1.stderr.log
docs/evidence/20260426_video_probe_accounts_account_apply.json
docs/evidence/20260426_video_probe_accounts_account_apply.stderr.log
```

#### 15.5.3 账号状态核对

`GET /v1/admin/accounts` 返回 `200`，过滤 `pool=ssoSuper` 后共 5 个账号：

```text
video_capable=false: 5
video_suspect=false: 5
video_checked_at: 均已更新到本轮探测时间
video_last_error: 均为 401 invalid_api_key 摘要
fail_count: 均为 0
video_fail_count: 均为 1
```

关键点：本轮探测失败只写入视频维度 `video_fail_count/video_last_error`，没有污染通用文本调度的 `fail_count`。

证据：`docs/evidence/20260426_video_capable_accounts_state.json`

#### 15.5.4 业务接口回归

| 接口 | HTTP 状态 | 关键结果 | 证据 |
|---|---:|---|---|
| `GET /v1/models` | `200` | `models_count=15`，包含 `grok-imagine-1.0-video` | `docs/evidence/20260426_video_capable_regression_models.json` |
| `POST /v1/videos` | `503` | `error=no active video capable accounts`，`X-Request-Id=a2a5b633-e545-4aec-81f7-c83cf42dc551` | `docs/evidence/20260426_video_capable_regression_video.json` |

视频回归响应片段：

```json
{
  "http_status": 503,
  "headers": {
    "X-Request-Id": "a2a5b633-e545-4aec-81f7-c83cf42dc551"
  },
  "body": {
    "error": "no active video capable accounts",
    "request_id": "a2a5b633-e545-4aec-81f7-c83cf42dc551"
  }
}
```

### 15.6 日志证据

按 `X-Request-Id=a2a5b633-e545-4aec-81f7-c83cf42dc551` 回溯：

```text
audit_event=account_acquire_failed
endpoint=videos
purpose=video
public_error=no active video capable accounts
error=no rows in result set
method=POST path=/v1/videos status=503 latency_ms=3
```

完整日志证据：`docs/evidence/20260426_video_capable_regression_logs.txt`

### 15.7 结论

- 已完成“每个 `ssoSuper` 账号单独打一条最小 `/v1/videos`”的真实探测。
- 当前 5 个 `ssoSuper` 账号在 `--auth-mode account` 下全部返回 `401 invalid_api_key`，没有任何账号可被安全标记为 `video_capable=true`。
- 视频调度已从“只看 `pool=ssoSuper`”改为“必须 `video_capable=true AND video_suspect=false`”。
- 当前没有 `video_capable=true` 账号时，`POST /v1/videos` 返回 `503 no active video capable accounts`，不会再误用 `ssoSuper` 账号继续硬打上游并制造 502/429 噪音。
- 本轮修复结论是：视频调度稳定性通过；视频生成业务本身尚未通过，因为当前没有逐账号实测可用的视频账号。

### 15.8 失败信息

| 失败阶段 | 真实错误 | 是否复现 | 判断 |
|---|---|---:|---|
| 逐账号视频能力探测 | `401 invalid_api_key` | 是，5/5 | 当前上游架构不支持用 Go 账号池单账号 token 直打旧 Python/OpenAI-compatible `/v1/videos` |
| 视频业务回归 | `503 no active video capable accounts` | 是 | 预期内保护性拒绝，证明调度不再只看 `pool=ssoSuper` |

### 15.9 证据位置

```text
docs/evidence/20260426_video_capable_remote_go_test.txt
docs/evidence/20260426_video_probe_accounts_account_dryrun_limit1.json
docs/evidence/20260426_video_probe_accounts_account_dryrun_limit1.stderr.log
docs/evidence/20260426_video_probe_accounts_account_apply.json
docs/evidence/20260426_video_probe_accounts_account_apply.stderr.log
docs/evidence/20260426_video_capable_accounts_state.json
docs/evidence/20260426_video_capable_regression_models.json
docs/evidence/20260426_video_capable_regression_video.json
docs/evidence/20260426_video_capable_regression_logs.txt
```
