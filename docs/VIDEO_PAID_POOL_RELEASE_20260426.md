# Grok 视频生成 paid/super 账号调度发布文档

测试日期：2026-04-26  
文档版本：v1.0

## 1. 发布目标

让 `grok2api-go-text-mvp` 支持 `/v1/videos` 视频生成代理，并确保视频请求只调度 SuperGrok / paid 类型账号，排除 `ssoBasic` / free/basic 免费账号。

## 2. 变更范围

- 仓库：`/Users/houzi/code/06-production-business-money-live/my-reverse-api/grok2api-go-text-mvp`
- 路由：`POST /v1/videos`
- 上游：`UPSTREAM_VIDEOS_PATH`，默认 `/v1/videos`
- 核心调度点：`internal/accounts/repository.go` 的 `AcquireForRequest(ctx, RequestPurposeVideo)`

## 3. 调度规则

视频请求的选号规则：

1. 只选 `status = active` 且 `isolated = false` 的账号。
2. `pool` 包含或等于以下 paid/super 语义时允许：
   - `ssoSuper`
   - `SuperGrok`
   - 包含 `super`
   - 包含 `paid`
3. `pool` 包含以下免费语义时禁止：
   - `ssoBasic`
   - `basic`
   - `free`
4. paid/super 池没有可用账号时，直接返回 `503 no active paid video accounts`，不回退 free/basic。

## 4. 发布前配置检查

### 4.1 环境变量

```bash
grep -E '^(UPSTREAM_BASE_URL|UPSTREAM_VIDEOS_PATH|API_KEY|ADMIN_API_KEY)=' .env
```

确认：

- `UPSTREAM_BASE_URL=https://grok.tap365.org` 或目标上游域名。
- `UPSTREAM_VIDEOS_PATH=/v1/videos`。
- 不要把完整 key 写入文档或日志。

### 4.2 账号池检查

```bash
curl -sS http://127.0.0.1:18035/v1/admin/accounts \
  -H 'Authorization: Bearer <ADMIN_API_KEY>'
```

确认至少存在一个：

```json
{"pool":"ssoSuper","status":"active","isolated":false}
```

如果只有 `ssoBasic` / `free`，视频请求预期失败，不应发布为视频可用。

## 5. 构建与启动

```bash
go test ./...
go build ./cmd/server
```

本机启动示例：

```bash
go run ./cmd/server
```

## 6. 验收命令

### 6.1 存活检查

```bash
curl -fsS http://127.0.0.1:18035/healthz
```

### 6.2 文本业务接口回归

```bash
curl -fsS http://127.0.0.1:18035/v1/chat/completions \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{"model":"grok-4.1-fast","messages":[{"role":"user","content":"回一个字：好"}],"stream":false}'
```

### 6.3 视频业务接口实测

```bash
curl -i http://127.0.0.1:18035/v1/videos \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "prompt": "真实验收：一只橘猫坐在发光服务器机柜前，镜头轻微推进",
    "model": "grok-imagine-1.0-video",
    "size": "1792x1024",
    "seconds": 6,
    "quality": "standard"
  }'
```

通过口径：

- 本服务响应头出现 `X-Upstream-Account-Id`，对应账号池必须是 `ssoSuper` / `super` / `paid`。
- 上游返回 `2xx` 才能声明视频生成业务可用。
- 如果上游返回 `429` / `502`，只能说明当前上游 paid/super 账号不可用或被限流，不能把本地路由说成业务验收通过。

### 6.4 free/basic 排除回归

准备一个只含 `ssoBasic` active 账号的本地测试库，调用 `/v1/videos`：

```bash
curl -i http://127.0.0.1:18035/v1/videos \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{"prompt":"free 排除回归","model":"grok-imagine-1.0-video"}'
```

预期：

```text
HTTP/1.1 503 Service Unavailable
{"error":"no active paid video accounts", ...}
```

## 7. 本轮真实上游测试记录

### 7.1 测试目标

验证上游 `https://grok.tap365.org/v1/videos` 是否能用用户提供的上游 key 承接视频生成。

### 7.2 测试类型

业务接口实测。

### 7.3 测试对象

- 域名：`https://grok.tap365.org`
- 路径：`POST /v1/videos`
- 模型：`grok-imagine-1.0-video`
- 认证方式：用户提供的上游 Bearer key，已脱敏，不落完整 key。

### 7.4 实际结果

- `GET /v1/models`：HTTP `200`，模型列表包含 `grok-imagine-1.0-video`。
- `POST /v1/videos`：HTTP `502`，响应正文为 `AppChatReverse: Chat failed, 429`。
- 证据位置：
  - `docs/evidence/20260426_upstream_models_direct.json`
  - `docs/evidence/20260426_upstream_videos_direct.json`

### 7.5 结论

本轮上游模型枚举确认存在 `grok-imagine-1.0-video`，但 `/v1/videos` 真实生成未成功；失败原因是上游内部返回 `429` 后被包装为 `502 upstream_error`。因此：

- 当前不能声明上游视频生成已可用。
- 代码侧仍应保留 paid/super 过滤，避免 free/basic 账号被视频请求消耗。
- 发布前需要用至少一个未限流的 `ssoSuper` / paid 账号再次跑通 `POST /v1/videos` 的 `2xx` 结果。

## 8. 回滚方式

如需回滚视频入口：

1. 反向代理层临时下线 `/v1/videos`。
2. 或回滚服务镜像到上一版。
3. 不要把视频请求回退到 free/basic 账号池作为临时修复。

## 9. 风险边界

- `/healthz`、`/readyz`、`/v1/models` 只能证明服务存活或模型枚举，不等于视频业务成功。
- 视频验收必须以 `POST /v1/videos` 真实返回为准。
- 上游 429/502 时不要扩大调度范围到 free/basic；这会把不可用账号也卷入失败链路。
