package generate_report

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"github.com/Luo-root/pulse/components/tools"
)

//go:embed pr_review_template.html
var prReviewTemplateFS embed.FS

// ============================================================================
// 模板数据结构
// ============================================================================

// IssueData 单个问题卡片的数据
type IssueData struct {
	Expanded      bool   `json:"expanded"`
	FileName      string `json:"file_name"`
	LineNumber    int    `json:"line_number"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	CurrentCode   string `json:"current_code"`
	SuggestedCode string `json:"suggested_code"`
	Confidence    string `json:"confidence"` // high, medium, low
}

// PRSummaryData PR 变更总结数据
type PRSummaryData struct {
	FilesChanged int    `json:"files_changed"`
	LinesAdded   int    `json:"lines_added"`
	LinesDeleted int    `json:"lines_deleted"`
	Overview     string `json:"overview"`
	ImpactScope  string `json:"impact_scope"`
}

// PRReviewData 填充模板所需的完整数据
type PRReviewData struct {
	RepoName       string         `json:"repo_name"`
	PRNumber       int            `json:"pr_number"`
	PRTitle        string         `json:"pr_title"`
	PRLink         string         `json:"pr_link"`
	Author         string         `json:"author"`
	Timestamp      time.Time      `json:"-"`
	Summary        *PRSummaryData `json:"summary"`
	CriticalCount  int            `json:"critical_count"`
	WarningCount   int            `json:"warning_count"`
	InfoCount      int            `json:"info_count"`
	NitpickCount   int            `json:"nitpick_count"`
	CriticalIssues []IssueData    `json:"critical_issues"`
	WarningIssues  []IssueData    `json:"warning_issues"`
	InfoIssues     []IssueData    `json:"info_issues"`
	NitpickIssues  []IssueData    `json:"nitpick_issues"`
}

// GenerateResult 工具返回的结果
type GenerateResult struct {
	FilePath      string `json:"file_path"`
	CriticalCount int    `json:"critical_count"`
	WarningCount  int    `json:"warning_count"`
	InfoCount     int    `json:"info_count"`
	NitpickCount  int    `json:"nitpick_count"`
	TotalIssues   int    `json:"total_issues"`
	Message       string `json:"message"`
}

// ============================================================================
// 默认输出目录
// ============================================================================

const defaultOutputDir = "output/pr-reviews"

// getOutputDir 获取输出目录（优先环境变量，否则用默认值）
func getOutputDir() string {
	if dir := os.Getenv("PR_REVIEW_OUTPUT_DIR"); dir != "" {
		return dir
	}
	return defaultOutputDir
}

// ============================================================================
// 核心渲染逻辑
// ============================================================================

// GeneratePRReviewPage 接收参数，渲染模板，保存文件，返回结果
func GeneratePRReviewPage(args map[string]any) (*GenerateResult, error) {
	// --- 解析基础字段 ---
	data := &PRReviewData{}

	if v, ok := args["repo_name"].(string); ok {
		data.RepoName = v
	} else {
		return nil, fmt.Errorf("missing or invalid required field: repo_name")
	}

	if v, ok := toInt(args["pr_number"]); ok {
		data.PRNumber = v
	} else {
		return nil, fmt.Errorf("missing or invalid required field: pr_number")
	}

	if v, ok := args["pr_title"].(string); ok {
		data.PRTitle = v
	} else {
		return nil, fmt.Errorf("missing or invalid required field: pr_title")
	}

	if v, ok := args["pr_link"].(string); ok {
		data.PRLink = v
	} else {
		return nil, fmt.Errorf("missing or invalid required field: pr_link")
	}

	if v, ok := args["author"].(string); ok {
		data.Author = v
	} else {
		return nil, fmt.Errorf("missing or invalid required field: author")
	}

	if v, ok := args["timestamp"].(string); ok {
		ts, err := time.Parse("2006-01-02 15:04:05", v)
		if err != nil {
			return nil, fmt.Errorf("invalid timestamp format, expected YYYY-MM-DD HH:mm:ss: %w", err)
		}
		data.Timestamp = ts
	} else {
		data.Timestamp = time.Now()
	}

	// --- 解析变更总结（可选） ---
	if summaryRaw, ok := args["summary"]; ok && summaryRaw != nil {
		if summaryMap, ok := summaryRaw.(map[string]any); ok {
			summary := &PRSummaryData{}
			if v, ok := toInt(summaryMap["files_changed"]); ok {
				summary.FilesChanged = v
			}
			if v, ok := toInt(summaryMap["lines_added"]); ok {
				summary.LinesAdded = v
			}
			if v, ok := toInt(summaryMap["lines_deleted"]); ok {
				summary.LinesDeleted = v
			}
			summary.Overview = toString(summaryMap["overview"])
			summary.ImpactScope = toString(summaryMap["impact_scope"])
			data.Summary = summary
		}
	}

	// --- 计数 ---
	if v, ok := toInt(args["critical_count"]); ok {
		data.CriticalCount = v
	}
	if v, ok := toInt(args["warning_count"]); ok {
		data.WarningCount = v
	}
	if v, ok := toInt(args["info_count"]); ok {
		data.InfoCount = v
	}
	if v, ok := toInt(args["nitpick_count"]); ok {
		data.NitpickCount = v
	}

	// --- 解析 issue 列表 ---
	data.CriticalIssues = parseIssueList(args["critical_issues"])
	data.WarningIssues = parseIssueList(args["warning_issues"])
	data.InfoIssues = parseIssueList(args["info_issues"])
	data.NitpickIssues = parseIssueList(args["nitpick_issues"])

	// --- 渲染模板 ---
	tmplData, err := prReviewTemplateFS.ReadFile("pr_review_template.html")
	if err != nil {
		return nil, fmt.Errorf("failed to read embedded template: %w", err)
	}

	tmpl, err := template.New("pr_review").Parse(string(tmplData))
	if err != nil {
		return nil, fmt.Errorf("failed to parse template: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("failed to execute template: %w", err)
	}

	// --- 保存文件 ---
	outputDir := getOutputDir()
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create output directory: %w", err)
	}

	fileName := buildFileName(data.RepoName, data.PRNumber, data.Timestamp)
	filePath := filepath.Join(outputDir, fileName)

	if err := os.WriteFile(filePath, buf.Bytes(), 0644); err != nil {
		return nil, fmt.Errorf("failed to write file: %w", err)
	}

	total := data.CriticalCount + data.WarningCount + data.InfoCount + data.NitpickCount

	return &GenerateResult{
		FilePath:      filePath,
		CriticalCount: data.CriticalCount,
		WarningCount:  data.WarningCount,
		InfoCount:     data.InfoCount,
		NitpickCount:  data.NitpickCount,
		TotalIssues:   total,
		Message:       fmt.Sprintf("PR review page generated successfully at: %s", filePath),
	}, nil
}

// buildFileName 生成唯一文件名: pr-review-{repo}-{number}-{yyyyMMdd_HHmmss}.html
func buildFileName(repoName string, prNumber int, ts time.Time) string {
	sanitized := strings.ReplaceAll(repoName, "/", "-")
	sanitized = strings.ReplaceAll(sanitized, "\\", "-")
	sanitized = strings.ReplaceAll(sanitized, " ", "_")
	return fmt.Sprintf("pr-review-%s-%d-%s.html", sanitized, prNumber, ts.Format("20060102_150405"))
}

// ============================================================================
// 辅助函数
// ============================================================================

// parseIssueList 从 any 类型解析出 []IssueData
func parseIssueList(v any) []IssueData {
	if v == nil {
		return nil
	}

	rawList, ok := v.([]any)
	if !ok {
		return nil
	}

	issues := make([]IssueData, 0, len(rawList))
	for _, item := range rawList {
		itemMap, ok := item.(map[string]any)
		if !ok {
			continue
		}

		issue := IssueData{
			Expanded:      toBool(itemMap["expanded"]),
			FileName:      toString(itemMap["file_name"]),
			LineNumber:    mustToInt(itemMap["line_number"]),
			Title:         toString(itemMap["title"]),
			Description:   toString(itemMap["description"]),
			CurrentCode:   toString(itemMap["current_code"]),
			SuggestedCode: toString(itemMap["suggested_code"]),
			Confidence:    toString(itemMap["confidence"]),
		}

		// 兜底：AI 漏填 confidence 时默认 medium
		if issue.Confidence == "" {
			issue.Confidence = "medium"
		}

		issues = append(issues, issue)
	}

	return issues
}

// toInt 将 JSON 的 float64 或其他数值类型转为 int
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	case int:
		return n, true
	case int64:
		return int(n), true
	default:
		return 0, false
	}
}

func mustToInt(v any) int {
	i, _ := toInt(v)
	return i
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func toBool(v any) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

// ============================================================================
// Tool Handler + 注册
// ============================================================================

// generatePRReviewParams 参数 Schema（发给模型用）
var generatePRReviewParams = map[string]any{
	"type":     "object",
	"required": []string{"repo_name", "pr_number", "pr_title", "pr_link", "author", "timestamp"},
	"properties": map[string]any{
		"repo_name": map[string]any{
			"type":        "string",
			"description": "仓库名称，如 org/repo",
		},
		"pr_number": map[string]any{
			"type":        "integer",
			"description": "PR 编号",
		},
		"pr_title": map[string]any{
			"type":        "string",
			"description": "PR 标题",
		},
		"pr_link": map[string]any{
			"type":        "string",
			"description": "PR 链接 URL",
		},
		"author": map[string]any{
			"type":        "string",
			"description": "PR 作者",
		},
		"timestamp": map[string]any{
			"type":        "string",
			"description": "审查时间，格式 YYYY-MM-DD HH:mm:ss",
		},
		"summary": map[string]any{
			"type":        "object",
			"description": "PR 变更总结",
			"properties": map[string]any{
				"files_changed": map[string]any{
					"type":        "integer",
					"description": "变更文件数量",
				},
				"lines_added": map[string]any{
					"type":        "integer",
					"description": "新增行数",
				},
				"lines_deleted": map[string]any{
					"type":        "integer",
					"description": "删除行数",
				},
				"overview": map[string]any{
					"type":        "string",
					"description": "变更核心目的概述",
				},
				"impact_scope": map[string]any{
					"type":        "string",
					"description": "影响范围评估",
				},
			},
		},
		"critical_count": map[string]any{
			"type":        "integer",
			"description": "Critical 级别问题数量",
		},
		"warning_count": map[string]any{
			"type":        "integer",
			"description": "Warning 级别问题数量",
		},
		"info_count": map[string]any{
			"type":        "integer",
			"description": "Suggestion 级别问题数量",
		},
		"nitpick_count": map[string]any{
			"type":        "integer",
			"description": "Nitpick 级别问题数量",
		},
		"critical_issues": issueArraySchema("Critical"),
		"warning_issues":  issueArraySchema("Warning"),
		"info_issues":     issueArraySchema("Suggestion"),
		"nitpick_issues":  issueArraySchema("Nitpick"),
	},
}

// issueArraySchema 构建 issue 数组的 JSON Schema
func issueArraySchema(severity string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": severity + " 级别问题列表",
		"items": map[string]any{
			"type":     "object",
			"required": []string{"file_name", "line_number", "title", "description", "current_code", "suggested_code", "confidence"},
			"properties": map[string]any{
				"expanded": map[string]any{
					"type":        "boolean",
					"description": "是否默认展开",
				},
				"file_name": map[string]any{
					"type":        "string",
					"description": "文件路径",
				},
				"line_number": map[string]any{
					"type":        "integer",
					"description": "行号",
				},
				"title": map[string]any{
					"type":        "string",
					"description": "问题标题",
				},
				"description": map[string]any{
					"type":        "string",
					"description": "问题描述",
				},
				"current_code": map[string]any{
					"type":        "string",
					"description": "当前代码片段",
				},
				"suggested_code": map[string]any{
					"type":        "string",
					"description": "建议修复代码",
				},
				"confidence": map[string]any{
					"type":        "string",
					"enum":        []string{"high", "medium", "low"},
					"description": "置信度：high=非常确定是真实问题，medium=有一定把握但可能受上下文限制，low=仅为建议性质，可能误报",
				},
			},
		},
	}
}

// GeneratePRReviewToolHandler ToolHandler 实现
func GeneratePRReviewToolHandler(ctx context.Context, args map[string]any) (any, error) {
	return GeneratePRReviewPage(args)
}

// RegisterPRReviewTools 注册 PR Review 工具
func RegisterPRReviewTools(registry *tools.ToolRegistry) {
	registry.MustRegister(tools.ToolMetadata{
		Name:        "generate_pr_review_page",
		Description: "生成 PR Code Review 报告页面。接收 PR 基本信息和各严重级别的问题列表，渲染为完整的 HTML 页面并保存到 output/pr-reviews 目录。返回生成文件的路径和问题统计。",
		Parameters:  generatePRReviewParams,
		Permission:  tools.PermReadWrite,
		Category:    "code_review",
		Version:     "1.0.0",
		Tags:        []string{"code_review", "pr", "html", "report"},
		Timeout:     15 * time.Second,
	}, GeneratePRReviewToolHandler)
}
