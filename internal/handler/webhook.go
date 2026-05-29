package handler

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/luo-root/prism/internal/config"
	"github.com/luo-root/prism/internal/webhook"
)

// WebhookHandler 处理 GitHub Webhook 事件
type WebhookHandler struct {
	cfg     *config.Config
	reviews chan webhook.PRKey // 用于将 PR 信息传递给审查管道的通道
}

// NewWebhookHandler 创建处理器并启动审查工作协程
func NewWebhookHandler(cfg *config.Config, reviews chan webhook.PRKey) *WebhookHandler {
	return &WebhookHandler{
		cfg:     cfg,
		reviews: reviews,
	}
}

// HandleGitHub 接收并处理 GitHub Webhook 事件
func (h *WebhookHandler) HandleGitHub(c *gin.Context) {
	// 1. 一步完成：读取请求体 + 验证签名 + 解析 Payload
	payload, err := webhook.DecodePayload(c.Request, h.cfg.GitHubWebhookSecret)
	if err != nil {
		// 根据错误类型返回对应的 HTTP 状态码
		status := http.StatusBadRequest
		if err.Error() == "invalid webhook signature" {
			status = http.StatusUnauthorized
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}

	// 2. 检查事件类型
	event := webhook.ParseEvent(c.Request)
	if event != webhook.EventPullRequest {
		// 静默忽略非 PR 事件
		c.JSON(http.StatusOK, gin.H{"status": "ignored", "event": event})
		return
	}

	// 3. 根据 Action 进行业务路由
	switch {
	case payload.Action.ShouldTriggerReview() && !payload.PullRequest.Draft:
		// 仅在非草稿状态下触发 AI 代码审查
	case payload.Action.ShouldTrackState():
		// 仅记录状态变更到数据库/日志，不进入审查队列
		log.Printf("状态变更记录: PR #%d in %s [%s]",
			payload.PullRequest.Number, payload.Repository.FullName, payload.Action)
		c.JSON(http.StatusOK, gin.H{"status": "tracked", "action": payload.Action})
		return
	default:
		// 忽略无关 Action
		c.JSON(http.StatusOK, gin.H{"status": "ignored", "action": payload.Action})
		return
	}

	// 4. 提取 PR 唯一标识
	key, err := webhook.ExtractPRKey(payload)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	log.Printf("收到 Webhook: PR #%d in %s/%s [%s]",
		key.Number, key.Owner, key.Repo, payload.Action)

	// 5. 非阻塞推送到审查管道
	select {
	case h.reviews <- *key:
		c.JSON(http.StatusOK, gin.H{
			"status":  "queued",
			"message": "PR 审查任务已加入队列",
			"pr":      key.URL,
		})
	default:
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"status":  "busy",
			"message": "审查队列已满，请稍后重试",
		})
	}
}
