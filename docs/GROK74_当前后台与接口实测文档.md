# Grok74 当前后台与接口实测文档

测试日期：2026-04-12  
文档版本：v1.0

## 1. 结论先说

当前 `https://grok74.tap365.org/admin/token` 对应的是一套 **Grok2API Python/ASGI 后台**，不是本仓库这套 Go 文本 MVP。

本次已完成的真实验证：

- 浏览器真实登录后台成功
- 成功进入：
  - `/admin/token`
  - `/admin/config`
  - `/admin/cache`
- 成功调用真实管理接口：
  - `GET /v1/admin/verify`
  - `GET /v1/admin/storage`
  - `GET /v1/admin/tokens`
  - `GET /v1/admin/config`
  - `GET /v1/admin/cache/list`

## 2. 当前后台入口

### 管理后台登录页

- URL：`https://grok74.tap365.org/admin/login`
- 登录方式：输入后台密码（页面文案写的是 `后台密码 (app_key)`）
- 本次实测密码：`<ADMIN_API_KEY>`（提交版已脱敏）

### 后台主要页面

- Token 管理：`https://grok74.tap365.org/admin/token`
- 配置管理：`https://grok74.tap365.org/admin/config`
- 缓存管理：`https://grok74.tap365.org/admin/cache`

### 页面技术特征

本次真实请求 `https://grok74.tap365.org/admin/token`，响应头包含：

- `server: granian`
- `via: 1.1 Caddy`

这说明现网大概率是：

- 前面：Caddy 反代
- 后面：Python ASGI（Granian）应用

## 3. 当前后台认证机制

前端真实脚本：`/static/common/js/admin-auth.js`

从真实脚本可确认：

- 后台密码会存到 `localStorage` 的 `grok2api_app_key`
- 前端调用管理接口时，使用：
  - `Authorization: Bearer <app_key>`
- 校验接口是：
  - `GET /v1/admin/verify`

### 本次实测认证

```bash
curl -sS -H 'Authorization: Bearer <ADMIN_API_KEY>' \
  https://grok74.tap365.org/v1/admin/verify
```

真实返回：

```json
{"status":"success"}
```

## 4. 当前后台 UI 实测结果

### 4.1 Token 管理页

页面标题：`Grok2API - Token 管理`

本次实测页面可见信息：

- Token 总数：`5`
- Token 正常：`4`
- Token 限流：`1`
- Token 失效：`0`
- Chat 剩余：`302`
- Image 剩余：`151`
- Video 剩余：`无法统计`
- 总调用次数：`286`
- 存储模式按钮显示：`LOCAL`

池路由开关实测：

- Basic 路由：`已下架`
- Super 路由：`已启用`

当前列表页可见操作：

- 导入
- 添加
- 刷新状态
- 禁用
- 编辑
- 删除
- 批量导出
- 批量刷新
- 批量禁用
- 批量启用
- 批量 NSFW
- 批量删除

页面提示弹窗实测：

> GROK 官方网页更新后未真实暴露 rate-limits 接口，导致无法准确计算 Token 剩余，请耐心等待官方接口上线，目前自动刷新后会更新为 8 次

这条提示很关键，意味着：

- 当前额度统计并不完全可信
- 特别是官方 rate-limits 接口没有完整暴露时，页面上的剩余额度是降级口径，不要把它当严格计费依据

### 4.2 配置管理页

页面标题：`Grok2API - 配置管理`

当前页面可见的大类配置：

- 应用设置
- 代理配置
- 重试策略
- 对话配置
- 视频配置
- 图像配置
- Imagine Fast 配置
- 资产配置
- 语音配置
- Token 池管理
- 缓存管理
- NSFW 配置
- Usage 配置

本次页面实测看到的关键配置值：

#### 应用设置

- API 密钥：`<API_KEY>`（提交版已脱敏）
- 后台密码：`<ADMIN_API_KEY>`（提交版已脱敏）
- 启用功能玩法：`关闭`
- 图片格式：`url`
- 视频格式：`html`
- 临时对话：`开启`
- 禁用记忆：`开启`
- 流式响应：`开启`
- 思维链：`开启`
- 动态指纹：`开启`

#### 代理配置

- 基础代理 URL：已配置多条代理
- 资源代理 URL：已配置多条代理
- 跳过代理 SSL 校验：`开启`
- 启用 CF 自动刷新：`关闭`
- 浏览器指纹：`chrome136`
- User-Agent：Chrome 136 的 Mac UA

#### Token 池管理

- 自动刷新：`开启`
- 普通 Token 刷新间隔：`8 小时`
- Super Token 刷新间隔：`2 小时`
- 失败阈值：`5`
- 保存延迟：`500 ms`
- 用量落库间隔：`5 秒`
- 同步间隔：`30 秒`
- 启用消耗模式：`关闭`
- basic pool active：`关闭`
- super pool active：`开启`

#### 缓存管理

- 自动清理：`开启`
- 清理阈值：`512 MB`

### 4.3 缓存管理页

页面标题：`Grok2API - 缓存管理`

本次实测可见：

- 本地图片：`48 个文件 / 8.95 MB`
- 本地视频：`0 个文件 / 0 MB`
- 在线资产：`0 个文件 / 未加载`

当前页面支持的操作：

- 清空图片缓存
- 清空视频缓存
- 查看单个缓存文件
- 删除单个缓存文件
- 批量刷新
- 批量删除

## 5. 当前真实管理接口清单（本次已验证）

下面这些不是猜的，是从真实页面加载请求和真实 JS 文件里抓到的。

### 5.1 认证与公共状态

#### `GET /v1/admin/verify`

用途：验证后台密码是否有效。

请求示例：

```bash
curl -sS -H 'Authorization: Bearer <ADMIN_API_KEY>' \
  https://grok74.tap365.org/v1/admin/verify
```

真实返回：

```json
{"status":"success"}
```

#### `GET /v1/admin/storage`

用途：查看当前后台存储模式。

请求示例：

```bash
curl -sS -H 'Authorization: Bearer <ADMIN_API_KEY>' \
  https://grok74.tap365.org/v1/admin/storage
```

真实返回：

```json
{"type":"local"}
```

结论：当前 74 这套后台是 **LOCAL 存储模式**。

### 5.2 Token 管理接口

#### `GET /v1/admin/tokens`

用途：拉取 Token 池、池路由状态、消耗模式状态。

请求示例：

```bash
curl -sS -H 'Authorization: Bearer <ADMIN_API_KEY>' \
  https://grok74.tap365.org/v1/admin/tokens
```

本次提炼后的真实关键信息：

```json
{
  "pool_active": {
    "ssoBasic": false,
    "ssoSuper": true
  },
  "consumed_mode_enabled": false,
  "counts": [
    {
      "pool": "ssoSuper",
      "count": 5
    }
  ]
}
```

结论：

- 当前只看到 `ssoSuper` 池有 5 个 token
- `ssoBasic` 当前未参与
- 消耗模式未开启

#### 从真实前端 JS 抓到的其他 Token 管理接口

来源：`/static/admin/js/token.js`

已确认前端会调用：

- `GET /v1/admin/tokens`
- `POST /v1/admin/tokens`
- `PUT /v1/admin/tokens/pool-active`
- `POST /v1/admin/tokens/refresh`
- `POST /v1/admin/tokens/refresh/async`
- `POST /v1/admin/tokens/nsfw/enable/async`

说明：

- 这些接口是从真实前端脚本抓到的
- 本次没有对写操作做实际提交，避免误改线上数据
- 所以这些写接口属于“前端已接线确认”，不是“本次已执行写入验收”

### 5.3 配置管理接口

#### `GET /v1/admin/config`

用途：获取当前系统配置。

请求示例：

```bash
curl -sS -H 'Authorization: Bearer <ADMIN_API_KEY>' \
  https://grok74.tap365.org/v1/admin/config
```

本次真实返回顶层 section：

- `app`
- `asset`
- `cache`
- `chat`
- `image`
- `imagine_fast`
- `nsfw`
- `proxy`
- `retry`
- `token`
- `usage`
- `video`
- `voice`

前端脚本确认还存在：

- `PUT /v1/admin/config`

说明：

- 读接口已实测
- 写接口只确认前端已接线，本次未提交保存

### 5.4 缓存管理接口

#### `GET /v1/admin/cache/list`

用途：列出缓存文件。

请求示例：

```bash
curl -sS -H 'Authorization: Bearer <ADMIN_API_KEY>' \
  'https://grok74.tap365.org/v1/admin/cache/list?type=image&page=1&page_size=3'
```

真实返回示例：

```json
{
  "status": "success",
  "total": 48,
  "page": 1,
  "page_size": 3,
  "items": [
    {
      "name": "2052560d-be71-4df3-8747-029c96d4c3a9.jpg",
      "size_bytes": 223871,
      "mtime_ms": 1776006849524,
      "view_url": "/v1/files/image/2052560d-be71-4df3-8747-029c96d4c3a9.jpg"
    }
  ]
}
```

在线资产列表实测：

```bash
curl -sS -H 'Authorization: Bearer <ADMIN_API_KEY>' \
  'https://grok74.tap365.org/v1/admin/cache/list?type=online&page=1&page_size=3'
```

真实返回：

```json
{
  "status":"success",
  "total":0,
  "page":1,
  "page_size":3,
  "items":[]
}
```

#### 从真实前端 JS 抓到的其他缓存接口

来源：`/static/admin/js/cache.js`

已确认前端会调用：

- `GET /v1/admin/cache/list`
- `GET /v1/admin/cache`
- `POST /v1/admin/cache/clear`
- `POST /v1/admin/cache/item/delete`
- `POST /v1/admin/cache/online/load/async`
- `POST /v1/admin/cache/online/clear/async`
- `POST /v1/admin/cache/online/clear`
- 文件查看：
  - `/v1/files/image/{name}`
  - `/v1/files/video/{name}`

说明：

- 这些接口已经被真实前端引用
- 本次未对缓存清空/删除做写操作验收

## 6. 当前文档在哪里

如果你问“当前 grok 的接口文档在哪里”，那真话是：

### 6.1 现状

当前现场看起来 **没有一份单独、完整、可直接交接的正式文档页**。

现在能直接拿到信息的来源主要是三类：

1. 后台前端页面本身
   - `/admin/token`
   - `/admin/config`
   - `/admin/cache`
2. 前端 JS 文件
   - `/static/common/js/admin-auth.js`
   - `/static/admin/js/token.js`
   - `/static/admin/js/config.js`
   - `/static/admin/js/cache.js`
3. 实际管理接口返回
   - `/v1/admin/...`

### 6.2 本次重写后的文档位置

我已经把基于真实现场重写的文档落在当前仓库：

- `docs/GROK74_当前后台与接口实测文档.md`

这份文档的定位是：

- 面向运维/接手人
- 优先写“当前 74 现场真实长什么样”
- 不拿本仓库 Go MVP 混充现网后台

## 7. 风险与边界

### 7.1 本次已真实验证的范围

已真实验证：

- 登录页可进
- 三个后台页可打开
- 关键只读管理接口可调用
- 认证方式可复现

### 7.2 本次未做的高风险动作

本次没有做以下写操作验收：

- 新增 token
- 删除 token
- 修改配置并保存
- 清空缓存
- 批量刷新/批量禁用/批量启用
- NSFW 批量开启

原因很简单：

- 这些都属于线上真实写操作
- 你这次要求是“测试然后重写文档”，不是授权我改线上数据

### 7.3 一个重要事实

当前页面已经明确提示：

- 官方网页没有完整暴露 `rate-limits` 接口
- 所以 token 剩余额度显示不是绝对可信口径

因此后续如果要做“额度准确性”“调度策略”“限流判断”相关文档，必须额外把：

- 前端显示口径
- 后端实际消耗口径
- 是否启用 consumed mode

三件事分开写，不能混为一谈。

## 8. 建议的下一步

如果你要把这套 grok74 彻底文档化，下一轮建议补三份：

1. **运维部署文档**
   - 74 上真实代码目录
   - 进程管理方式
   - Caddy / supervisor / systemd / 容器入口
2. **业务接口文档**
   - `/v1/models`
   - `/v1/chat/completions`
   - `/v1/responses`
   - 图片 / 视频 / 文件接口
3. **后台写操作文档**
   - token 新增/编辑/删除
   - config 保存
   - cache 清理
   - 异步批任务与 SSE 回调

