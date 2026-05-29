package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/luo-root/prism/internal/config"
	"github.com/luo-root/prism/internal/handler"
	"github.com/luo-root/prism/internal/notifier"
	"github.com/luo-root/prism/internal/store"
	"github.com/luo-root/prism/internal/webhook"
	"github.com/luo-root/prism/internal/worker"
)

func main() {
	ctx := context.Background()
	// 加载环境变量配置文件
	if err := godotenv.Load(); err != nil {
		log.Println("未找到 .env 文件，将使用系统环境变量")
	}

	cfg := config.Load()

	_, err := worker.InitWorker(cfg)
	if err != nil {
		return
	}

	// 审查任务队列（带缓冲的通道）
	reviewQueue := make(chan webhook.PRKey, 10)

	// 启动后台审查工作协程（占位符，后续对接 Agent）
	go startReviewWorker(ctx, cfg, reviewQueue)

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
func startReviewWorker(ctx context.Context, cfg *config.Config, queue chan webhook.PRKey) {
	feishuNotifier := notifier.NewFeishuNotifier(cfg)
	for key := range queue {
		log.Printf("[Worker] 正在处理 PR #%d 的审查任务 %s/%s (%s)",
			key.Number, key.Owner, key.Repo, key.URL)

		w, err := worker.GetWorker()
		if err != nil {
			log.Printf("获取 Worker 失败: %v", err)
			continue
		}
		record := &store.ReviewRecord{
			Owner:         key.Owner,
			Repo:          key.Repo,
			Number:        key.Number,
			URL:           key.URL,
			Status:        store.ReviewStatusPending,
			RequestPrompt: key.ToPrompt(),
		}

		if err := w.ReviewStore.CreateRecord(record); err != nil {
			log.Printf("创建审查记录失败: %v", err)
			continue
		}

		if err := w.ReviewStore.UpdateStatus(record.ID, store.ReviewStatusRunning, ""); err != nil {
			log.Printf("更新状态为 running 失败: %v", err)
		}

		startTime := time.Now()

		result, err := w.Agent.Send(ctx, key.ToPrompt())

		duration := time.Since(startTime).Seconds()

		if err != nil {
			log.Printf("审查失败 PR #%d: %v", key.Number, err)
			if updateErr := w.ReviewStore.UpdateStatus(record.ID, store.ReviewStatusFailed, err.Error()); updateErr != nil {
				log.Printf("更新失败状态出错: %v", updateErr)
			}
			continue
		}

		if err := w.ReviewStore.CompleteRecord(record.ID, result.Content, int64(duration), "mimo-v2.5-pro"); err != nil {
			log.Printf("保存审查结果失败: %v", err)
			continue
		}

		log.Printf("✓ PR #%d 审查完成，耗时 %.2f 秒", key.Number, duration)

		feishuNotifier.SendToAll(fmt.Sprintf("✅ PR #%d 审查完成\n仓库: %s/%s\n链接: %s\n耗时: %.2f秒",
			key.Number, key.Owner, key.Repo, key.URL, duration))
	}
}
