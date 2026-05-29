package main

import (
	"log"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"

	"github.com/luo-root/prism/internal/config"
	"github.com/luo-root/prism/internal/handler"
	"github.com/luo-root/prism/internal/webhook"
)

func main() {
	// 加载环境变量配置文件
	if err := godotenv.Load(); err != nil {
		log.Println("未找到 .env 文件，将使用系统环境变量")
	}

	cfg := config.Load()

	// 审查任务队列（带缓冲的通道）
	reviewQueue := make(chan webhook.PRKey, 10)

	// 启动后台审查工作协程（占位符，后续对接 Agent）
	go startReviewWorker(reviewQueue)

	// 初始化处理器
	webhookH := handler.NewWebhookHandler(cfg, reviewQueue)

	// 注册路由
	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "app": "prism"})
	})

	r.POST("/webhook/github", webhookH.HandleGitHub)

	log.Printf("PRism 服务启动于端口 :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}

// startReviewWorker 从队列中消费 PR 审查任务
// TODO: 下一步对接 Pulse Agent + Skill
func startReviewWorker(queue chan webhook.PRKey) {
	for key := range queue {
		log.Printf("[Worker] 正在处理 PR #%d 的审查任务 %s/%s (%s)",
			key.Number, key.Owner, key.Repo, key.URL)

		// TODO: 步骤2 - 调用 Pulse Agent 及社区技能
		// TODO: 步骤3 - 将审查记录持久化到数据库
		// TODO: 步骤4 - 发送邮件通知
	}
}
