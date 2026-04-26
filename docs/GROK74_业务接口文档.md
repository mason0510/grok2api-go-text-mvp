# Grok74 业务接口文档

测试日期：2026-04-12  
文档版本：v1.0

## 1. 文档范围

本文档描述 `https://grok74.tap365.org` 当前对外业务接口，重点覆盖：

- 认证方式
- 文本接口
- 图片接口
- 视频接口
- 文件访问接口
- 主要请求参数
- 真实请求示例
- 真实报错码

说明：

- 本文档基于 **当次真实接口测试** + **现网 `openapi.json`** 生成。
- 本文档不覆盖后台管理接口（`/v1/admin/*`），那部分已单独写在：
  - `docs/GROK74_当前后台与接口实测文档.md`
- 本文档中的密钥一律使用占位符：`<API_KEY>`，不再写现场真实 key。

## 2. 基础信息

### 2.1 Base URL

```text
https://grok74.tap365.org
```

### 2.2 认证方式

业务接口使用 Bearer Token：

```http
Authorization: Bearer <API_KEY>
```

### 2.3 现网可见业务路径

本次从现网 `openapi.json` 实测得到以下业务接口：

- `GET /v1/models`
- `POST /v1/chat/completions`
- `POST /v1/responses`
- `POST /v1/images/generations`
- `POST /v1/images/edits`
- `POST /v1/videos`
- `POST /v1/video/extend`
- `GET /v1/files/image/{filename}`
- `GET /v1/files/video/{filename}`
- `POST /v1/function/chat/completions`
- `POST /v1/function/imagine/start`
- `GET /v1/function/imagine/sse`
- `POST /v1/function/imagine/stop`
- `POST /v1/function/video/start`
- `GET /v1/function/video/sse`
- `POST /v1/function/video/stop`
- `GET /v1/function/imagine/config`
- `GET /v1/function/voice/token`
- `GET /v1/function/verify`

## 3. 通用错误返回格式

本次真实测试看到的错误格式是 OpenAI 风格：

```json
{
  "error": {
    "message": "错误说明",
    "type": "错误类型",
    "param": "出错参数",
    "code": "错误码"
  }
}
```

## 4. 真实报错码（本次实测）

以下不是猜测，是本次真实请求打出来的。

| HTTP 状态码 | code | type | 触发条件 | 真实 message |
|---|---|---|---|---|
| `401` | `invalid_api_key` | `authentication_error` | 未传认证头 | `Missing authentication token` |
| `401` | `invalid_api_key` | `authentication_error` | 传了错误 key | `Invalid authentication token` |
| `400` | `missing` | `invalid_request_error` | `chat.completions` 缺少必填 `model` | `Field required` |
| `400` | `model_not_found` | `invalid_request_error` | 模型不存在或无权限 | `The model \`not-exists-model\` does not exist or you do not have access to it.` |
| `422` | 无固定业务 code | FastAPI validation error | 请求体不符合 OpenAPI schema | 由 `detail[]` 给出字段级错误 |

### 4.1 无认证示例

```bash
curl -i https://grok74.tap365.org/v1/models
```

真实返回：

```http
HTTP/2 401
content-type: application/json

{"error":{"message":"Missing authentication token","type":"authentication_error","param":null,"code":"invalid_api_key"}}
```

### 4.2 错误认证示例

```bash
curl -i https://grok74.tap365.org/v1/models \
  -H 'Authorization: Bearer bad-key'
```

真实返回：

```http
HTTP/2 401
content-type: application/json

{"error":{"message":"Invalid authentication token","type":"authentication_error","param":null,"code":"invalid_api_key"}}
```

### 4.3 缺少必填参数示例

```bash
curl -i https://grok74.tap365.org/v1/chat/completions \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{"messages":[]}'
```

真实返回：

```http
HTTP/2 400
content-type: application/json

{"error":{"message":"Field required","type":"invalid_request_error","param":"body.model","code":"missing"}}
```

### 4.4 模型不存在示例

```bash
curl -i https://grok74.tap365.org/v1/chat/completions \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{"model":"not-exists-model","messages":[{"role":"user","content":"hi"}],"stream":false}'
```

真实返回：

```http
HTTP/2 400
content-type: application/json

{"error":{"message":"The model `not-exists-model` does not exist or you do not have access to it.","type":"invalid_request_error","param":"model","code":"model_not_found"}}
```

## 5. 模型列表接口

### 5.1 `GET /v1/models`

用途：获取当前可用模型列表。

### 请求示例

```bash
curl -sS https://grok74.tap365.org/v1/models \
  -H 'Authorization: Bearer <API_KEY>'
```

### 本次真实返回片段

```json
{
  "data": [
    {"id":"grok-3","object":"model","created":0,"owned_by":"grok2api@chenyme"},
    {"id":"grok-3-mini","object":"model","created":0,"owned_by":"grok2api@chenyme"},
    {"id":"grok-3-thinking","object":"model","created":0,"owned_by":"grok2api@chenyme"},
    {"id":"grok-4","object":"model","created":0,"owned_by":"grok2api@chenyme"},
    {"id":"grok-4-thinking","object":"model","created":0,"owned_by":"grok2api@chenyme"},
    {"id":"grok-4-heavy","object":"model","created":0,"owned_by":"grok2api@chenyme"},
    {"id":"grok-4.1-mini","object":"model","created":0,"owned_by":"grok2api@chenyme"},
    {"id":"grok-4.1-fast","object":"model","created":0,"owned_by":"grok2api@chenyme"}
  ]
}
```

### 当前全量支持模型（2026-04-12 实测）

本次真实 `GET /v1/models` 共返回 **15** 个模型：

#### 文本模型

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

#### 图片 / 视频模型

- `grok-imagine-1.0-fast`
- `grok-imagine-1.0`
- `grok-imagine-1.0-edit`
- `grok-imagine-1.0-video`

### 模型使用建议

- 纯文本普通对话：优先 `grok-4.1-fast`
- 更强推理：优先 `grok-4.1-thinking` / `grok-4-thinking`
- 图片生成：**当前优先 `grok-imagine-1.0`**
- 图片编辑：`grok-imagine-1.0-edit`
- 视频生成：`grok-imagine-1.0-video`

后续如果线上模型有增减，以实时 `GET /v1/models` 返回为准。

## 6. 文本对话接口

## 6.1 `POST /v1/chat/completions`

用途：OpenAI 兼容 Chat Completions。

### 必填参数

| 参数 | 类型 | 必填 | 说明 |
|---|---|---:|---|
| `model` | string | 是 | 模型名 |
| `messages` | array | 是 | 消息数组 |

### 主要可选参数

| 参数 | 类型 | 说明 |
|---|---|---|
| `stream` | boolean/null | 是否流式输出 |
| `reasoning_effort` | string/null | 推理强度，文档给出：`none/minimal/low/medium/high/xhigh` |
| `temperature` | number/null | 采样温度，说明写的是 `0-2` |
| `top_p` | number/null | nucleus sampling，说明写的是 `0-1` |
| `video_config` | object/null | 视频生成配置 |
| `image_config` | object/null | 图片生成配置 |
| `tools` | array/null | tool definitions |
| `tool_choice` | string/object/null | `auto/required/none/具体工具` |
| `parallel_tool_calls` | boolean/null | 是否允许并行工具调用 |

### `messages[]` 结构

| 字段 | 类型 | 必填 | 说明 |
|---|---|---:|---|
| `role` | string | 是 | 例如 `system` / `user` / `assistant` / `tool` |
| `content` | string/object/array/null | 是 | 文本、多段内容或结构化对象 |
| `tool_calls` | array/null | 否 | 工具调用数组 |
| `tool_call_id` | string/null | 否 | 工具调用 id |
| `name` | string/null | 否 | 具名消息 |

### 请求示例（非流式）

```bash
curl -sS https://grok74.tap365.org/v1/chat/completions \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "model": "grok-4.1-fast",
    "messages": [
      {"role": "user", "content": "回一个字：好"}
    ],
    "stream": false
  }'
```

### 本次真实返回

```json
{
  "id": "2ca82c8e-03a4-40ab-a98a-a6583ff2eaf4",
  "object": "chat.completion",
  "created": 1776007658,
  "model": "grok-4.1-fast",
  "choices": [
    {
      "index": 0,
      "message": {
        "role": "assistant",
        "content": "好",
        "refusal": null,
        "annotations": []
      },
      "finish_reason": "stop"
    }
  ],
  "usage": {
    "prompt_tokens": 0,
    "completion_tokens": 0,
    "total_tokens": 0
  }
}
```

### 兼容性说明

这是标准 OpenAI Chat Completions 外形，现有 SDK 一般可直接接。

## 6.2 `POST /v1/responses`

用途：OpenAI Responses API 风格接口。

### 必填参数

| 参数 | 类型 | 必填 | 说明 |
|---|---|---:|---|
| `model` | string | 是 | 模型名 |

### 常用可选参数

| 参数 | 类型 | 说明 |
|---|---|---|
| `input` | any | 输入内容 |
| `instructions` | string/null | 系统指令 |
| `stream` | boolean/null | 是否流式 |
| `max_output_tokens` | integer/null | 最大输出 token |
| `temperature` | number/null | 采样温度 |
| `top_p` | number/null | nucleus sampling |
| `tools` | array/null | 工具定义 |
| `tool_choice` | string/object/null | 工具选择 |
| `parallel_tool_calls` | boolean/null | 是否允许并行工具 |
| `reasoning` | object/null | 推理参数 |
| `metadata` | object/null | 元数据 |
| `user` | string/null | 用户标识 |
| `store` | boolean/null | 是否存储 |
| `previous_response_id` | string/null | 上一个 response id |
| `truncation` | string/null | 截断策略 |

### 请求示例

```bash
curl -sS https://grok74.tap365.org/v1/responses \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "model": "grok-4.1-fast",
    "input": "回一个字：好"
  }'
```

### 本次真实返回

```json
{
  "id": "resp_f9f68e7f295c4a3992db0a32",
  "object": "response",
  "status": "completed",
  "model": "grok-4.1-fast",
  "output": [
    {
      "type": "message",
      "role": "assistant",
      "status": "completed",
      "content": [
        {
          "type": "output_text",
          "text": "好",
          "annotations": []
        }
      ]
    }
  ],
  "parallel_tool_calls": true,
  "store": true,
  "tool_choice": "auto",
  "tools": [],
  "truncation": "disabled",
  "usage": {
    "prompt_tokens": 0,
    "completion_tokens": 0,
    "total_tokens": 0
  }
}
```

### 说明

如果你的客户端已经升级到 Responses API，优先接这个接口会更自然。

## 7. 图片接口

## 7.1 `POST /v1/images/generations`

用途：OpenAI 兼容文生图。

### 必填参数

| 参数 | 类型 | 必填 | 说明 |
|---|---|---:|---|
| `prompt` | string | 是 | 图片描述 |

### 常用可选参数

| 参数 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `model` | string/null | `grok-imagine-1.0` | 模型名 |
| `n` | integer/null | `1` | 生成数量，范围 `1-10` |
| `size` | string/null | `1024x1024` | 支持 `1280x720` `720x1280` `1792x1024` `1024x1792` `1024x1024` |
| `quality` | string/null | `standard` | 文档注明“暂不支持” |
| `response_format` | string/null | 取决于服务配置 | 响应格式 |
| `style` | string/null | 无 | 文档注明“暂不支持” |
| `stream` | boolean/null | `false` | 是否流式输出 |

### 当前接口格式结论

当前生图接口需要分三层理解，不要混成一句话：

1. **协议格式**：`POST /v1/images/generations` 走 **OpenAI Images API 兼容格式**
2. **服务默认图片返回格式**：当前后台配置页显示 `图片格式：url`，所以**默认口径是返回 URL**
3. **可显式指定的响应格式**：如果请求里传 `response_format=b64_json`，现网实测也能返回 Base64 图片数据

也就是说：

- **接口不是 Grok 私有自定义格式**
- **当前线上默认生图结果格式是 `url`**
- **客户端如果明确指定 `response_format=b64_json`，也可以拿到 `b64_json`**

### 流式说明

OpenAPI 文档明确写了：

- 流式事件：
  - `image_generation.partial_image`
  - `image_generation.completed`
- 非流式格式：
  - `{"created":...,"data":[{"b64_json":"..."}],"usage":{...}}`

### 默认返回格式与请求控制

| 场景 | 当前结果 | 说明 |
|---|---|---|
| 不传 `response_format` | `url` | 以当前后台配置 `图片格式：url` 为准 |
| 传 `response_format=b64_json` | `b64_json` | 2026-04-13 已做真实业务验收 |
| 传流式 `stream=true` | SSE 事件流 | 事件名见上文 `image_generation.*` |

### 请求示例

```bash
curl -sS https://grok74.tap365.org/v1/images/generations \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "prompt": "一只戴墨镜的柴犬，极简白底，产品海报风格",
    "model": "grok-imagine-1.0",
    "n": 1,
    "size": "1024x1024",
    "stream": false
  }'
```

### 注意

2026-04-13 已补做一次真实图片生成验收，结论必须覆盖旧口径：

- 请求模型：`grok-imagine-1.0-fast`
- 真实返回：

```json
{
  "error": {
    "message": "The model `grok-imagine-1.0` is required for image generation.",
    "type": "invalid_request_error",
    "param": "model",
    "code": "model_not_supported"
  }
}
```

也就是说：

- **虽然 `/v1/models` 会列出 `grok-imagine-1.0-fast`**
- **但当前 `/v1/images/generations` 真实业务接口不接受它**
- **当前文生图实测可用模型是 `grok-imagine-1.0`**

同轮实测：

- `model=grok-imagine-1.0`
- `response_format=b64_json`
- `stream=false`
- 真实返回成功，并已落盘图片产物

## 7.2 `POST /v1/images/edits`

用途：图片编辑。

### 请求格式

仅支持：`multipart/form-data`

### 必填字段

| 字段 | 类型 | 必填 | 说明 |
|---|---|---:|---|
| `prompt` | string | 是 | 编辑提示词 |
| `image` | file[] | 是 | 图片文件数组 |

### 可选字段

| 字段 | 类型 | 默认值 |
|---|---|---|
| `model` | string/null | `grok-imagine-1.0-edit` |
| `n` | integer | `1` |
| `size` | string | `1024x1024` |
| `quality` | string | `standard` |
| `response_format` | string/null | 无 |
| `style` | string/null | 无 |
| `stream` | boolean/null | `false` |

### 请求示例

```bash
curl -sS https://grok74.tap365.org/v1/images/edits \
  -H 'Authorization: Bearer <API_KEY>' \
  -F 'prompt=把背景改成极简纯白，并增强商品打光' \
  -F 'image=@./input.png' \
  -F 'model=grok-imagine-1.0-edit' \
  -F 'size=1024x1024'
```

## 8. 视频接口

## 8.1 `POST /v1/videos`

用途：视频生成主接口。

### 支持格式

- `application/json`
- `multipart/form-data`

### JSON 请求参数

| 参数 | 类型 | 必填 | 默认值 | 说明 |
|---|---|---:|---|---|
| `prompt` | string | 是 | - | 视频提示词 |
| `model` | string/null | 否 | `grok-imagine-1.0-video` | 模型 id |
| `size` | string/null | 否 | `1792x1024` | 输出尺寸 |
| `seconds` | integer/null | 否 | `6` | 视频时长 |
| `quality` | string/null | 否 | `standard` | `standard/high` |
| `image_reference` | any/null | 否 | - | 结构化图像参考 |
| `input_reference` | any/null | 否 | - | 参考输入 |

### multipart 额外说明

multipart 版本里：

- `image_reference` 作为 JSON string 传
- `input_reference` 可以直接传二进制文件

### 请求示例（JSON）

```bash
curl -sS https://grok74.tap365.org/v1/videos \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "prompt": "一个未来感城市夜景，镜头缓慢推进，霓虹灯反射在雨夜街道",
    "model": "grok-imagine-1.0-video",
    "size": "1792x1024",
    "seconds": 6,
    "quality": "standard"
  }'
```

## 8.2 `POST /v1/video/extend`

用途：视频延长接口。

注意：这是 **非 OpenAI 标准兼容** 的直接映射接口。

### 必填参数

| 参数 | 类型 | 必填 | 说明 |
|---|---|---:|---|
| `prompt` | string | 是 | prompt，映射到内部 `message/originalPrompt` |
| `reference_id` | string | 是 | 参考视频 id |
| `start_time` | number | 是 | 延长开始时间 |

### 可选参数

| 参数 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `ratio` | string | `2:3` | 映射到 `aspectRatio` |
| `length` | integer | `6` | 映射到 `videoLength` |
| `resolution` | string | `480p` | 映射到 `resolutionName` |

### 请求示例

```bash
curl -sS https://grok74.tap365.org/v1/video/extend \
  -H 'Authorization: Bearer <API_KEY>' \
  -H 'Content-Type: application/json' \
  --data '{
    "prompt": "继续向前推进镜头，保持原有夜景风格",
    "reference_id": "video_ref_xxx",
    "start_time": 5.2,
    "ratio": "2:3",
    "length": 6,
    "resolution": "480p"
  }'
```

## 9. 文件接口

## 9.1 `GET /v1/files/image/{filename}`

用途：获取图片文件。

### 示例

```bash
curl -O https://grok74.tap365.org/v1/files/image/2052560d-be71-4df3-8747-029c96d4c3a9.jpg
```

## 9.2 `GET /v1/files/video/{filename}`

用途：获取视频文件。

### 示例

```bash
curl -O https://grok74.tap365.org/v1/files/video/example.mp4
```

## 10. 参数补充：嵌套配置对象

## 10.1 `image_config`（可挂在 `chat.completions`）

| 字段 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `n` | integer/null | `1` | 生成数量，`1-10` |
| `size` | string/null | `1024x1024` | 图片尺寸 |
| `response_format` | string/null | 无 | 响应格式 |

## 10.2 `video_config`（可挂在 `chat.completions`）

| 字段 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `aspect_ratio` | string/null | `3:2` | 比例说明里映射到具体尺寸 |
| `video_length` | integer/null | `6` | 视频时长 |
| `resolution_name` | string/null | `480p` | `480p` / `720p` |
| `preset` | string/null | `custom` | 风格预设，说明里举例 `fun` `normal` `spicy` |

## 11. 推荐接入方式

### 11.1 纯文本场景

优先二选一：

- 旧 OpenAI 客户端：接 `/v1/chat/completions`
- 新 Responses 客户端：接 `/v1/responses`

### 11.2 图像/视频场景

- 文生图：`/v1/images/generations`
- 图像编辑：`/v1/images/edits`
- 视频生成：`/v1/videos`
- 视频延长：`/v1/video/extend`

### 11.3 文件回收

生成成功后，如返回的是文件名或本地缓存路径，结合：

- `/v1/files/image/{filename}`
- `/v1/files/video/{filename}`

即可取回文件。

## 12. 已知边界

### 12.1 额度统计口径不稳定

后台页面当前已有明确提示：

- 官方网页没有真实暴露完整 `rate-limits` 接口
- 因此 token 剩余额度不是绝对精确口径

所以：

- 不要把后台看到的剩余额度直接当成计费结算依据
- 业务侧更适合把它当“调度参考值”

### 12.2 图片/视频接口本次未做真实生成验收

本次文档中：

- 文本接口：已真实调用成功
- 图片/视频接口：主要依据现网 OpenAPI 与前台后台结构整理
- 没有直接发起真实生成，避免无授权消耗线上号池

如果你要补成完整交付版，下一轮建议继续加：

- 图片生成真实成功样例
- 图片编辑真实成功样例
- 视频生成真实成功样例
- 视频延长真实成功样例
- 各接口的流式 SSE 事件样例
