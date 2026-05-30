package fetcher

import (
	"fmt"
	"strings"
	"time"
)

// ============================================================================
// 分批阈值与限制
// ============================================================================

const (
	// SmallPRMaxFiles 文件数不超过此值，走单 Agent
	SmallPRMaxFiles = 10
	// SmallPRMaxPatchChar 总 patch 字符数不超过此值，走单 Agent
	SmallPRMaxPatchChar = 40000

	// BatchMaxFiles 每批最多文件数
	BatchMaxFiles = 8
	// BatchMaxPatchChars 每批 patch 总字符上限
	BatchMaxPatchChars = 25000
	// BatchMaxPatchPerFile 单文件 diff 截断
	BatchMaxPatchPerFile = 6000
)

// NeedsBatching 判断 PR 是否需要分批审查
func NeedsBatching(prCtx *PRContext) bool {
	if prCtx == nil {
		return false
	}
	if len(prCtx.ChangedFiles) > SmallPRMaxFiles {
		return true
	}
	total := 0
	for _, f := range prCtx.ChangedFiles {
		total += len(f.Patch)
	}
	return total > SmallPRMaxPatchChar
}

// SplitIntoBatches 将文件按数量和 patch 大小分批
func SplitIntoBatches(files []ChangedFile) [][]ChangedFile {
	if len(files) == 0 {
		return nil
	}

	// 防御性校验
	if BatchMaxFiles <= 0 {
		return [][]ChangedFile{files}
	}

	var batches [][]ChangedFile
	var batch []ChangedFile
	batchPatchSize := 0

	for _, f := range files {
		needNewBatch := len(batch) >= BatchMaxFiles ||
			(len(batch) > 0 && batchPatchSize+len(f.Patch) > BatchMaxPatchChars)

		if needNewBatch {
			batches = append(batches, batch)
			batch = nil
			batchPatchSize = 0
		}

		batch = append(batch, f)
		batchPatchSize += len(f.Patch)
	}

	if len(batch) > 0 {
		batches = append(batches, batch)
	}

	return batches
}

// ============================================================================
// 批次 Prompt
// ============================================================================

// BuildBatchPrompt 构建单批次的审查 prompt
func BuildBatchPrompt(prCtx *PRContext, files []ChangedFile,
	owner, repo string, number int, batchIdx, totalBatches int) string {

	if prCtx == nil {
		return ""
	}

	var sb strings.Builder

	sb.WriteString("## PR 批次审查任务\n\n")
	sb.WriteString(fmt.Sprintf("这是 PR #%d 的第 %d/%d 批文件审查。\n\n", number, batchIdx, totalBatches))

	// PR 基本信息（精简）
	sb.WriteString("### PR 基本信息\n")
	sb.WriteString(fmt.Sprintf("- 仓库: %s/%s\n", owner, repo))
	sb.WriteString(fmt.Sprintf("- PR #%d: %s\n", number, prCtx.Title))
	sb.WriteString(fmt.Sprintf("- 作者: %s\n", prCtx.Author))
	sb.WriteString(fmt.Sprintf("- 分支: `%s` → `%s`\n", prCtx.HeadBranch, prCtx.BaseBranch))
	if prCtx.Description != "" {
		desc := prCtx.Description
		if len(desc) > 500 {
			desc = desc[:500] + "..."
		}
		sb.WriteString(fmt.Sprintf("- 描述: %s\n", desc))
	}

	// 本批次文件列表
	sb.WriteString(fmt.Sprintf("\n### 本批次文件 (%d 个)\n", len(files)))
	for _, f := range files {
		sb.WriteString(fmt.Sprintf("- `%s` (%s) +%d -%d\n", f.Filename, f.Status, f.Additions, f.Deletions))
	}

	// Diff
	sb.WriteString("\n### 代码变更\n\n")
	for _, f := range files {
		if f.Patch == "" {
			continue
		}
		sb.WriteString(fmt.Sprintf("#### `%s`\n```diff\n", f.Filename))
		patch := f.Patch
		if len(patch) > BatchMaxPatchPerFile {
			patch = patch[:BatchMaxPatchPerFile] + "\n... [truncated]"
		}
		sb.WriteString(patch)
		sb.WriteString("\n```\n\n")
	}

	// 审查指令
	sb.WriteString("### 审查要求\n\n")
	sb.WriteString("请对上述文件的代码变更进行审查。\n\n")
	sb.WriteString("分类标准：\n")
	sb.WriteString("- **Critical**: 崩溃、数据丢失、安全漏洞\n")
	sb.WriteString("- **Warning**: 潜在 bug、性能问题、错误处理不当\n")
	sb.WriteString("- **Suggestion**: 更好的实现方式、代码优化\n")
	sb.WriteString("- **Nitpick**: 命名、格式、注释等风格问题\n\n")
	sb.WriteString("对每个问题按如下格式输出：\n\n")
	sb.WriteString("```\n")
	sb.WriteString("[Critical/Warning/Suggestion/Nitpick] 文件名:行号\n")
	sb.WriteString("标题: 简短标题\n")
	sb.WriteString("描述: 详细描述\n")
	sb.WriteString("当前代码:\n```\n代码片段\n```\n")
	sb.WriteString("建议修复:\n```\n修复代码\n```\n")
	sb.WriteString("置信度: high/medium/low\n")
	sb.WriteString("```\n\n")
	sb.WriteString("如果某文件没有问题，不需要输出。宁可漏报，不要误报。\n")

	return sb.String()
}

// BuildMergePrompt 构建合并 prompt，交给主 Agent 汇总并调用工具生成报告
func BuildMergePrompt(prCtx *PRContext, batchOutputs []BatchOutput,
	owner, repo string, number int, url string) string {

	if prCtx == nil {
		return ""
	}

	var sb strings.Builder

	sb.WriteString("## PR Review 报告生成任务\n\n")
	sb.WriteString("以下是各批次的审查结果。请合并、去重后，调用 `generate_pr_review_page` 工具生成最终报告。\n\n")

	// PR 基本信息
	sb.WriteString("### PR 基本信息\n")
	sb.WriteString(fmt.Sprintf("- 仓库: %s/%s\n", owner, repo))
	sb.WriteString(fmt.Sprintf("- PR #%d: %s\n", number, prCtx.Title))
	sb.WriteString(fmt.Sprintf("- 作者: %s\n", prCtx.Author))
	sb.WriteString(fmt.Sprintf("- 分支: `%s` → `%s`\n", prCtx.HeadBranch, prCtx.BaseBranch))
	sb.WriteString(fmt.Sprintf("- 变更: %d 文件, +%d -%d\n",
		len(prCtx.ChangedFiles), prCtx.TotalAdded, prCtx.TotalDeleted))
	if prCtx.Description != "" {
		sb.WriteString(fmt.Sprintf("- 描述: %s\n", prCtx.Description))
	}

	// 提交历史
	if len(prCtx.Commits) > 0 {
		sb.WriteString("\n### 提交历史\n")
		for _, c := range prCtx.Commits {
			sb.WriteString(fmt.Sprintf("- `%s` %s\n", c.SHA, c.Message))
		}
	}

	// 各批次结果
	sb.WriteString("\n### 各批次审查结果\n\n")
	for _, out := range batchOutputs {
		sb.WriteString(fmt.Sprintf("**批次 %d** (文件: %s):\n\n",
			out.BatchIndex+1, strings.Join(out.FileNames, ", ")))

		if out.Err != nil {
			sb.WriteString(fmt.Sprintf("审查失败: %s\n\n", out.Err.Error()))
			continue
		}

		content := out.Content
		if len(content) > 5000 {
			content = content[:5000] + "\n... [output truncated]"
		}
		sb.WriteString(content)
		sb.WriteString("\n\n---\n\n")
	}

	// 操作指令
	sb.WriteString("### 请执行以下操作\n\n")
	sb.WriteString("1. 合并所有批次的审查结果，去除重复或相似的问题\n")
	sb.WriteString("2. 对每条问题评估置信度 (high/medium/low)\n")
	sb.WriteString("3. 生成 PR 变更总结\n")
	sb.WriteString("4. 调用 `generate_pr_review_page` 工具生成报告\n\n")
	sb.WriteString("调用工具时使用以下参数：\n")
	sb.WriteString(fmt.Sprintf("- repo_name: \"%s/%s\"\n", owner, repo))
	sb.WriteString(fmt.Sprintf("- pr_number: %d\n", number))
	sb.WriteString(fmt.Sprintf("- pr_title: %q\n", prCtx.Title))
	sb.WriteString(fmt.Sprintf("- pr_link: %q\n", url))
	sb.WriteString(fmt.Sprintf("- author: %q\n", prCtx.Author))
	sb.WriteString(fmt.Sprintf("- timestamp: %q\n", time.Now().Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("- summary.files_changed: %d\n", len(prCtx.ChangedFiles)))
	sb.WriteString(fmt.Sprintf("- summary.lines_added: %d\n", prCtx.TotalAdded))
	sb.WriteString(fmt.Sprintf("- summary.lines_deleted: %d\n", prCtx.TotalDeleted))
	sb.WriteString("- summary.overview: (你生成的概述)\n")
	sb.WriteString("- summary.impact_scope: (你生成的影响评估)\n")

	return sb.String()
}

// BatchOutput 批次审查的输出结果（fetcher 层只定义结构，不涉及 Agent）
type BatchOutput struct {
	BatchIndex int
	FileNames  []string
	Content    string
	Err        error
}
