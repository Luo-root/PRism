# PRism — AI Pull Request Review Assistant

[![Go Version](https://img.shields.io/badge/Go-1.26.3-blue.svg)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg)](LICENSE)
[![Powered by Pulse](https://img.shields.io/badge/Powered%20by-Pulse-purple.svg)](https://github.com/Luo-root/pulse)

**PRism** 是一个 AI 驱动的 GitHub Pull Request 代码审查助手。系统自动获取 PR 代码变更，通过多层级上下文采集与智能分析，辅助开发者发现潜在问题，生成可交互的 HTML 审查报告。

> 🎬 **项目演示视频**: [https://bilibili.com/video/BV1xJVQ6tEQi/](演示视频)
>
> 🌐 **项目演示地址**: [https://prism.jiangnanstudio.top/](prism)

---

## 目录

- [核心能力](#核心能力)
- [快速开始](#快速开始)
  - [环境要求](#环境要求)
  - [安装与运行](#安装与运行)
  - [环境变量配置](#环境变量配置)
- [使用方式](#使用方式)
  - [自动审查（Webhook）](#自动审查webhook)
  - [手动审查（Web 页面）](#手动审查web-页面)
  - [手动审查（REST API）](#手动审查rest-api)
  - [实时流式输出（SSE）](#实时流式输出sse)
  - [查看审查报告](#查看审查报告)
- [系统架构](#系统架构)
- [模型选择](#模型选择)
- [上下文获取方式](#上下文获取方式)
- [大 PR 分批审查策略](#大-pr-分批审查策略)
- [误报与漏报控制](#误报与漏报控制)
- [响应速度优化](#响应速度优化)
- [API 文档](#api-文档)
- [项目结构](#项目结构)
- [未来扩展方向](#未来扩展方向)
- [技术栈](#技术栈)
- [许可证](#许可证)

---

## 核心能力

| 能力 | 说明 |
|------|------|
| **PR 变更总结** | 自动统计变更文件数、增删行数，生成变更概述和影响范围评估 |
| **风险代码识别** | 按 Critical / Warning / Suggestion / Nitpick 四级分类，识别安全漏洞、逻辑错误、性能隐患等 |
| **Review 建议生成** | 对每条问题附带具体代码片段、修复建议和置信度标签 (high / medium / low) |
| **报告可视化** | 生成独立 HTML 报告页面，支持折叠/展开、置信度标签、变更总结面板、返回导航 |
| **实时流式输出** | 手动提交的审查支持 SSE 实时查看 Agent 推理过程和进度状态 |
| **飞书通知** | 审查完成后自动推送飞书通知，包含审查结果摘要和报告直链 |
| **分页报告列表** | 按时间倒序展示报告，每页 5 条，支持翻页浏览 |

---

## 快速开始

### 环境要求

- **Go** 1.26.3+
- **Ollama**（可选，用于本地向量嵌入）
- **GitHub Token**（用于访问 GitHub API）
- **OpenAI 兼容 API**（用于 LLM 推理）

### 安装与运行

```bash
# 1. 克隆仓库
git clone https://github.com/luo-root/prism.git
cd prism

# 2. 安装依赖
go mod download

# 3. 配置环境变量（见下方说明）
cp .env.example .env
vim .env

# 4. 启动 Ollama（可选，用于向量嵌入）
ollama pull nomic-embed-text

# 5. 运行
go run cmd/server/main.go
```

服务默认启动于 `http://localhost:8080`。

### 环境变量配置

在项目根目录创建 `.env` 文件：

```env
# ========== 服务配置 ==========
PORT=8080

# ========== GitHub ==========
GITHUB_TOKEN=ghp_xxxxxxxxxxxxxxxxxxxx
GITHUB_WEBHOOK_SECRET=your_webhook_secret

# ========== AI 模型 ==========
OPENAI_BASE_URL=https://token-plan-cn.xiaomimimo.com/v1
OPENAI_API_KEY=sk-xxxxxxxxxxxxxxxxxxxx
MODEL_NAME=mimo-v2.5-pro
THINK_ENABLED=false

# ========== 向量嵌入（可选）==========
EMBEDDER_BASE_URL=http://localhost:11434
EMBEDDER_MODEL_ID=nomic-embed-text
EMBEDDING_DIMENSION=768
CHUNK_SIZE=1000

# ========== 记忆与上下文 ==========
DB_PATH=./prism.db
MAX_HISTORY_MESSAGES=50
RESERVE_TOKENS=4096
MAX_TOOL_ROUNDS=50

# ========== 文件路径 ==========
PROMPT_PATH=./prompts
SKILLS_PATH=./skills

# ========== 报告配置 ==========
PR_REVIEW_OUTPUT_DIR=output/pr-reviews
PRISM_HOST=your-domain.com
PRISM_SCHEME=https

# ========== 飞书通知 ==========
# 格式: 群名|URL|签名密钥
FEISHU_WEBHOOKS=群名1|https://open.feishu.cn/open-apis/bot/v2/hook/xxx;群名2|https://open.feishu.cn/open-apis/bot/v2/hook/xxx|签名密钥
```

| 变量 | 必填 | 默认值 | 说明 |
|------|------|--------|------|
| `PORT` | 否 | `8080` | 服务端口 |
| `GITHUB_TOKEN` | 是 | — | GitHub Personal Access Token |
| `GITHUB_WEBHOOK_SECRET` | 否 | — | Webhook 签名密钥，留空则跳过验签 |
| `OPENAI_BASE_URL` | 是 | — | OpenAI 兼容 API 地址 |
| `OPENAI_API_KEY` | 是 | — | API Key |
| `MODEL_NAME` | 否 | `mimo-v2.5-pro` | LLM 模型名称 |
| `THINK_ENABLED` | 否 | `false` | 是否启用深度思考模式 |
| `EMBEDDER_BASE_URL` | 否 | `http://localhost:11434` | Ollama 地址 |
| `EMBEDDER_MODEL_ID` | 否 | `nomic-embed-text` | 嵌入模型 |
| `PRISM_HOST` | 否 | — | 服务域名，用于拼接报告链接 |
| `PRISM_SCHEME` | 否 | `https` | 协议 |
| `FEISHU_WEBHOOKS` | 否 | — | 飞书 Webhook，格式：`名称|URL|密钥;...` |

---

## 使用方式

### 自动审查（Webhook）

1. 在 GitHub 仓库 Settings → Webhooks 中添加：
    - **Payload URL**: `https://your-domain.com/webhook/github`
    - **Content type**: `application/json`
    - **Secret**: 与 `.env` 中的 `GITHUB_WEBHOOK_SECRET` 一致
    - **Events**: 选择 `Pull requests`

2. 创建或更新 PR 时自动触发审查，结果通过飞书通知推送。

触发条件：
- `opened` — PR 首次创建（草稿 PR 除外）
- `synchronize` — PR 有新 commit 推送

### 手动审查（Web 页面）

访问 `http://localhost:8080/review`，输入 GitHub PR 链接即可发起审查。页面会通过 SSE 实时展示审查进度。

### 手动审查（REST API）

```bash
# 提交审查请求
curl -X POST http://localhost:8080/api/review \
  -H "Content-Type: application/json" \
  -d '{"pr_url": "https://github.com/owner/repo/pull/123"}'
```

返回示例：

```json
{
  "message": "PR #123 审查任务已加入队列",
  "pr_url": "https://github.com/owner/repo/pull/123",
  "owner": "owner",
  "repo": "repo",
  "number": 123
}
```

### 实时流式输出（SSE）

```bash
# 连接 SSE 流，实时接收审查进度
curl -N http://localhost:8080/api/review/owner/repo/123/stream
```

SSE 事件类型：

| Event | 说明 |
|-------|------|
| `start` | 连接建立，含任务启动时间 |
| `status` | 状态变更（fetching → running/batching → completed/failed） |
| `chunk` | Agent 输出的文本增量 |
| `tool_call` | Agent 调用工具 |
| `done` | 审查完成 |
| `error` | 审查失败 |

### 查看审查报告

```
GET /reports              # 报告列表（分页，每页 5 条，按时间倒序）
GET /reports/:filename    # 查看单个报告
```

---

## 系统架构

```
┌──────────────────────────────────────────────────────────────────┐
│                         接入层 (Gin HTTP)                         │
│                                                                  │
│  POST /webhook/github     ← GitHub Webhook 自动触发              │
│  POST /api/review         ← REST API 手动触发                    │
│  POST /review             ← 表单提交手动触发                      │
│  GET  /api/review/:.../stream ← SSE 实时流式                     │
│  GET  /reports             ← 报告列表（分页）                     │
│  GET  /reports/:filename   ← 单个报告查看                        │
└────────────────────────────┬─────────────────────────────────────┘
                             │
                             ▼
┌──────────────────────────────────────────────────────────────────┐
│                      调度层 (main.go)                             │
│                                                                  │
│  WebhookH / ManualH / ReportH / ReviewPageH                     │
│         │                                                        │
│         ▼                                                        │
│  Review Queue (channel, 缓冲 10)                                │
│         │                                                        │
│         ▼                                                        │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │              startReviewWorker                            │   │
│  │                                                          │   │
│  │  L0: Fetcher.Fetch() ← GitHub API 并发拉取               │   │
│  │      → PR 元数据 + 变更文件 diff + 提交历史               │   │
│  │                          │                               │   │
│  │           ┌──────────────┼──────────────┐                │   │
│  │           ▼              ▼              ▼                │   │
│  │       Small PR     Large PR      Fetch 失败             │   │
│  │           │              │              │                │   │
│  │           ▼              ▼              ▼                │   │
│  │       主 Agent      分批并发         降级 prompt         │   │
│  │       直接审查      审查(max 3)       Agent 按需          │   │
│  │           │              │           获取上下文          │   │
│  │           │         合并 → 主 Agent                      │   │
│  │           └──────────────┼──────────────┘                │   │
│  │                          ▼                               │   │
│  │  L1: Agent 推理 → 调用工具生成报告                        │   │
│  │  L2: Memory (短期窗口 + 长期向量召回 + Skills)            │   │
│  │                          │                               │   │
│  │                          ▼                               │   │
│  │         保存结果 → 飞书通知 (含报告链接)                  │   │
│  └──────────────────────────────────────────────────────────┘   │
└──────────────────────────────────────────────────────────────────┘
                             │
                             ▼
┌──────────────────────────────────────────────────────────────────┐
│                        基础设施层                                 │
│                                                                  │
│  SQLite (记忆 + 审查记录) | Ollama (向量嵌入) | GitHub API       │
│  OpenAI 兼容 API (LLM)   | 飞书 Webhook (通知) | HTML 文件系统  │
└──────────────────────────────────────────────────────────────────┘
```

---

## 模型选择

### 主模型：mimo-v2.5-pro

| 维度 | 评估 |
|------|------|
| 代码理解 | 长上下文窗口支持完整 PR diff 输入，准确理解跨文件变更语义 |
| 工具调用 | 原生 Function Calling 支持，精确调用报告生成、沙箱等工具 |
| 结构化输出 | 按 JSON Schema 输出分级问题列表，含置信度、代码片段等 |
| API 兼容性 | 兼容 OpenAI API 格式，通过 Pulse 框架直接接入 |
| 性价比 | 在代码审查任务上具有较好的性价比 |

### 嵌入模型：nomic-embed-text

通过 Ollama 本地部署，用于长期记忆的语义向量化：

- 本地推理，零网络延迟，无额外 API 成本
- 768 维向量，足以区分不同审查主题的语义差异

---

## 上下文获取方式

PRism 采用三层上下文架构，兼顾信息完整性和 Token 效率：

### L0：Fetcher 预取层

`fetcher.Fetcher` 通过 GitHub API **并发**拉取三类数据：

| 拉取项 | API | 内容 |
|--------|-----|------|
| PR 元数据 | `GET /repos/{owner}/{repo}/pulls/{number}` | 标题、描述、分支、作者、状态 |
| 文件变更 | `GET /repos/{owner}/{repo}/pulls/{number}/files` | 每个文件的 diff patch、增删行数 |
| 提交历史 | `GET /repos/{owner}/{repo}/pulls/{number}/commits` | SHA、message、author、date |

三个请求通过 goroutine 并发执行，任一失败则整体降级到精简 prompt。

**Diff 截断策略**：

| 维度 | 限制 |
|------|------|
| 单文件 diff | 8,000 字符（分批场景为 6,000） |
| 总 diff | 120,000 字符 |

### L1：Agent 按需深挖层

当 Diff 因截断不完整时，Agent 按需调用沙箱工具：

| 工具 | 用途 |
|------|------|
| `sandbox_run_command` + `cat <file>` | 读取文件完整源码 |
| `sandbox_run_command` + `git log` | 查看提交详情 |
| `sandbox_run_command` + `gh pr view` | 补充 PR 描述 |
| `sandbox_run_command` + `gh issue view` | 查看关联 Issue |

默认不调用工具，仅在 Diff 截断或需要理解依赖时触发，单次审查 API 调用不超过 30 次。

### L2：记忆层

| 记忆类型 | 实现 | 作用 |
|----------|------|------|
| 系统提示词 | 文件加载 (`prompts/`) | 注入审查规则、安全指南、角色定义 |
| 短期记忆 | `WindowManager` 滑动窗口 | 当前会话的对话上下文 |
| 长期记忆 | `GormStore` + HNSW 向量索引 | 跨会话的审查历史语义召回（Top 3） |

---

## 大 PR 分批审查策略

当 PR 规模超过阈值时自动触发分批并发审查：

### 判定条件

文件数 > **10** 或总 patch 字符数 > **40,000** 时触发分批。

### 分批规则

| 参数 | 值 | 说明 |
|------|-----|------|
| 每批文件数上限 | 8 | 单批次最多审查的文件数 |
| 每批 patch 字符上限 | 25,000 | 控制单批次 Token 消耗 |
| 最大并发批次 | 3 | 并发度上限，避免触发 API 限流 |
| 批次重试次数 | 2 | 限流错误 (429) 时等待 5 秒后重试 |

### 并发安全设计

- **主 Agent**：持有共享 `ChatModel` 实例，`Agent.Send()` 内部有互斥锁，串行执行
- **批次 Agent**：每个批次创建**独立**的 `openai.Client`、`MemoryController`、`ToolRegistry` 实例，无共享状态，天然并发安全
- **合并阶段**：批次结果由主 Agent 汇总，去重后调用 `generate_pr_review_page` 工具生成最终报告

### 容错机制

| 场景 | 处理 |
|------|------|
| 所有批次失败 | 降级到主 Agent 全量审查 |
| 单个批次失败 | 该批次标记错误，其余正常合并 |
| 限流错误 (429) | 等待 5 秒后重试，最多 2 次 |

---

## 误报与漏报控制

### 置信度评分

每条审查建议附带置信度标签，由 AI 在 JSON Schema 约束下输出：

| 级别 | 含义 |
|------|------|
| `high` | 非常确定是真实问题 |
| `medium` | 有一定把握，但可能受上下文限制 |
| `low` | 仅为建议性质，可能误报 |

AI 漏填时默认为 `medium`。

### Prompt 约束

审查规则（`prompts/rules.md`）中明确要求：

- **"宁可漏报，不要误报"** — 降低误报率
- **"所有评论必须基于 Diff 中的实际代码，禁止臆测未展示的上下文"** — 防止无中生有
- **"避免使用'我觉得'、'可能'等模糊词汇，使用确定性工程语言"** — 提高精确度

### 四级分类体系

| 级别 | 准入门槛 |
|------|----------|
| 🔴 Critical | 导致崩溃、数据丢失、安全漏洞 |
| 🟡 Warning | 潜在 Bug、性能隐患、不符合规范 |
| 🔵 Suggestion | 非强制的优化建议 |
| 💡 Nitpick | 风格、命名等微小改进 |

### 分批去重

大 PR 分批审查后，合并阶段由主 Agent 对跨批次结果进行去重，去除重复或相似的问题。

---

## 响应速度优化

| 优化手段 | 说明 |
|----------|------|
| 并发上下文拉取 | Fetcher 通过 3 个 goroutine 并发拉取 PR 元数据、文件变更、提交历史 |
| 分批并发审查 | 大 PR 拆分为最多 3 个并发批次，总耗时从 `T1+T2+T3` 降为 `max(T1,T2,T3)` |
| SSE 流式输出 | 用户无需等待审查结束即可实时看到进度和 Agent 输出 |
| 按需深挖 | 默认基于预取 Diff 审查，仅截断时调用沙箱工具，避免不必要开销 |
| 关闭深度思考 | 审查场景默认关闭 Thinking 模式，降低模型推理延迟 |

---

## API 文档

完整的 API 文档见 [docs/api.md](docs/api.md)，以下是路由总览：

| Method | Path | 说明 |
|--------|------|------|
| `GET` | `/` | 重定向到 `/review` |
| `GET` | `/health` | 健康检查 |
| `POST` | `/webhook/github` | GitHub Webhook 接收 |
| `GET` | `/review` | 手动审查页面 |
| `POST` | `/review` | 表单提交审查（重定向） |
| `POST` | `/api/review` | JSON API 提交审查 |
| `GET` | `/api/review/:owner/:repo/:number/stream` | SSE 实时审查流 |
| `GET` | `/reports` | 报告列表页 |
| `GET` | `/reports/:filename` | 单个报告查看 |

---

## 项目结构

```
prism/
├── cmd/
│   └── server/
│       └── main.go                              # 入口：路由注册、Worker 启动
├── prompts/                                     # 系统提示词文件
│   ├── rules.md                                 #   审查规则与分级标准
│   ├── safety.md                                #   安全指南
│   └── system_prompt.md                         #   角色定义与工作流程
├── skills/                                      # Agent Skill 定义
│   └── github-1.0.0/                            #   GitHub CLI 技能
├── docs/
│   ├── architecture.md                          # 架构文档
│   └── api.md                                   # API 文档
├── output/
│   └── pr-reviews/                              # 生成的 HTML 报告
├── .env.example                                 # 环境变量示例
├── go.mod                                       # Go 模块定义
├── go.sum                                       # Go 依赖校验
├── LICENSE                                      # Apache 2.0
└── internal/
    ├── config/
    │   ├── config.go                            # 环境变量配置加载
    │   └── config_test.go                       # 配置加载测试
    ├── fetcher/
    │   ├── fetcher.go                           # GitHub API 并发拉取 PR 上下文
    │   ├── prompt.go                            # PRContext → 富 prompt 构建
    │   └── batch.go                             # 分批逻辑 + 批次/合并 prompt 构建
    ├── handler/
    │   ├── webhook.go                           # GitHub Webhook 接收处理
    │   ├── manual_review.go                     # 手动提交 + REST API + SSE 流
    │   ├── report_handler.go                    # 报告列表 + 单个报告查看
    │   ├── review_page.go                       # 审查提交页面渲染
    │   └── templates/                           # HTML 模板
    │       ├── review.html                      #   审查提交页
    │       └── report_list.html                 #   报告列表页
    ├── worker/
    │   ├── worker.go                            # Worker 单例管理 + 初始化
    │   └── batch_executor.go                    # 临时批次 Agent 并发执行
    ├── model/
    │   └── chatmodel.go                         # ChatModel 初始化封装
    ├── store/
    │   ├── review.go                            # 审查记录持久化 (SQLite)
    │   ├── review_test.go                       # 审查记录持久化测试
    │   ├── review_result.go                     # 审查记录结果模型
    │   ├── controller.go                        # Memory Controller 初始化
    │   └── embedder.go                          # 向量嵌入初始化
    ├── sandbox/
    │   ├── sandbox.go                           # Sandbox 接口 + 配置定义
    │   ├── process.go                           # 子进程沙箱实现
    │   └── tools.go                             # 沙箱工具注册
    ├── skills/
    │   └── loader.go                            # Skill 加载器初始化
    ├── generate_report/
    │   ├── generate_report.go                   # generate_pr_review_page 工具
    │   └── pr_review_template.html              # 审查报告 HTML 模板
    ├── task/
    │   └── task.go                              # ReviewTask + TaskManager (SSE 支撑)
    ├── webhook/
    │   └── payload.go                           # Webhook 验签 + Payload 解析
    └── notifier/
        ├── feishu.go                            # 飞书 Webhook 通知
        └── feishu_test.go                       # 飞书通知测试
```

---

## 未来扩展方向

| 方向 | 说明 |
|------|------|
| **多代码托管平台** | 抽象 `CodeHostingProvider` 接口，支持 GitLab、Bitbucket、Gitee |
| **增量审查** | 仅审查新增 commit 的变更，复用历史审查结果 |
| **自定义审查规则** | 支持项目级 `.prism.yml` 配置，允许团队自定义审查维度和分级标准 |
| **Review Comment 集成** | 通过 GitHub API 将审查建议直接写为 PR Review Comment |
| **多模型对比** | 同一 PR 用不同模型审查，对比分析差异，提高审查覆盖率 |
| **审查知识库** | 积累团队审查历史，通过 RAG 召回相似案例，提升一致性 |
| **CI/CD 集成** | GitHub Actions 中作为 Check 运行，审查结果标记为 Check Status |
| **误报反馈机制** | 开发者标记某条建议为误报，积累数据用于 Prompt 优化 |

---

## 技术栈

| 类别 | 技术 |
|------|------|
| 语言 | Go 1.26.3 |
| HTTP 框架 | [Gin](https://github.com/gin-gonic/gin) |
| AI Agent 框架 | [Pulse](https://github.com/Luo-root/pulse) |
| LLM | mimo-v2.5-pro (OpenAI 兼容 API) |
| 向量嵌入 | nomic-embed-text (Ollama 本地部署) |
| 数据库 | SQLite (GORM) |
| 向量索引 | HNSW |
| 浏览器自动化 | chromedp |
| 通知 | 飞书 Webhook |
| 容器化 | Docker |

---

## 许可证

本项目采用 [Apache License 2.0](LICENSE) 许可证。