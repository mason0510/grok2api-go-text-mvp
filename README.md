# grok2api-go-text-mvp

这是从原 grok2api Python 仓库中物理拆出的独立 Go 服务，用来承接文本 API 的安全重构，并补上受控的生图 / 视频代理链路。

## 已落地边界

- 文本 API：
  - `/v1/models`
  - `/v1/chat/completions`
  - `/v1/responses`
- 生图 API：
  - `/v1/images/generations`
  - 走 OpenAI Images API 兼容请求格式
  - 可给外部项目分配独立 API key 做鉴权、限流和审计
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

- 不开放音频 / 文件链路
- 不再依赖 `data/config.toml` 放明文 secret，全部走环境变量
- 不再默认监听 `0.0.0.0`

## 关键环境变量

参考：`.env.example`

- `SERVER_HOST=127.0.0.1`
- `SERVER_PORT=18035`
- `DATABASE_URL`
- `REDIS_URL`
- `API_KEY`：兼容旧模式，单 key
- `API_KEYS`：兼容旧模式，多 key 逗号分隔
- `PROJECT_API_KEYS`：给外部项目接入的独立 API key 列表，JSON 数组，支持 `key/name/remark/enabled/rpm_limit`
- `PROJECT_API_KEY_DEFAULT_RPM`：项目级 key 默认每分钟限流
- `ADMIN_API_KEY`
- `UPSTREAM_BASE_URL`
- `UPSTREAM_API_KEY`
- `UPSTREAM_AUTH_MODE=account|config`：`account` 使用账号池 token；`config` 强制使用统一上游 key，适合代理旧 Python/OpenAI-compatible 网关。
- `UPSTREAM_VIDEOS_PATH=/v1/videos`
- `ALLOWED_TEXT_MODELS`：可选模型 allowlist；留空时完整透传上游 `/v1/models`，包括 `grok-imagine-1.0-video`。

说明：

- 客户端鉴权至少配置一类即可：`API_KEY/API_KEYS` 或 `PROJECT_API_KEYS`
- 如果同时配置，两类 key 都可用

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

## 外部项目接入建议

- 老项目继续可用：`Authorization: Bearer <API_KEY>`
- 老项目如果已有多 key 轮换，也可以继续走 `API_KEYS`
- 新项目建议改用 `PROJECT_API_KEYS` 配置的独立 key：
  - 每个项目独立 `name`
  - 自动进入结构化日志审计
  - 自动走 Redis 每分钟限流
- 当前项目级 key 限流命中后返回：
  - HTTP `429`
  - `error.code=rate_limit_exceeded`
- 当前协议结论：
  - 生图继续走 **OpenAI-compatible** 格式
  - 默认图片结果字段是 `data[0].url`
  - 成功响应头实测为 `X-Ratelimit-Limit / X-Ratelimit-Remaining / X-Ratelimit-Reset`
- 当前 74 线上已实测支持的图片/视频模型：
  - `grok-imagine-1.0-fast`
  - `grok-imagine-1.0`
  - `grok-imagine-1.0-edit`
  - `grok-imagine-1.0-video`

完整外部项目接入实测文档见：

- `docs/PROJECT_API_KEYS_外部项目接入说明.md`
