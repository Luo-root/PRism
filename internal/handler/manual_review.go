package handler

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/luo-root/prism/internal/webhook"
)

// ManualReviewHandler 处理用户主动发起的 PR 审查请求
type ManualReviewHandler struct {
	queue chan<- webhook.PRKey
}

// NewManualReviewHandler 创建手动审查处理器
func NewManualReviewHandler(queue chan<- webhook.PRKey) *ManualReviewHandler {
	return &ManualReviewHandler{queue: queue}
}

// prURLPattern 匹配 GitHub PR URL
// 支持格式: https://github.com/owner/repo/pull/123 或带尾部路径
var prURLPattern = regexp.MustCompile(`^https?://github\.com/([^/]+)/([^/]+)/pull/(\d+)(?:/.*)?$`)

// ReviewRequest API 请求体
type ReviewRequest struct {
	PRURL string `json:"pr_url" form:"pr_url"`
}

// ReviewResponse API 响应体
type ReviewResponse struct {
	Message string `json:"message"`
	PRURL   string `json:"pr_url,omitempty"`
	Repo    string `json:"repo,omitempty"`
	Number  int    `json:"number,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ParsePRURL 解析 GitHub PR URL 为 PRKey
// ParsePRURL 解析 GitHub PR URL 为 PRKey
func ParsePRURL(url string) (*webhook.PRKey, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return nil, fmt.Errorf("PR URL 不能为空")
	}

	matches := prURLPattern.FindStringSubmatch(url)
	if matches == nil {
		return nil, fmt.Errorf("无效的 GitHub PR 链接，请输入形如 https://github.com/owner/repo/pull/123 的地址")
	}

	number, err := strconv.Atoi(matches[3])
	if err != nil {
		return nil, fmt.Errorf("无法解析 PR 编号 '%s': %w", matches[3], err)
	}

	key := &webhook.PRKey{
		Owner:  matches[1],
		Repo:   matches[2],
		Number: number,
		URL:    url,
	}
	return key, nil
}

// HandleAPI 处理 POST /api/review —— JSON API 端点
func (h *ManualReviewHandler) HandleAPI(c *gin.Context) {
	var req ReviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ReviewResponse{
			Error: "请求体格式错误，需要 {\"pr_url\": \"https://github.com/...\"}",
		})
		return
	}

	key, err := ParsePRURL(req.PRURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, ReviewResponse{
			Error: err.Error(),
		})
		return
	}

	if err := h.enqueue(key); err != nil {
		c.JSON(http.StatusServiceUnavailable, ReviewResponse{
			Error: err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, ReviewResponse{
		Message: fmt.Sprintf("PR #%d 审查任务已加入队列", key.Number),
		PRURL:   key.URL,
		Repo:    fmt.Sprintf("%s/%s", key.Owner, key.Repo),
		Number:  key.Number,
	})
}

// HandleForm 处理 POST /review —— Web 表单提交
func (h *ManualReviewHandler) HandleForm(c *gin.Context) {
	prURL := c.PostForm("pr_url")

	key, err := ParsePRURL(prURL)
	if err != nil {
		c.Redirect(http.StatusFound, "/review?error="+url.QueryEscape(err.Error()))
		return
	}

	if err := h.enqueue(key); err != nil {
		c.Redirect(http.StatusFound, "/review?error="+url.QueryEscape(err.Error()))
		return
	}

	c.Redirect(http.StatusFound, fmt.Sprintf(
		"/review?success=%s", url.QueryEscape(fmt.Sprintf("PR #%d 审查任务已加入队列", key.Number))))
}

// enqueue 将任务投入队列（非阻塞）
func (h *ManualReviewHandler) enqueue(key *webhook.PRKey) error {
	select {
	case h.queue <- *key:
		return nil
	default:
		return fmt.Errorf("审查队列已满，请稍后重试")
	}
}
