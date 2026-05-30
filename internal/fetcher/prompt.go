package fetcher

import (
	"fmt"
	"strings"
)

const (
	// MaxPatchSizePerFile 单文件 diff 最大字符数，超出截断
	MaxPatchSizePerFile = 8000
	// MaxTotalDiffSize 总 diff 最大字符数，超出截断
	MaxTotalDiffSize = 120000
)

// ToPrompt 将预取的上下文转换为富 prompt，供 Agent 审查
func (ctx *PRContext) ToPrompt(owner, repo string, number int, url string) string {
	var sb strings.Builder

	// ---- PR 基本信息 ----
	sb.WriteString("## Pull Request 审查任务\n\n")
	sb.WriteString("### 基本信息\n")
	sb.WriteString(fmt.Sprintf("- **仓库**: %s/%s\n", owner, repo))
	sb.WriteString(fmt.Sprintf("- **PR 编号**: #%d\n", number))
	sb.WriteString(fmt.Sprintf("- **PR 链接**: %s\n", url))
	sb.WriteString(fmt.Sprintf("- **标题**: %s\n", ctx.Title))
	sb.WriteString(fmt.Sprintf("- **作者**: %s\n", ctx.Author))
	sb.WriteString(fmt.Sprintf("- **分支**: `%s` → `%s`\n", ctx.HeadBranch, ctx.BaseBranch))
	if ctx.Draft {
		sb.WriteString("- **状态**: Draft\n")
	}
	if ctx.Description != "" {
		sb.WriteString(fmt.Sprintf("\n### PR 描述\n%s\n", ctx.Description))
	}

	// ---- 变更统计 ----
	sb.WriteString(fmt.Sprintf("\n### 变更概览\n共修改 **%d** 个文件，**+%d / -%d** 行\n\n",
		len(ctx.ChangedFiles), ctx.TotalAdded, ctx.TotalDeleted))

	sb.WriteString("| 文件 | 状态 | 增 | 删 |\n")
	sb.WriteString("|------|------|---|---|\n")
	for _, f := range ctx.ChangedFiles {
		sb.WriteString(fmt.Sprintf("| `%s` | %s | +%d | -%d |\n",
			f.Filename, f.Status, f.Additions, f.Deletions))
	}

	// ---- 提交历史 ----
	if len(ctx.Commits) > 0 {
		sb.WriteString("\n### 提交历史\n")
		for _, c := range ctx.Commits {
			sb.WriteString(fmt.Sprintf("- `%s` %s (%s)\n", c.SHA, c.Message, c.Author))
		}
	}

	// ---- Diff 内容 ----
	sb.WriteString("\n### 代码变更 (Diff)\n\n")
	totalDiffSize := 0
	truncated := false

	for _, f := range ctx.ChangedFiles {
		if f.Patch == "" {
			continue
		}

		header := fmt.Sprintf("#### `%s` (%s)\n```diff\n", f.Filename, f.Status)
		footer := "```\n\n"

		patch := f.Patch
		if len(patch) > MaxPatchSizePerFile {
			patch = patch[:MaxPatchSizePerFile]
			patch += "\n... [truncated, diff too large]"
		}

		entrySize := len(header) + len(patch) + len(footer)
		if totalDiffSize+entrySize > MaxTotalDiffSize {
			truncated = true
			break
		}

		sb.WriteString(header)
		sb.WriteString(patch)
		sb.WriteString(footer)
		totalDiffSize += entrySize
	}

	if truncated {
		sb.WriteString("\n> **注意**: diff 内容过长已被截断，部分文件变更未展示。如需查看完整 diff，请使用工具获取。\n")
	}

	// ---- 审查指引 ----
	sb.WriteString("\n### 审查指引\n")
	sb.WriteString("请从以下维度进行代码审查：\n")
	sb.WriteString("1. **正确性**: 逻辑是否正确，边界条件是否处理\n")
	sb.WriteString("2. **安全性**: 是否存在安全漏洞（注入、越权、敏感信息泄露）\n")
	sb.WriteString("3. **性能**: 是否有性能隐患（N+1查询、内存泄漏、阻塞调用）\n")
	sb.WriteString("4. **可维护性**: 代码风格、命名、复杂度、重复代码\n")
	sb.WriteString("5. **架构**: 是否符合项目现有架构模式，改动影响面是否可控\n")
	sb.WriteString("\n如果需要查看某个文件的完整源码或其他关联文件，请使用提供的工具获取。\n")

	return sb.String()
}
