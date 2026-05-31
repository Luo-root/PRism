# PRism 架构文档

## 1. 系统概述

PRism 是一个 AI 驱动的 GitHub Pull Request 代码审查助手，基于 [Pulse](https://github.com/Luo-root/pulse) AI Agent 框架构建。系统自动获取 PR 代码变更，通过多层级上下文采集和智能分析辅助开发者发现问题，生成可交互的 HTML 审查报告。

### 核心能力

| 能力 | 说明 |
|------|------|
| PR 变更总结 | 自动统计变更文件数、增删行数，生成变更概述和影响范围评估 |
| 风险代码识别 | 按 Critical / Warning / Suggestion / Nitpick 四级分类，识别安全漏洞、逻辑错误、性能隐患等 |
| Review 建议生成 | 对每条问题附带具体代码片段、修复建议和置信度标签 |
| 报告可视化 | 生成独立的 HTML 报告页面，支持折叠/展开、置信度标签、变更总结面板 |
| 实时流式输出 | 手动提交的审查支持 SSE 实时流式查看 Agent 推理过程 |

---

## 2. 整体架构

```
┌──────────────────────────────────────────────────────────────────┐
│                         接入层 (Gin HTTP)                         │
│                                                                  │
│  POST /webhook/github     ← GitHub Webhook 自动触发                │
│  POST /api/review         ← REST API 手动触发                      │
│  POST /review             ← 表单提交手动触发                         │
│  GET  /api/review/:.../stream ← SSE 实时流式                       │
│  GET  /reports             ← 报告列表（分页）                        │
│  GET  /reports/:filename   ← 单个报告查看                           │
└────────────────────────────┬─────────────────────────────────────┘
                             │
                             ▼
┌──────────────────────────────────────────────────────────────────┐
│                      调度层 (main.go)                             │
│                                                                  │
│  ┌──────────────┐    ┌──────────────┐    ┌─────────────────┐     │
│  │ WebhookH     │    │ ManualH      │    │ ReportH         │     │
│  │ (auto)       │    │ (manual+API) │    │ (list+serve)    │     │
│  └──────┬───────┘    └──────┬───────┘    └─────────────────┘     │
│         │                   │                                    │
│         ▼                   ▼                                    │
│  ┌──────────────────────────────────┐                            │
│  │       Review Queue (channel)     │  ← 带缓冲，容量 10            │
│  └──────────────────┬───────────────┘                            │
│                     │                                            │
│                     ▼                                            │
│  ┌──────────────────────────────────────────────────────────┐    │
│  │              startReviewWorker                           │    │
│  │                                                          │    │
│  │  ┌────────────────────────────────────────────────────┐  │    │
│  │  │ L0: Fetcher.Fetch() ─── GitHub API 并发拉取          │  │    │
│  │  │     → PR 元数据 (标题/描述/分支/作者)                   │  │   │
│  │  │     → 变更文件 + diff patch                          │  │   │
│  │  │     → 提交历史                                       │  │   │
│  │  └──────────────────────┬─────────────────────────────┘  │   │
│  │                         │                                │   │
│  │                    ┌────┴───┐                            │   │
│  │               ┌────┴────┐   │                            │   │
│  │           ┌───┴───┐     │   │                            │   │
│  │           │ Small │     │   │                            │   │
│  │           │  PR   │     │   │                            │   │
│  │           └───┬───┘     │   │                            │   │
│  │               │     ┌───┴───┴┐                           │   │
│  │               │     │  Large │                           │   │
│  │               │     │   PR   │                           │   │
│  │               │     └───┬────┘                           │   │
│  │               │         │                                │   │
│  │               ▼         ▼                                │   │
│  │  ┌────────────────┐  ┌─────────────────────────────────┐ │   │
│  │  │ 主 Agent       │  │ SplitIntoBatches                │  │   │
│  │  │ 直接审查        │  │    │                             │ │   │
│  │  │ (富 prompt)    │  │    ▼                            │  │   │
│  │  └────────┬───────┘  │ 并发批次 Agent (max 3)           │  │   │
│  │           │          │  batch1 → 临时 Agent (独立Client)│  │   │
│  │           │          │  batch2 → 临时 Agent (独立Client)│  │   │
│  │           │          │  batch3 → 临时 Agent (独立Client)│  │   │
│  │           │          │    │                            │ │   │
│  │           │          │    ▼                            │ │   │
│  │           │          │ BuildMergePrompt                │ │   │
│  │           │          └────────┬────────────────────────┘ │   │
│  │           │                   │                          │   │
│  │           └───────┬───────────┘                          │   │
│  │                   ▼                                      │   │
│  │  ┌──────────────────────────────────────────────────────┐│   │
│  │  │ L1: 主 Agent 推理                                     ││   │
│  │  │     → 调用 generate_pr_review_page 工具生成 HTML       ││   │
│  │  │     → 按需调用 sandbox 工具深挖上下文                    ││   │
│  │  ├──────────────────────────────────────────────────────┤│   │
│  │  │ L2: Memory Controller                                ││   │
│  │  │     → 短期记忆 (滑动窗口)                               │ │   │
│  │  │     → 长期记忆 (SQLite + HNSW 向量检索)                 │ │   │
│  │  │     → Skills 中的审查规范                              │ │   │
│  │  └──────────────────────┬───────────────────────────────┘ │   │
│  │                         │                                 │   │
│  │                         ▼                                 │   │
│  │              保存结果 → 飞书通知 (含报告链接)                  │   │
│  └──────────────────────────────────────────────────────────┘   │
└──────────────────────────────────────────────────────────────────┘
                             │
                             ▼
┌──────────────────────────────────────────────────────────────────┐
│                        基础设施层                                  │
│                                                                  │
│  ┌──────────────┐  ┌──────────────┐  ┌────────────────────────┐  │
│  │ SQLite       │  │ Ollama       │  │ GitHub API             │  │
│  │ (memory.db)  │  │ (embedder)   │  │ (PR/Files/Commits)     │  │
│  │ (prism.db)   │  │ nomic-embed  │  │                        │  │
│  └──────────────┘  └──────────────┘  └────────────────────────┘  │
│  ┌──────────────┐  ┌──────────────┐  ┌────────────────────────┐  │
│  │ OpenAI API   │  │ 飞书 Webhook │  │ HTML 报告文件系统         │  │
│  │ (mimo-v2.5)  │  │ (通知)       │  │ (output/pr-reviews/)    │  │
│  └──────────────┘  └──────────────┘  └────────────────────────┘  │
└──────────────────────────────────────────────────────────────────┘
```

---

## 3. 模型选择

### 主模型：mimo-v2.5-pro

选择理由：

| 维度 | 评估 |
|------|------|
| 代码理解能力 | 长上下文窗口支持完整 PR diff 输入，准确理解跨文件变更的语义关联 |
| 工具调用能力 | 原生支持 Function Calling，可精确调用 `generate_pr_review_page`、`sandbox_run_command` 等工具 |
| 结构化输出 | 能按 JSON Schema 约束输出分级问题列表，包括置信度、代码片段等结构化字段 |
| API 兼容性 | 兼容 OpenAI API 格式，通过 Pulse 框架的 `openai.ChatModel` 即可接入，无需额外适配 |
| 性价比 | 相比同级别模型在代码审查任务上具有较好的性价比 |

### 嵌入模型：nomic-embed-text

通过 Ollama 本地部署，用于长期记忆的语义向量化。选择理由：

- 本地推理，零网络延迟，无额外 API 成本
- 768 维向量，足以区分不同审查主题的语义差异
- 通过 Pulse 框架的 `OllamaEmbedder` 直接对接

### 模型配置

```dotenv
# 主模型
OPENAI_API_KEY="your_openai_api_key_here"
OPENAI_BASE_URL=https://token-plan-cn.xiaomimimo.com/v1
MODEL_NAME=mimo-v2.5-pro
THINK_ENABLED=false

# 嵌入模型
EMBEDDER_BASE_URL=http://localhost:11434
EMBEDDER_MODEL_ID=nomic-embed-text
EMBEDDING_DIMENSION=768
CHUNK_SIZE=1000
```

---

## 4. 上下文获取方式

PRism 采用**三层上下文架构**，兼顾信息完整性和 Token 效率。

### L0：Fetcher 预取层

`fetcher.Fetcher` 通过 GitHub API 并发拉取三类数据：

```
┌─────────────────┐  ┌─────────────────┐  ┌─────────────────┐
│ fetchPRMeta()   │  │ fetchFiles()    │  │ fetchCommits()  │
│                 │  │                 │  │                 │
│ - Title         │  │ - ChangedFile[] │  │ - CommitInfo[]  │
│ - Description   │  │ - Patch (diff)  │  │ - SHA           │
│ - Author        │  │ - Additions     │  │ - Message       │
│ - Base/Head     │  │ - Deletions     │  │ - Author        │
│ - State, Draft  │  │                 │  │ - Date          │
└────────┬────────┘  └────────┬────────┘  └────────┬────────┘
         │                    │                     │
         └────────────────────┼─────────────────────┘
                              ▼
                       PRContext 结构体
                              │
                              ▼
                    ToPrompt() 构建富 prompt
```

**并发拉取**：三个请求通过 goroutine 并发执行，任一失败则整体降级。

**Diff 截断策略**：

| 维度 | 限制 | 说明 |
|------|------|------|
| 单文件 diff | 8,000 字符 | 超出截断，附加 `[truncated, diff too large]` |
| 总 diff | 120,000 字符 | 超出后跳过剩余文件，附加截断提示 |
| 分批单文件 | 6,000 字符 | 分批审查场景更紧凑 |

**降级路径**：Fetcher 失败时，回退到 `PRKey.ToPrompt()` 精简 prompt（仅含仓库/PR 编号/链接），由 Agent 通过沙箱工具自行获取 diff。

### L1：Agent 按需深挖层

当 L0 的 Diff 因截断不完整时，Agent 在推理过程中按需调用沙箱工具：

| 工具 | 用途 | 场景 |
|------|------|------|
| `sandbox_run_command` + `cat <file>` | 读取文件完整源码 | Diff 显示 `[truncated]` |
| `sandbox_run_command` + `git log` | 查看提交详情 | 需要理解变更历史 |
| `sandbox_run_command` + `gh pr view` | 获取 PR 详情 | 补充 PR 描述 |
| `sandbox_run_command` + `gh issue view` | 查看关联 Issue | 理解变更背景 |

**按需原则**：Diff 已在上下文中时默认不调用工具，单次审查 API 调用不超过 30 次。

### L2：记忆层

通过 Pulse 框架的 `MemoryController` 管理三类记忆：

| 记忆类型 | 实现 | 作用 |
|----------|------|------|
| 系统提示词 | 文件加载 (`prompts/`) | 注入审查规则、安全指南、角色定义 |
| 短期记忆 | `WindowManager` 滑动窗口 | 当前会话的对话上下文（50 条消息 + 4096 Token 预留） |
| 长期记忆 | `GormStore` + HNSW 向量索引 | 跨会话的审查历史语义召回（Top 3） |

---

## 5. 大 PR 分批审查策略

当 PR 规模超过阈值时，系统自动触发分批并发审查。

### 判定条件

```go
// 触发分批的条件（满足任一）
files > 10  ||  totalPatchChars > 40000
```

### 分批规则

| 参数 | 值 | 说明 |
|------|-----|------|
| 每批文件数上限 | 8 | 单批次最多审查的文件数 |
| 每批 patch 字符上限 | 25,000 | 控制单批次 Token 消耗 |
| 最大并发批次 | 3 | 并发度上限，避免触发 API 限流 |
| 批次重试次数 | 2 | 限流错误时自动重试 |

### 并发安全设计

```
主 Agent (共享实例)
    │
    │  Agent.Send() 内部有 mu.Lock()
    │  → 串行执行，安全
    │
    ▼

批次 Agent (临时独立实例)
    │
    │  每个批次创建独立的：
    │  - openai.Client (独立 http.Client 实例)
    │  - MemoryController (无长期记忆)
    │  - ToolRegistry (空注册表)
    │  → 并发安全，无共享状态
    │
    ▼
batch1 ──┐
batch2 ──┼── semaphore(3) 限制并发
batch3 ──┘
    │
    ▼
BuildMergePrompt() → 主 Agent 合并 + 调用工具生成报告
```

### 容错机制

| 场景 | 处理 |
|------|------|
| 所有批次失败 | 降级到主 Agent 全量审查 |
| 单个批次失败 | 该批次标记错误，其余正常合并 |
| 限流错误 (429) | 等待 5 秒后重试，最多重试 2 次 |
| 上下文被截断 | 批次 prompt 中单文件截断为 6,000 字符 |

---

## 6. 误报与漏报控制

### 6.1 置信度评分

每条审查建议附带置信度标签：

| 级别 | 含义 | 前端展示 |
|------|------|----------|
| `high` | 非常确定是真实问题 | 绿色标签 |
| `medium` | 有一定把握但可能受上下文限制 | 琥珀色标签 |
| `low` | 仅为建议性质，可能误报 | 灰色标签 |

置信度由 AI 在 JSON Schema 约束下输出，漏填时默认 `medium`。

### 6.2 Prompt 约束

审查规则（`PRism Code Review Rules`）中明确要求：

- **"宁可漏报，不要误报"** — 降低误报率
- **"所有评论必须基于 Diff 中的实际代码，禁止臆测未展示的上下文"** — 防止无中生有
- **"避免使用'我觉得'、'可能'等模糊词汇，使用确定性工程语言"** — 提高精确度

### 6.3 分级分类体系

四级分类天然起到过滤作用——Agent 在标注严重程度时会自我审视每条建议的可靠性：

| 级别 | 准入门槛 |
|------|----------|
| Critical | 导致崩溃、数据丢失、安全漏洞 |
| Warning | 潜在 Bug、性能隐患、不符合规范 |
| Suggestion | 非强制的优化建议 |
| Nitpick | 风格、命名等微小改进 |

低级别的自然归类会过滤掉大部分不确定的"问题"。

### 6.4 分批去重

大 PR 分批审查后，`BuildMergePrompt` 指令中明确要求：

> "合并所有批次的审查结果，去除重复或相似的问题"

由主 Agent 在合并阶段进行跨批次去重。

---

## 7. 响应速度优化

### 7.1 并发上下文拉取

`Fetcher.Fetch()` 通过 3 个 goroutine 并发拉取 PR 元数据、文件变更、提交历史，总耗时等于最慢的单个请求。

### 7.2 分批并发审查

大 PR 拆分为最多 3 个并发批次，每个批次使用独立 Agent 实例。审查耗时从串行的 `T1 + T2 + T3` 降低为 `max(T1, T2, T3)`。

### 7.3 SSE 流式输出

手动提交的审查通过 `SendStream` 流式输出，用户无需等待完整审查结束即可看到实时进展：

```
fetching → running/batching → chunk → chunk → ... → done
```

### 7.4 按需深挖

Agent 默认基于预取的 Diff 完成审查，仅在 Diff 被截断或需要理解依赖时才调用沙箱工具，避免不必要的 API 调用开销。

### 7.5 关闭深度思考

审查场景默认关闭 Thinking 模式（`THINK_ENABLED=false`），减少模型推理时间。结构化审查任务更依赖精确的分类和输出，而非深度思考链。

---

## 8. 前端报告设计

### 报告页面 (`pr_review_template.html`)

| 区域 | 内容 |
|------|------|
| Header | PR 标题、编号、仓库链接、作者、审查时间 |
| Change Summary | 文件数、增删行数、变更概述、影响范围评估 |
| Stats Panel | 四级问题计数（Critical / Warning / Suggestion / Nitpick） |
| Issue Cards | 可折叠卡片，含标签、置信度、文件路径、行号、代码对比、修复建议 |
| Footer | PRism 品牌标识 |

### 报告列表 (`report_list.html`)

| 特性 | 说明 |
|------|------|
| 分页 | 每页 5 条，支持页码导航和省略号 |
| 排序 | 按生成时间严格倒序（基于文件名时间戳解析） |
| 导航 | 返回 `/review` 页面按钮 |

---

## 9. 项目结构

```
prism/
├── cmd/   
│   └── server/                    
│           └── main.go                  #   入口：路由注册、Worker 启动
├── prompts/                             # 系统提示词文件
│   ├── rules.md                         #   审查规则与分级标准
│   ├── safety.md                        #   安全指南
│   └── system_prompt.md                 #   角色定义与工作流程
├── skills/                              # Agent Skill 定义
│   └── github-1.0.0/                    #   GitHub CLI 技能
├── docs/
│   ├── architecture.md                  # 架构文档
│   └── api.md                           # api文档
├── output/
│   └── pr-reviews/                      # 生成的 HTML 报告
├── README.md                            # README 说明文档
└── internal/
    ├── config/
    │   ├── config.go                    # 环境变量配置加载
    │   └── config_test.go               # 环境变量配置加载测试     
    ├── fetcher/
    │   ├── fetcher.go                   # GitHub API 并发拉取 PR 上下文
    │   ├── prompt.go                    # PRContext → 富 prompt 构建
    │   └── batch.go                     # 分批逻辑 + 批次/合并 prompt 构建
    ├── handler/
    │   ├── webhook.go                   # GitHub Webhook 接收处理
    │   ├── manual_review.go             # 手动提交 + REST API + SSE 流
    │   ├── report_handler.go            # 报告列表 + 单个报告查看
    │   ├── review_page.go               # 审查提交页面渲染
    │   └── templates/                   # HTML 模板
    │       ├── review.html              #   审查提交页
    │       └── report_list.html         #   报告列表页
    ├── worker/
    │   ├── worker.go                    # Worker 单例管理 + 初始化
    │   └── batch_executor.go            # 临时批次 Agent 并发执行
    ├── model/
    │   └── chatmodel.go                 # ChatModel 初始化封装
    ├── store/
    │   ├── review.go                    # 审查记录持久化 (SQLite)
    │   ├── review_test.go               # 审查记录持久化 (SQLite)测试
    │   ├── review_result.go             # 审查记录持久化 (SQLite)
    │   ├── controller.go                # Memory Controller 初始化
    │   └── embedder.go                  # 向量嵌入初始化
    ├── sandbox/
    │   ├── sandbox.go                   # Sandbox 接口 + 配置定义
    │   ├── process.go                   # 子进程沙箱实现
    │   └── tools.go                     # 沙箱工具注册
    ├── skills/
    │   └── loader.go                    # Skill 加载器初始化
    ├── generate_report/
    │   ├── generate_report.go           # generate_pr_review_page 工具
    │   └── pr_review_template.html      # 审查报告 HTML 模板
    ├── task/
    │   └── task.go                      # ReviewTask + TaskManager (SSE 支撑)
    ├── webhook/
    │   └── payload.go                   # Webhook 验签 + Payload 解析
    └── notifier/
           ├── feishu.go                 # 飞书 Webhook 通知
           └── feishu_test.go            # 飞书 Webhook 通知测试   
```

---

## 10. 数据流

### 自动触发 (Webhook)

```
GitHub PR 事件
  → POST /webhook/github
  → 验签 + 解析 Payload
  → PRKey 写入 reviewQueue
  → Worker 消费:
      Fetcher.Fetch() → PRContext
      判断是否分批
      → 小 PR: 主 Agent.Send(富 prompt)
      → 大 PR: 并发批次审查 → 主 Agent.Send(合并 prompt)
      Agent 调用 generate_pr_review_page 工具
      → HTML 文件写入 output/pr-reviews/
      → ReviewRecord 写入 SQLite
      → 飞书通知 (含报告链接)
```

### 手动触发 (API + SSE)

```
用户提交 PR URL
  → POST /api/review (或 POST /review)
  → 解析 URL → owner/repo/number
  → TaskManager.GetOrCreate() → ReviewTask
  → PRKey 写入 reviewQueue
  → 返回 task 信息

客户端连接 SSE
  → GET /api/review/:owner/:repo/:number/stream
  → TaskManager.Get() → ReviewTask
  → Subscribe() 重放历史事件
  → 实时接收:
      status(fetching) → status(running) → chunk → tool_call → ... → done
  → 自动关闭连接
```

---

## 11. 未来扩展方向

| 方向 | 说明 |
|------|------|
| **多代码托管平台** | 抽象 `CodeHostingProvider` 接口，支持 GitLab、Bitbucket、Gitee 等 |
| **增量审查** | 仅审查新增 commit 的变更（`ActionSynchronize` 场景），复用历史审查结果 |
| **自定义审查规则** | 支持项目级 `.prism.yml` 配置文件，允许团队自定义审查维度和分级标准 |
| **Review Comment 集成** | 通过 GitHub API 将审查建议直接写为 PR Review Comment，支持行内讨论 |
| **多模型对比** | 同一 PR 用不同模型审查，对比分析结果差异，提高审查覆盖率 |
| **审查知识库** | 积累团队审查历史，通过 RAG 召回相似代码审查案例，提升一致性和准确性 |
| **CI/CD 集成** | GitHub Actions 中作为 Check 运行，审查结果标记为 Check Status |
| **误报反馈机制** | 开发者可标记某条建议为误报，积累数据用于 Prompt 优化 |