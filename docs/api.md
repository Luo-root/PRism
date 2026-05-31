# PRism API Documentation

## Base URL

```
http://localhost:{PORT}
```

默认端口通过环境变量 `PORT` 配置，默认值为 `8080`。

---

## 1. Health Check

### `GET /health`

检查服务运行状态。

**Request**

```
GET /health
```

**Response**

| 字段 | 类型 | 说明 |
|---|---|---|
| `status` | string | 固定值 `"ok"` |
| `app` | string | 固定值 `"prism"` |

**Response Example**

```json
{
  "status": "ok",
  "app": "prism"
}
```

**Status Codes**

| Code | 说明 |
|---|---|
| `200` | 服务正常 |

---

## 2. GitHub Webhook

### `POST /webhook/github`

接收 GitHub Webhook 事件，自动触发 PR 审查。支持的事件类型为 `pull_request`。

**Request Headers**

| Header | 必填 | 说明 |
|---|---|---|
| `X-GitHub-Event` | 是 | 事件类型，仅处理 `pull_request` |
| `X-Hub-Signature-256` | 否 | HMAC-SHA256 签名，格式 `sha256=<hex>`。未配置密钥时跳过验证 |

**Request Body**

GitHub Webhook 标准 payload，关键字段：

| 字段 | 类型 | 说明 |
|---|---|---|
| `action` | string | 操作类型 |
| `pull_request.number` | integer | PR 编号 |
| `pull_request.html_url` | string | PR 链接 |
| `pull_request.draft` | boolean | 是否为草稿 PR |
| `repository.full_name` | string | 仓库全名，格式 `owner/repo` |

**Action 触发规则**

| Action | 行为 |
|---|---|
| `opened` | 触发 AI 审查（草稿 PR 除外） |
| `synchronize` | 触发 AI 审查（草稿 PR 除外） |
| `closed` / `reopened` / `edited` / `ready_for_review` | 仅记录状态，不触发审查 |
| 其他 | 忽略 |

**Responses**

*成功加入审查队列：*

```json
// 200 OK
{
  "status": "queued",
  "message": "PR 审查任务已加入队列",
  "pr": "https://github.com/owner/repo/pull/123"
}
```

*队列已满：*

```json
// 503 Service Unavailable
{
  "status": "busy",
  "message": "审查队列已满，请稍后重试"
}
```

*仅记录状态变更：*

```json
// 200 OK
{
  "status": "tracked",
  "action": "closed"
}
```

*非 PR 事件 / 无关 Action：*

```json
// 200 OK
{
  "status": "ignored",
  "event": "push"
}
```

*签名验证失败：*

```json
// 401 Unauthorized
{
  "error": "invalid webhook signature"
}
```

*请求体解析失败：*

```json
// 400 Bad Request
{
  "error": "parsing json: ..."
}
```

---

## 3. Manual Review — Web Form

### `GET /review`

渲染手动提交 PR 审查的页面。支持通过查询参数显示错误信息或跳转状态。

**Request**

```
GET /review
GET /review?error=<message>
GET /review?owner=<owner>&repo=<repo>&number=<number>
```

**Query Parameters**

| 参数 | 类型 | 说明 |
|---|---|---|
| `error` | string | 可选，页面顶部显示的错误信息 |
| `success` | string | 可选，页面顶部显示的成功信息 |
| `owner` | string | 可选，用于跳转后自动连接 SSE 流 |
| `repo` | string | 可选，同上 |
| `number` | string | 可选，同上 |

**Response**

返回 `text/html` 页面。

---

### `POST /review`

通过 HTML 表单提交 PR 审查请求。提交成功后重定向到 SSE 监听页面。

**Request Content-Type**

```
application/x-www-form-urlencoded
```

**Form Fields**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `pr_url` | string | 是 | GitHub PR 链接，格式 `https://github.com/{owner}/{repo}/pull/{number}` |

**Responses**

*成功 — 302 重定向：*

```
Location: /review?owner=luo-root&repo=pulse&number=42
```

*参数错误 — 302 重定向：*

```
Location: /review?error=<url-encoded error message>
```

*队列已满 — 302 重定向：*

```
Location: /review?error=<url-encoded error message>
```

---

## 4. Manual Review — REST API

### `POST /api/review`

通过 JSON API 提交 PR 审查请求。适用于外部系统集成或 CLI 调用。

**Request Headers**

| Header | 说明 |
|---|---|
| `Content-Type` | `application/json` |

**Request Body**

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `pr_url` | string | 是 | GitHub PR 链接 |

```json
{
  "pr_url": "https://github.com/luo-root/pulse/pull/42"
}
```

**PR URL 验证规则**

正则匹配：`^https?://github\.com/([^/]+)/([^/]+)/pull/(\d+)(?:/.*)?$`

不满足规则的 URL 返回 400 错误。

**Responses**

*成功：*

```json
// 200 OK
{
  "message": "PR #42 审查任务已加入队列",
  "pr_url": "https://github.com/luo-root/pulse/pull/42",
  "owner": "luo-root",
  "repo": "pulse",
  "number": 42
}
```

*参数错误：*

```json
// 400 Bad Request
{
  "error": "无效的 GitHub PR 链接，请输入形如 https://github.com/owner/repo/pull/123 的地址"
}
```

*队列已满：*

```json
// 503 Service Unavailable
{
  "error": "审查队列已满，请稍后重试"
}
```

**幂等性说明**

同一 PR（相同 owner/repo/number）在任务未完成前重复提交，不会创建新任务，直接返回已有任务信息。任务完成后（completed/failed）再次提交会创建新任务。

---

## 5. Review SSE Stream

### `GET /api/review/:owner/:repo/:number/stream`

通过 Server-Sent Events 实时接收审查进度。客户端应在 `POST /api/review` 或 `POST /review` 成功后连接此端点。

**Path Parameters**

| 参数 | 类型 | 说明 |
|---|---|---|
| `owner` | string | 仓库所有者 |
| `repo` | string | 仓库名称 |
| `number` | integer | PR 编号 |

**Request Headers**

无需特殊 Header。服务端设置以下响应头：

| Header | 值 |
|---|---|
| `Content-Type` | `text/event-stream` |
| `Cache-Control` | `no-cache` |
| `Connection` | `keep-alive` |
| `X-Accel-Buffering` | `no` |

**SSE Event Types**

| Event | 说明 | Data 字段 |
|---|---|---|
| `start` | 连接建立，回放历史事件 | `started_at`（unix 毫秒） |
| `status` | 任务状态变更 | `status`（见下方状态枚举） |
| `chunk` | Agent 输出文本增量 | `content`（文本片段） |
| `tool_call` | Agent 调用工具 | `content`（工具名称） |
| `done` | 审查完成 | 无 |
| `error` | 审查失败 | `content`（错误信息） |
| `timeout` | 连接超时（30 分钟） | `message` |

**Event Data 结构**

每个事件的 data 为 JSON：

```json
{
  "type": "chunk",
  "content": "这段代码存在潜在的...",
  "status": "",
  "started_at": 0,
  "time": "2025-06-01T14:30:00.123Z"
}
```

**Status 枚举**

| Status | 说明 |
|---|---|
| `pending` | 任务已创建，等待处理 |
| `fetching` | 正在从 GitHub 获取 PR 上下文 |
| `running` | Agent 正在审查 |
| `batching` | 大 PR 正在分批并发审查 |
| `completed` | 审查完成 |
| `failed` | 审查失败 |

**SSE 事件流示例**

```
event: start
data: {"type":"start","started_at":1717237800000,"time":"2025-06-01T14:30:00Z"}

event: status
data: {"type":"status","status":"fetching","time":"2025-06-01T14:30:01Z"}

event: status
data: {"type":"status","status":"running","time":"2025-06-01T14:30:03Z"}

event: chunk
data: {"type":"chunk","content":"## 审查结果\n\n### Critical\n\n","time":"2025-06-01T14:30:05Z"}

event: chunk
data: {"type":"chunk","content":"1. **src/handler.go:42** - ...","time":"2025-06-01T14:30:06Z"}

event: tool_call
data: {"type":"tool_call","content":"generate_pr_review_page","time":"2025-06-01T14:31:20Z"}

event: done
data: {"type":"done","time":"2025-06-01T14:31:25Z"}
```

**错误响应**

*任务不存在：*

```json
// 404 Not Found (JSON，非 SSE)
{
  "error": "审查任务不存在或已过期，请重新提交"
}
```

*参数无效：*

```json
// 400 Bad Request
{
  "error": "invalid number"
}
```

**连接超时**

连接建立后 30 分钟自动断开：

```
event: timeout
data: {"message":"连接超时"}
```

**历史事件回放**

如果客户端在任务已经开始后才连接，SSE 会在建立连接后立即重放所有已发生的事件（从 `start` 事件开始），保证客户端获得完整的审查过程。

**连接生命周期**

1. 客户端发起 `POST /api/review` 或 `POST /review`
2. 服务端返回成功，任务进入队列
3. 客户端立即连接 `GET /api/review/:owner/:repo/:number/stream`
4. 持续接收事件直到 `done` 或 `error`
5. 服务端在终端事件后自动关闭连接

---

## 6. Reports — List Page

### `GET /reports`

渲染审查报告列表页面，按生成时间倒序排列，每页 5 条。

**Request**

```
GET /reports
GET /reports?page=2
```

**Query Parameters**

| 参数 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `page` | integer | `1` | 页码，从 1 开始。超出范围时自动修正为最后一页 |

**Response**

返回 `text/html` 页面，包含：

- 报告总数统计
- 当前页 / 总页数
- 报告卡片列表（每条含仓库名、PR 编号、生成时间、链接）
- 分页导航控件（超过 1 页时显示）

---

## 7. Reports — Single Report

### `GET /reports/:filename`

查看单个审查报告 HTML 文件。

**Path Parameters**

| 参数 | 类型 | 说明 |
|---|---|---|
| `filename` | string | 报告文件名，必须以 `.html` 结尾 |

**文件名格式**

```
pr-review-{owner}-{repo}-{prNumber}_{yyyyMMdd_HHmmss}.html
```

示例：`pr-review-luo-root-pulse-42-20250601_143022.html`

**安全校验**

文件名经过三层校验：

1. 禁止包含 `..`、`/`、`\`（防路径穿越）
2. 必须以 `.html` 结尾
3. 解析后的绝对路径必须在配置的输出目录内

**Responses**

| Code | 说明 |
|---|---|
| `200` | 返回 HTML 报告文件 |
| `400` | 文件名不合法 |
| `403` | 路径越权访问 |
| `404` | 报告文件不存在 |

---

## 完整路由总览

| Method | Path | 说明 | Content-Type |
|---|---|---|---|
| `GET` | `/` | 重定向到 `/review` | — |
| `GET` | `/health` | 健康检查 | `application/json` |
| `POST` | `/webhook/github` | GitHub Webhook 接收 | `application/json` |
| `GET` | `/review` | 手动审查页面 | `text/html` |
| `POST` | `/review` | 表单提交审查（重定向） | `application/x-www-form-urlencoded` |
| `POST` | `/api/review` | JSON API 提交审查 | `application/json` |
| `GET` | `/api/review/:owner/:repo/:number/stream` | SSE 实时审查流 | `text/event-stream` |
| `GET` | `/reports` | 报告列表页 | `text/html` |
| `GET` | `/reports/:filename` | 单个报告查看 | `text/html` |

---

## 审查触发方式对比

| 触发方式 | 入口 | 是否实时流式 | 适用场景 |
|---|---|---|---|
| GitHub Webhook | `POST /webhook/github` | 否 | PR 创建/推送时自动触发 |
| 表单提交 | `POST /review` + SSE | 是 | 浏览器交互 |
| API 调用 | `POST /api/review` + SSE | 是 | 外部系统集成、CLI |

Webhook 触发的审查通过飞书通知获取结果，不支持 SSE 流。手动触发的审查支持 SSE 实时流式输出。