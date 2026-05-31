package handler

import (
	"embed"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

//go:embed templates/report_list.html
var reportListHTML embed.FS

// ============================================================================
// 常量
// ============================================================================

const reportsPerPage = 5

// ============================================================================
// 数据结构
// ============================================================================

// ReportItem 列表中单个报告条目
type ReportItem struct {
	FileName    string
	RepoName    string
	PRNumber    string
	GitHubURL   string
	DisplayTime string
	ViewURL     string
	SortTime    time.Time // 用于排序，不暴露给模板
}

// ReportListData 传给模板的数据
type ReportListData struct {
	Reports     []ReportItem
	TotalCount  int
	CurrentPage int
	TotalPages  int
	PageNumbers []int
}

// ============================================================================
// Handler
// ============================================================================

type ReportHandler struct {
	outputDir string
}

func NewReportHandler(outputDir string) *ReportHandler {
	return &ReportHandler{outputDir: outputDir}
}

// ListReports 渲染报告列表页 GET /reports?page=1
func (h *ReportHandler) ListReports(c *gin.Context) {
	allReports := h.scanReports()
	totalCount := len(allReports)
	totalPages := int(math.Ceil(float64(totalCount) / float64(reportsPerPage)))
	if totalPages < 1 {
		totalPages = 1
	}

	currentPage := 1
	if p := c.Query("page"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n >= 1 {
			currentPage = n
		}
	}
	if currentPage > totalPages {
		currentPage = totalPages
	}

	start := (currentPage - 1) * reportsPerPage
	end := start + reportsPerPage
	if start > totalCount {
		start = totalCount
	}
	if end > totalCount {
		end = totalCount
	}
	pageReports := allReports[start:end]

	data := ReportListData{
		Reports:     pageReports,
		TotalCount:  totalCount,
		CurrentPage: currentPage,
		TotalPages:  totalPages,
		PageNumbers: buildPageNumbers(currentPage, totalPages),
	}

	funcMap := template.FuncMap{
		"dec": func(n int) int { return n - 1 },
		"inc": func(n int) int { return n + 1 },
	}

	tmpl, err := template.New("report_list.html").Funcs(funcMap).
		ParseFS(reportListHTML, "templates/report_list.html")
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
	absPath, _ := filepath.Abs(filePath)
	absDir, _ := filepath.Abs(h.outputDir)
	// 二次校验：解析后的绝对路径必须在 outputDir 内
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

// FindReportURL 查找指定仓库和 PR 编号的最新报告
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

// FindReportFullURL 返回完整链接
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

// ============================================================================
// 文件系统扫描与文件名解析
// ============================================================================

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

		repo, prNum, tsRaw, ok := parseReportFileName(name)
		if !ok {
			continue
		}

		sortTime := parseTimeField(tsRaw)

		reports = append(reports, ReportItem{
			FileName:    name,
			RepoName:    repo,
			PRNumber:    prNum,
			GitHubURL:   fmt.Sprintf("https://github.com/%s/pull/%s", repo, prNum),
			DisplayTime: formatTimestamp(tsRaw),
			ViewURL:     "/reports/" + name,
			SortTime:    sortTime,
		})
	}

	// 按时间严格倒序：最新的排最前
	sort.Slice(reports, func(i, j int) bool {
		return reports[i].SortTime.After(reports[j].SortTime)
	})

	return reports
}

func parseReportFileName(filename string) (repo, prNum, ts string, ok bool) {
	// parseReportFileName 从文件名解析仓库名、PR 编号、时间戳
	// 文件名格式：pr-review-{sanitized_repo}-{prNumber}_{yyyyMMdd_HHmmss}.html
	//
	// 其中 sanitized_repo 是把原始 repo 的 / 全部替换为 -
	// 解析策略：从右向左——最后一段是时间戳（含 _，固定 15 字符），
	//          倒数第二段是纯数字 PR 编号，其余段拼回即为仓库名
	name := strings.TrimSuffix(filename, ".html")
	name = strings.TrimPrefix(name, "pr-review-")

	parts := strings.Split(name, "-")
	if len(parts) < 3 {
		return "", "", "", false
	}

	last := parts[len(parts)-1]
	if len(last) != 15 || !strings.Contains(last, "_") {
		return "", "", "", false
	}
	ts = last

	pr := parts[len(parts)-2]
	if _, err := strconv.Atoi(pr); err != nil {
		return "", "", "", false
	}
	prNum = pr

	repo = strings.Join(parts[:len(parts)-2], "-")
	return repo, prNum, ts, true
}

// parseTimeField 将 yyyyMMdd_HHmmss 解析为 time.Time
func parseTimeField(raw string) time.Time {
	if len(raw) != 15 {
		return time.Time{}
	}
	// raw = "20250601_143000" → "20250601143000"
	clean := raw[:8] + raw[9:]
	t, err := time.Parse("20060102150405", clean)
	if err != nil {
		return time.Time{}
	}
	return t
}

func formatTimestamp(raw string) string {
	if len(raw) != 15 {
		return raw
	}
	return raw[:4] + "-" + raw[4:6] + "-" + raw[6:8] + " " +
		raw[9:11] + ":" + raw[11:13] + ":" + raw[13:15]
}

// ============================================================================
// 分页页码计算
// ============================================================================

func buildPageNumbers(current, total int) []int {
	if total <= 7 {
		pages := make([]int, total)
		for i := range pages {
			pages[i] = i + 1
		}
		return pages
	}

	var pages []int
	pages = append(pages, 1)

	if current > 4 {
		pages = append(pages, 0)
	}

	start := max(2, current-1)
	end := min(total-1, current+1)

	if current <= 4 {
		start = 2
		end = 5
	}
	if current >= total-3 {
		start = total - 4
		end = total - 1
	}

	for i := start; i <= end; i++ {
		pages = append(pages, i)
	}

	if current < total-3 {
		pages = append(pages, 0)
	}

	pages = append(pages, total)
	return pages
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
