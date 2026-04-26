# PROJECT_API_KEYS 外部项目接入说明

测试日期：2026-04-26
文档版本：v1.1

## 1. 目标

给外部项目接入 `grok2api-go-text-mvp` 时，保留现有 `API_KEY/API_KEYS` 鉴权方式，同时新增项目级 API key：

- 每个外部项目单独发一个 key
- 可以按 key 做 Redis 每分钟限流
- 请求日志里能直接看到是哪个项目在调用
- 兼容现有 OpenAI-compatible 调用方式，方便外部项目直接接入生图能力

## 2. 当前线上真值

本轮不是本地代码级验证，而是 **74 线上真实部署 + 真实业务接口实测**。

- 部署机器：`74 / grok2api-go-text-mvp`
- SSH：`jp-gpu-03-mason1-frp-via-us74-p6002`
- 服务：`grok2api-go-text-mvp.service`
- 本机监听：`127.0.0.1:18035`
- 当前 release：`/home/mason1/svr/grok2api-go-text-mvp/releases/release_20260426_170814_project_api_keys_v1`
- 环境变量文件：`/home/mason1/svr/grok2api-go-text-mvp/shared/env/grok2api-go-text-mvp.env`
- 当前项目 key 条目：`external-image-bridge`
- 当前项目 key 备注：`外部项目接入测试`
- 当前项目 key 最终限流：`rpm_limit=30`
- 默认回退限流：`PROJECT_API_KEY_DEFAULT_RPM=60`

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

## 4. 当前适用接口

项目级 API key 当前已覆盖以下业务接口：

- `GET /v1/models`
- `POST /v1/chat/completions`
- `POST /v1/responses`
- `POST /v1/images/generations`
- `POST /v1/videos`

外部项目最常用的是：

- 文生图：`POST /v1/images/generations`

服务启动时，客户端鉴权至少配置一类即可：

- `API_KEY/API_KEYS`
- `PROJECT_API_KEYS`

## 5. 外部项目对接方式

### 5.1 获取模型列表

```bash
curl -sS http://127.0.0.1:18035/v1/models \
  -H 'Authorization: Bearer <project-key>'
```

### 5.2 调用文生图

```bash
curl -sS http://127.0.0.1:18035/v1/images/generations \
  -H 'Authorization: Bearer <project-key>' \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "grok-imagine-1.0",
    "prompt": "a cyberpunk cat, cinematic lighting"
  }'
```

### 5.3 当前协议结论

- 协议仍是 **OpenAI Images API 兼容格式**
- 外部项目 **不需要改成 Grok 私有协议**
- 当前实测默认图片返回格式是 `data[0].url`
- 当前实测图片 URL 形态是：`https://grok.tap365.org/v1/files/image/<uuid>.jpg`

真实响应示例：

```json
{
  "created": 1777194789,
  "data": [
    {
      "url": "https://grok.tap365.org/v1/files/image/3e3ccf33-bf3b-4d86-80ea-853ae50eb3c3.jpg"
    }
  ],
  "usage": {
    "total_tokens": 0,
    "input_tokens": 0,
    "output_tokens": 0,
    "input_tokens_details": {
      "text_tokens": 0,
      "image_tokens": 0
    }
  }
}
```

## 6. 当前支持模型

本轮用项目 key 实测 `GET /v1/models` 返回 `200`，当前模型清单如下：

### 6.1 文本模型

- `grok-3`
- `grok-3-mini`
- `grok-3-thinking`
- `grok-4`
- `grok-4-thinking`
- `grok-4-heavy`
- `grok-4.1-mini`
- `grok-4.1-fast`
- `grok-4.1-expert`
- `grok-4.1-thinking`
- `grok-4.20-beta`

### 6.2 图片 / 视频模型

- `grok-imagine-1.0-fast`
- `grok-imagine-1.0`
- `grok-imagine-1.0-edit`
- `grok-imagine-1.0-video`

## 7. 限流行为

### 7.1 当前规则

- 仅对 `PROJECT_API_KEYS` 生效
- `API_KEY/API_KEYS` 旧 key 当前不额外限流
- 限流依赖 Redis
- 计数方式：固定分钟窗口
- 限流维度：按项目 `name` 计数

Redis 桶格式：

```text
project_api_key_rate_limit:<name>:<yyyymmddHHMM>
```

### 7.2 真实响应头

项目级 key 调用成功时，真实响应头如下：

- `X-Ratelimit-Limit`
- `X-Ratelimit-Remaining`
- `X-Ratelimit-Reset`

> 注意：当前线上真实返回头名是 `X-Ratelimit-*`，不是 `X-RateLimit-*`。

真实样例：

```http
X-Ratelimit-Limit: 30
X-Ratelimit-Remaining: 29
X-Ratelimit-Reset: 1777194780
```

## 8. 超限返回

当项目级 key 超过每分钟限制时，返回：

- HTTP `429`
- OpenAI-compatible error 结构

真实响应样例：

```json
{
  "error": {
    "code": "rate_limit_exceeded",
    "message": "project api key rate limit exceeded",
    "param": null,
    "type": "rate_limit_error"
  },
  "request_id": "623b6dda-b924-4579-93c6-bc79be1c941f"
}
```

对应真实响应头：

```http
HTTP/1.1 429 Too Many Requests
X-Ratelimit-Limit: 3
X-Ratelimit-Remaining: 0
X-Ratelimit-Reset: 1777195020
```

## 9. 审计日志字段

认证成功后，当前日志会额外记录：

- `auth_key_name`
- `auth_key_source`
- `auth_key_remark`

其中：

- legacy key 会记录 `auth_key_source=legacy`
- project key 会记录 `auth_key_source=project`

本轮线上日志已确认出现：

- `audit_event=auth_succeeded`
- `auth_key_name=external-image-bridge`
- `auth_key_source=project`
- `auth_key_remark=外部项目接入测试`
- `audit_event=project_api_key_rate_limited`

典型用途：

- 看某个外部项目是否在持续打流量
- 看 429 是哪个项目触发的
- 区分老调用方和新项目调用方

## 10. 本轮真实测试日志

测试目标：验证“保留旧鉴权 + 新增项目级 API key + Redis 分钟限流 + 审计字段”已经在 74 线上生效，并可供外部项目真实接入生图能力。

测试类型：业务接口实测 / 回归复测

测试环境：

- 仓库：`grok2api-go-text-mvp`
- 提交：`9994e8d feat: add project api keys for external image access`
- 机器：`74 / grok2api-go-text-mvp`
- 服务：`grok2api-go-text-mvp.service`
- 目标 host：`127.0.0.1:18035`

测试对象：

- `GET /v1/models`
- `POST /v1/images/generations`
- 项目 key 限流头与 429 行为
- 审计日志字段

认证方式：

- legacy key：`74/grok2api-go-text-mvp/API_KEY`
- project key：`74/grok2api-go-text-mvp/PROJECT_API_KEYS[external-image-bridge]`
- 管理密钥：`74/grok2api-go-text-mvp/ADMIN_API_KEY`

执行步骤：

1. 部署 `9994e8d` 到 74，切换 release 并重启 `grok2api-go-text-mvp.service`
2. 用 legacy key 调 `POST /v1/images/generations`
3. 用 project key 调 `POST /v1/images/generations`
4. 用 project key 调 `GET /v1/models`，确认模型清单与限流响应头
5. 首次在 `rpm_limit=30` 下连续压测 `GET /v1/models`
6. 因请求跨度跨分钟窗口，临时把 `external-image-bridge.rpm_limit` 下调到 `3`
7. 再次请求 `GET /v1/models`，第 4 次命中真实 `429`
8. 将 `external-image-bridge.rpm_limit` 恢复回 `30`，重启服务并再次确认生效
9. 查线上日志，确认 project key 认证成功和限流事件都可被审计

实际结果：

- 发布成功：服务 `active`，监听 `127.0.0.1:18035`
- legacy key 生图：`POST /v1/images/generations -> 200`
- project key 生图：`POST /v1/images/generations -> 200`
- project key 模型列表：`GET /v1/models -> 200`
- project key 成功响应头：
  - `X-Ratelimit-Limit: 30`
  - `X-Ratelimit-Remaining: 29`
  - `X-Ratelimit-Reset: 1777195080`
- project key 超限测试：临时调到 `rpm_limit=3` 后，第 4 次 `GET /v1/models` 命中 `429`
- 审计日志已确认 project key 的认证成功与限流事件都能落日志

失败信息：

- 首次直接用 `rpm_limit=30` 连续压 `GET /v1/models` 没有打出 `429`
- 根因不是限流失效，而是单次真实上游请求耗时约 `1.6s ~ 4.8s`，35 次请求已经跨分钟窗口，计数被重置
- 同批请求里出现过一次 `502`，那是上游问题，不是项目 key 鉴权或限流问题

结论：

- **可用**
- 74 线上已经支持“保留旧鉴权 + 新增项目级 API key + Redis 分钟限流 + 审计字段”
- 外部项目现在可以直接用 Bearer 项目 key 调用 `POST /v1/images/generations`
- 当前项目 key 生图接口走 OpenAI-compatible 协议，默认图片结果格式是 `data[].url`
- 当前项目 key 限流已线上生效，超限会返回真实 `429`

证据位置：

- 发布与监听：`docs/evidence/20260426_project_api_keys_remote_deploy.txt`
- legacy key 生图：
  - `docs/evidence/20260426_project_api_keys_legacy_image.raw.txt`
  - `docs/evidence/20260426_project_api_keys_legacy_image.headers.txt`
  - `docs/evidence/20260426_project_api_keys_legacy_image.body.json`
- project key 生图：
  - `docs/evidence/20260426_project_api_keys_project_image.raw.txt`
  - `docs/evidence/20260426_project_api_keys_project_image.headers.txt`
  - `docs/evidence/20260426_project_api_keys_project_image.body.json`
- project key 模型列表：
  - `docs/evidence/20260426_project_api_keys_models.raw.txt`
  - `docs/evidence/20260426_project_api_keys_models.headers.txt`
  - `docs/evidence/20260426_project_api_keys_models.body.json`
- 首轮限流压测：`docs/evidence/20260426_project_api_keys_rate_limit.raw.txt`
- 临时下调限流：`docs/evidence/20260426_project_api_keys_rate_limit_temp_set.txt`
- 真实 429：
  - `docs/evidence/20260426_project_api_keys_rate_limit_429.raw.txt`
  - `docs/evidence/20260426_project_api_keys_rate_limit_429_logs.txt`
- 恢复到 30：`docs/evidence/20260426_project_api_keys_rate_limit_restore.txt`
- 审计日志：`docs/evidence/20260426_project_api_keys_remote_logs.txt`

## 11. 当前边界

1. 当前没有后台管理页面，`PROJECT_API_KEYS` 通过环境变量加载
2. 修改 `PROJECT_API_KEYS` 后，需要重启服务生效
3. 当前限流是固定分钟窗口，不是滑动窗口
4. 当前按项目 `name` 限流，不区分具体接口路径
5. Redis 限流检查失败时，当前策略是记录告警并放行，不做 fail-close
