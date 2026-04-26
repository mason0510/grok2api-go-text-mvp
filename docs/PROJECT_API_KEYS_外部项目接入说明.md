# PROJECT_API_KEYS 外部项目接入说明

测试日期：2026-04-26
文档版本：v1.0

## 1. 目标

给外部项目接入 `grok2api-go-text-mvp` 时，保留现有 `API_KEY/API_KEYS` 鉴权方式，同时新增项目级 API key：

- 每个外部项目单独发一个 key
- 可以按 key 做 Redis 每分钟限流
- 请求日志里能直接看到是哪个项目在调用
- 兼容现有 OpenAI-compatible 调用方式，方便外部项目直接接生图能力

## 2. 当前适用范围

当前项目级 API key 会作用于以下业务接口：

- `GET /v1/models`
- `POST /v1/chat/completions`
- `POST /v1/responses`
- `POST /v1/images/generations`
- `POST /v1/videos`

其中外部项目最常用的是：

- 文生图：`POST /v1/images/generations`

服务启动时，客户端鉴权至少配置一类即可：

- `API_KEY/API_KEYS`
- `PROJECT_API_KEYS`

## 3. 鉴权方式

### 3.1 兼容旧方式

老项目继续可用：

- `API_KEY`
- `API_KEYS`

请求头不变：

```http
Authorization: Bearer <legacy-key>
```

### 3.2 新增项目级 API key

新项目建议改用 `PROJECT_API_KEYS`。

环境变量示例：

```env
API_KEY=replace-with-client-api-key
API_KEYS=legacy-a,legacy-b
PROJECT_API_KEYS=[{"key":"sk-proj-image-demo","name":"image-demo","remark":"外部图片项目","enabled":true,"rpm_limit":30}]
PROJECT_API_KEY_DEFAULT_RPM=60
```

字段说明：

| 字段 | 必填 | 说明 |
|---|---|---|
| `key` | 是 | 外部项目实际调用时使用的 Bearer key |
| `name` | 是 | 项目标识，会进入审计日志与限流桶 |
| `remark` | 否 | 备注，方便排查来源 |
| `enabled` | 是 | 是否启用；当前必须显式写 `true` |
| `rpm_limit` | 否 | 当前 key 的每分钟请求上限；不填或 `0` 时回退到 `PROJECT_API_KEY_DEFAULT_RPM` |

## 4. 外部项目调用示例

### 4.1 获取模型列表

```bash
curl -sS http://127.0.0.1:18035/v1/models \
  -H 'Authorization: Bearer sk-proj-image-demo'
```

### 4.2 调用文生图

```bash
curl -sS http://127.0.0.1:18035/v1/images/generations \
  -H 'Authorization: Bearer sk-proj-image-demo' \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "grok-imagine-1.0",
    "prompt": "a cyberpunk cat, cinematic lighting"
  }'
```

说明：

- 协议仍是 OpenAI Images API 兼容格式
- 外部项目不需要改成专有 Grok 协议
- 只是把 Bearer key 换成自己项目的 key 即可

## 5. 限流行为

### 5.1 当前规则

- 仅对 `PROJECT_API_KEYS` 生效
- `API_KEY/API_KEYS` 旧 key 当前不额外限流
- 限流依赖 Redis
- 计数方式：固定分钟窗口
- 限流维度：按 `name` 计数

Redis 桶格式：

```text
project_api_key_rate_limit:<name>:<yyyymmddHHMM>
```

### 5.2 响应头

项目级 key 调用成功时，响应头会附带：

- `X-RateLimit-Limit`
- `X-RateLimit-Remaining`
- `X-RateLimit-Reset`

示例：

```http
X-RateLimit-Limit: 30
X-RateLimit-Remaining: 29
X-RateLimit-Reset: 1745656260
```

## 6. 超限返回

当项目级 key 超过每分钟限制时，返回：

- HTTP `429`
- OpenAI-compatible error 结构

响应体示例：

```json
{
  "error": {
    "message": "project api key rate limit exceeded",
    "type": "rate_limit_error",
    "param": null,
    "code": "rate_limit_exceeded"
  },
  "request_id": "req_xxx"
}
```

## 7. 审计日志字段

认证成功后，当前日志会额外记录：

- `auth_key_name`
- `auth_key_source`

其中：

- legacy key 会记录 `auth_key_source=legacy`
- project key 会记录 `auth_key_source=project`

项目级 key 在认证成功日志里还会带：

- `auth_key_remark`

典型用途：

- 看某个外部项目是否在持续打流量
- 看 429 是哪个项目触发的
- 区分老调用方和新项目调用方

## 8. 当前边界

1. 当前没有后台管理页面，`PROJECT_API_KEYS` 通过环境变量加载
2. 修改 `PROJECT_API_KEYS` 后，需要重启服务生效
3. 当前限流是固定分钟窗口，不是更细粒度的滑动窗口
4. 当前按项目 `name` 限流，不区分具体接口路径
5. Redis 限流检查失败时，当前策略是记录告警并放行，不做 fail-close

## 9. 本轮代码级验证结果

测试目标：验证新增项目级 API key 的配置解析、认证放行与 429 限流逻辑。

测试类型：回归复测

测试环境：

- 仓库：`grok2api-go-text-mvp`
- 分支：当前工作区
- 机器：本机 macOS
- 说明：本轮未做线上业务接口发布验收，仅完成代码级测试

执行命令：

```bash
TMPDIR=/private/tmp/grok2api-go-tmp \
GOCACHE=/private/tmp/grok2api-go-buildcache \
GOMODCACHE=/Volumes/otherdata/grok2api-go-modcache \
go test ./cmd/server ./internal/accounts ./internal/config ./internal/httpserver ./internal/liveimport ./internal/upstream
```

实际结果：

- `internal/config`：通过
- `internal/httpserver`：通过
- `cmd/server`：通过构建测试
- 相关新增测试：
  - `TestLoadProjectAPIKeys`
  - `TestLoadRejectsInvalidProjectAPIKeysJSON`
  - `TestRequireAPIKeyAllowsLegacyKey`
  - `TestRequireAPIKeyProjectRateLimit`

结论：

- 代码层已支持“保留旧鉴权 + 新增项目级 API key + Redis 分钟限流 + 审计字段”
- 尚未完成 74 线上部署与真实业务接口验收
