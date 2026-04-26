# Go 文本 MVP Smoke Test

测试日期：2026-04-08  
文档版本：v1.1

## 目标

验证新 Go 服务开放文本 API 与受控视频 API，并具备最小可用健康检查链路。

## 前置环境

- `SERVER_HOST=127.0.0.1`
- `SERVER_PORT=18035`
- `DATABASE_URL` 已指向 PostgreSQL
- `REDIS_URL` 已指向 Redis
- `API_KEY` / `ADMIN_API_KEY` 已配置
- `UPSTREAM_BASE_URL` 已配置

## 检查项

### 1. 存活检查

```bash
curl -fsS http://127.0.0.1:18035/healthz
```

### 2. 就绪检查

```bash
curl -fsS http://127.0.0.1:18035/readyz
```

### 3. 模型列表

```bash
curl -fsS http://127.0.0.1:18035/v1/models \
  -H 'Authorization: Bearer <API_KEY>'
```

### 4. 非流式 chat

```bash
curl -fsS http://127.0.0.1:18035/v1/chat/completions \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "model": "grok-4.1-fast",
    "messages": [{"role": "user", "content": "回一个字：好"}],
    "stream": false
  }'
```

### 5. 流式 chat

```bash
curl -N http://127.0.0.1:18035/v1/chat/completions \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "model": "grok-4.1-fast",
    "messages": [{"role": "user", "content": "输出 1 到 3"}],
    "stream": true
  }'
```

### 6. responses

```bash
curl -fsS http://127.0.0.1:18035/v1/responses \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "model": "grok-4.1-fast",
    "input": "回一个字：好"
  }'
```

### 7. 鉴权回归

```bash
curl -i http://127.0.0.1:18035/v1/models
```

### 8. 视频接口 paid/super 选号回归

```bash
curl -i http://127.0.0.1:18035/v1/videos \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "prompt": "烟雾测试：一只橘猫坐在发光服务器前，镜头轻微推进",
    "model": "grok-imagine-1.0-video",
    "seconds": 6,
    "quality": "standard"
  }'
```

预期：

- 本地账号表存在 `ssoSuper` / `super` / `paid` active 账号时，请求会被转发到上游 `/v1/videos`。
- 本地账号表只有 `ssoBasic` / `basic` / `free` 账号时，返回 `503`，错误为 `no active paid video accounts`。
- 视频请求禁止回退到免费账号。
