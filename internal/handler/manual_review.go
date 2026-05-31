package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/luo-root/prism/internal/task"
	"github.com/luo-root/prism/internal/webhook"
)

type ManualReviewHandler struct {
	queue       chan<- webhook.PRKey
	taskManager *task.TaskManager
}

func NewManualReviewHandler(queue chan<- webhook.PRKey, taskMgr *task.TaskManager) *ManualReviewHandler {
	return &ManualReviewHandler{queue: queue, taskManager: taskMgr}
}

var prURLPattern = regexp.MustCompile(`^https?://github\.com/([^/]+)/([^/]+)/pull/(\d+)(?:/.*)?$`)

type ReviewRequest struct {
	PRURL string `json:"pr_url" form:"pr_url"`
}

type ReviewResponse struct {
	Message string `json:"message"`
	PRURL   string `json:"pr_url,omitempty"`
	Owner   string `json:"owner,omitempty"`
	Repo    string `json:"repo,omitempty"`
	Number  int    `json:"number,omitempty"`
	Error   string `json:"error,omitempty"`
}

func ParsePRURL(rawURL string) (owner, repo string, number int, err error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", "", 0, fmt.Errorf("PR URL 不能为空")
	}
	matches := prURLPattern.FindStringSubmatch(rawURL)
	if matches == nil {
		return "", "", 0, fmt.Errorf("无效的 GitHub PR 链接，请输入形如 https://github.com/owner/repo/pull/123 的地址")
	}
	number, err = strconv.Atoi(matches[3])
	if err != nil {
		return "", "", 0, fmt.Errorf("无法解析 PR 编号 '%s': %w", matches[3], err)
	}
	return matches[1], matches[2], number, nil
}

func (h *ManualReviewHandler) HandleAPI(c *gin.Context) {
	var req ReviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ReviewResponse{Error: "请求体格式错误，需要 {\"pr_url\": \"...\"}"})
		return
	}

	owner, repo, number, err := ParsePRURL(req.PRURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, ReviewResponse{Error: err.Error()})
		return
	}

	_, isNew := h.taskManager.GetOrCreate(owner, repo, number, req.PRURL)

	if isNew {
		key := &webhook.PRKey{Owner: owner, Repo: repo, Number: number, URL: req.PRURL}
		if err := h.enqueue(key); err != nil {
			c.JSON(http.StatusServiceUnavailable, ReviewResponse{Error: err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, ReviewResponse{
		Message: fmt.Sprintf("PR #%d 审查任务已加入队列", number),
		PRURL:   req.PRURL,
		Owner:   owner,
		Repo:    repo,
		Number:  number,
	})
}

func (h *ManualReviewHandler) HandleForm(c *gin.Context) {
	prURL := c.PostForm("pr_url")
	owner, repo, number, err := ParsePRURL(prURL)
	if err != nil {
		c.Redirect(http.StatusFound, "/review?error="+url.QueryEscape(err.Error()))
		return
	}

	_, isNew := h.taskManager.GetOrCreate(owner, repo, number, prURL)

	if isNew {
		key := &webhook.PRKey{Owner: owner, Repo: repo, Number: number, URL: prURL}
		if err := h.enqueue(key); err != nil {
			c.Redirect(http.StatusFound, "/review?error="+url.QueryEscape(err.Error()))
			return
		}
	}

	c.Redirect(http.StatusFound, fmt.Sprintf("/review?owner=%s&repo=%s&number=%d",
		url.QueryEscape(owner), url.QueryEscape(repo), number))
}

func (h *ManualReviewHandler) HandleSSE(c *gin.Context) {
	owner := c.Param("owner")
	repo := c.Param("repo")
	number, err := strconv.Atoi(c.Param("number"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid number"})
		return
	}

	// 先检查任务是否存在，不存在则直接返回标准 HTTP 错误
	reviewTask := h.taskManager.Get(owner, repo, number)
	if reviewTask == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "审查任务不存在或已过期，请重新提交"})
		return
	}

	// 确认任务存在后，再设置 SSE 响应头
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	c.Writer.Flush()

	events, unsubscribe := reviewTask.Subscribe()
	defer unsubscribe()

	enc := json.NewEncoder(c.Writer)

	// 添加超时计时器，防止僵尸连接
	timeout := time.After(30 * time.Minute)

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-timeout:
			fmt.Fprintf(c.Writer, "event: timeout\ndata: {\"message\":\"连接超时\"}\n\n")
			c.Writer.Flush()
			return
		case evt, ok := <-events:
			if !ok {
				return
			}
			fmt.Fprintf(c.Writer, "event: %s\ndata: ", evt.Type)
			enc.Encode(evt)
			fmt.Fprint(c.Writer, "\n")
			c.Writer.Flush()

			if evt.Type == task.EventDone || evt.Type == task.EventError {
				return
			}
		}
	}
}

func (h *ManualReviewHandler) enqueue(key *webhook.PRKey) error {
	select {
	case h.queue <- *key:
		return nil
	default:
		return fmt.Errorf("审查队列已满，请稍后重试")
	}
}
