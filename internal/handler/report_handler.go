package handler

import (
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

//go:embed templates/report_list.html
var reportListHTML embed.FS

// ============================================================================
// 数据结构
// ============================================================================

// ReportItem 列表中单个报告条目
type ReportItem struct {
	FileName    string // 原始文件名
	RepoName    string // 仓库名（文件名中以 - 替代 /）
	PRNumber    string // PR 编号
	GitHubURL   string // GitHub PR 链接
	DisplayTime string // 格式化后的时间
	ViewURL     string // 页面访问路径
}

// ReportListData 传给模板的数据
type ReportListData struct {
	Reports    []ReportItem
	TotalCount int
}

// ============================================================================
// Handler
// ============================================================================

// ReportHandler 负责报告列表和单个报告的访问
type ReportHandler struct {
	outputDir string
}

// NewReportHandler 创建报告处理器
// outputDir: 报告文件存放目录（需与 generate_pr_review_page 工具的输出目录一致）
func NewReportHandler(outputDir string) *ReportHandler {
	return &ReportHandler{outputDir: outputDir}
}

// ListReports 渲染报告列表页 GET /reports
func (h *ReportHandler) ListReports(c *gin.Context) {
	reports := h.scanReports()

	data := ReportListData{
		Reports:    reports,
		TotalCount: len(reports),
	}

	tmpl, err := template.ParseFS(reportListHTML, "templates/report_list.html")
	if err != nil {
		c.String(http.StatusInternalServerError, "Failed to load report list template")
		return
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(c.Writer, data); err != nil {
		c.String(http.StatusInternalServerError, "Failed to render report list")
	}
}

// ServeReport 返回单个报告 HTML 文件 GET /reports/:filename
func (h *ReportHandler) ServeReport(c *gin.Context) {
	filename := c.Param("filename")

	// 安全校验：防止路径穿越
	if strings.Contains(filename, "..") || strings.ContainsAny(filename, `/\`) {
		c.String(http.StatusBadRequest, "Invalid filename")
		return
	}
	if !strings.HasSuffix(filename, ".html") {
		c.String(http.StatusBadRequest, "Only .html files are allowed")
		return
	}

	filePath := filepath.Join(h.outputDir, filename)

	// 二次校验：解析后的绝对路径必须在 outputDir 内
	absPath, _ := filepath.Abs(filePath)
	absDir, _ := filepath.Abs(h.outputDir)
	if !strings.HasPrefix(absPath, absDir+string(os.PathSeparator)) {
		c.String(http.StatusForbidden, "Access denied")
		return
	}

	if _, err := os.Stat(absPath); os.IsNotExist(err) {
		c.String(http.StatusNotFound, "Report not found")
		return
	}

	c.Header("Content-Type", "text/html; charset=utf-8")
	c.File(absPath)
}

// ============================================================================
// 文件系统扫描与文件名解析
// ============================================================================

// scanReports 扫描输出目录，解析文件名，返回按时间倒序排列的报告列表
func (h *ReportHandler) scanReports() []ReportItem {
	entries, err := os.ReadDir(h.outputDir)
	if err != nil {
		return nil
	}

	var reports []ReportItem

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "pr-review-") || !strings.HasSuffix(name, ".html") {
			continue
		}

		repo, prNum, ts, ok := parseReportFileName(name)
		if !ok {
			continue
		}

		reports = append(reports, ReportItem{
			FileName:    name,
			RepoName:    repo,
			PRNumber:    prNum,
			GitHubURL:   fmt.Sprintf("https://github.com/%s/pull/%s", repo, prNum),
			DisplayTime: formatTimestamp(ts),
			ViewURL:     "/reports/" + name,
		})
	}

	// 按文件名倒序（文件名含时间戳，效果等同于按时间倒序，最新的排最前）
	sort.Slice(reports, func(i, j int) bool {
		return reports[i].FileName > reports[j].FileName
	})

	return reports
}

// parseReportFileName 从文件名解析仓库名、PR 编号、时间戳
// 文件名格式: pr-review-{sanitized_repo}-{prNumber}_{yyyyMMdd_HHmmss}.html
//
//	其中 sanitized_repo 是把原始 repo 的 / 全部替换为 -
//	解析策略：从右向左——最后一段是时间戳（含 _，固定 15 字符），
//	倒数第二段是纯数字 PR 编号，其余段拼回即为仓库名
func parseReportFileName(filename string) (repo, prNum, ts string, ok bool) {
	name := strings.TrimSuffix(filename, ".html")
	name = strings.TrimPrefix(name, "pr-review-")

	parts := strings.Split(name, "-")
	if len(parts) < 3 {
		return "", "", "", false
	}

	// 最后一段：时间戳 yyyyMMdd_HHmmss（15 字符，含下划线）
	last := parts[len(parts)-1]
	if len(last) != 15 || !strings.Contains(last, "_") {
		return "", "", "", false
	}
	ts = last

	// 倒数第二段：PR 编号（纯数字）
	pr := parts[len(parts)-2]
	if _, err := strconv.Atoi(pr); err != nil {
		return "", "", "", false
	}
	prNum = pr

	// 剩余段：仓库名
	repo = strings.Join(parts[:len(parts)-2], "-")

	return repo, prNum, ts, true
}

// formatTimestamp 将 yyyyMMdd_HHmmss 转为 yyyy-MM-dd HH:mm:ss
func formatTimestamp(raw string) string {
	// raw = "20250601_143000"  →  "2025-06-01 14:30:00"
	if len(raw) != 15 {
		return raw
	}
	return raw[:4] + "-" + raw[4:6] + "-" + raw[6:8] + " " +
		raw[9:11] + ":" + raw[11:13] + ":" + raw[13:15]
}

// FindReportURL 查找指定仓库和 PR 编号的最新报告，返回可访问的 URL 路径
// 找不到时返回空字符串
func (h *ReportHandler) FindReportURL(owner, repo string, prNumber int) string {
	reports := h.scanReports()
	targetRepo := strings.ReplaceAll(owner+"/"+repo, "/", "-")
	targetPR := fmt.Sprintf("%d", prNumber)

	for _, r := range reports {
		if r.RepoName == targetRepo && r.PRNumber == targetPR {
			return r.ViewURL
		}
	}
	return ""
}

// FindReportFullURL 同上，但返回完整的 http://host:port/reports/xxx.html 链接
// hostPort 示例: "localhost:8080" 或 "prism.example.com"
func (h *ReportHandler) FindReportFullURL(owner, repo string, prNumber int, hostPort, scheme string) string {
	path := h.FindReportURL(owner, repo, prNumber)
	if path == "" {
		return ""
	}
	if scheme == "" {
		scheme = "http"
	}
	if hostPort == "" {
		return path
	}
	return fmt.Sprintf("%s://%s%s", scheme, hostPort, path)
}
