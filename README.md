# grok2api-go-text-mvp

这是从原 grok2api Python 仓库中物理拆出的独立 Go 服务，用来承接文本 API 的安全重构，并补上一条受控的视频代理链路。

## 已落地边界

- 文本 API：
  - `/v1/models`
  - `/v1/chat/completions`
  - `/v1/responses`
- 受控视频 API：
  - `/v1/videos`
  - 仅从 `ssoSuper/super/paid` 账号池选号，显式排除 `ssoBasic/basic/free`
  - paid 池空时直接失败，不回退 free
- PG + Redis
- `/healthz`
- `/readyz`
- request id
- 结构化 JSON 日志
- 上游 trace 字段透传/记录
- scheduler 探针
- 基础 admin API：`/v1/admin/accounts`
- Prometheus `/metrics`

## 明确不做

- 不开放图片 / 音频 / 文件链路
- 不再依赖 `data/config.toml` 放明文 secret，全部走环境变量
- 不再默认监听 `0.0.0.0`

## 关键环境变量

参考：`.env.example`

- `SERVER_HOST=127.0.0.1`
- `SERVER_PORT=18035`
- `DATABASE_URL`
- `REDIS_URL`
- `API_KEY`
- `ADMIN_API_KEY`
- `UPSTREAM_BASE_URL`
- `UPSTREAM_API_KEY`
- `UPSTREAM_AUTH_MODE=account|config`：`account` 使用账号池 token；`config` 强制使用统一上游 key，适合代理旧 Python/OpenAI-compatible 网关。
- `UPSTREAM_VIDEOS_PATH=/v1/videos`
- `ALLOWED_TEXT_MODELS`：可选模型 allowlist；留空时完整透传上游 `/v1/models`，包括 `grok-imagine-1.0-video`。

## 启动

```bash
go mod tidy
go run ./cmd/server
```

## 本地烟雾测试

```bash
API_KEY=your-client-key sh ./scripts/smoke.sh
```

## 说明

- 旧 Python 服务仍保留，便于蓝绿发布阶段并行验证
- 新 Go 服务默认只监听本机，应该通过新域名 + 反向代理挂到 green 环境
