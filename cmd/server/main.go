package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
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

	if err := godotenv.Load(); err != nil {
		log.Println("未找到 .env 文件，将使用系统环境变量")
	}

	cfg := config.Load()

	w, err := worker.InitWorker(cfg)
	if err != nil {
		panic(err)
	}

	defer func() {
		if err := w.Close(); err != nil {
			log.Printf("关闭 Worker 失败: %v", err)
		}
	}()

	// ---- 确保报告输出目录存在 ----
	if err := os.MkdirAll(cfg.ReportOutputDir, 0755); err != nil {
		log.Fatalf("创建报告输出目录失败: %v", err)
	}

	reviewQueue := make(chan webhook.PRKey, 10)

	// 提前初始化 Handler，Worker 和 HTTP 路由共用同一个实例
	reportH := handler.NewReportHandler(cfg.ReportOutputDir)

	// ---- 新增：手动审查相关 Handler ----
	manualH := handler.NewManualReviewHandler(reviewQueue)
	reviewPageH := handler.NewReviewPageHandler()

	// 启动后台审查工作协程
	go startReviewWorker(ctx, cfg, reviewQueue, reportH)

	webhookH := handler.NewWebhookHandler(cfg, reviewQueue)

	r := gin.Default()

	r.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/review")
	})

	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "app": "prism"})
	})

	// ---- Webhook（自动触发） ----
	r.POST("/webhook/github", webhookH.HandleGitHub)

	// ---- 手动审查（新增） ----
	r.GET("/review", reviewPageH.ServePage)  // 表单页面
	r.POST("/review", manualH.HandleForm)    // 表单提交
	r.POST("/api/review", manualH.HandleAPI) // JSON API

	// ---- 报告 ----
	r.GET("/reports", reportH.ListReports)
	r.GET("/reports/:filename", reportH.ServeReport)

	log.Printf("PRism 服务启动于端口 :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}

// startReviewWorker 从队列中消费 PR 审查任务
func startReviewWorker(ctx context.Context, cfg *config.Config, queue chan webhook.PRKey, reportH *handler.ReportHandler) {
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
			feishuNotifier.SendToAll(fmt.Sprintf(
				"❌ PR #%d 审查失败\n仓库: %s/%s\n链接: %s\n错误: %v",
				key.Number, key.Owner, key.Repo, key.URL, err))
			continue
		}

		if err := w.ReviewStore.CompleteRecord(record.ID, result.Content, int64(duration), "mimo-v2.5-pro"); err != nil {
			log.Printf("保存审查结果失败: %v", err)
			continue
		}

		log.Printf("✓ PR #%d 审查完成，耗时 %.2f 秒", key.Number, duration)

		// ---- 查找本次 PR 对应的报告链接 ----
		reportLink := reportH.FindReportFullURL(
			key.Owner, key.Repo, key.Number,
			cfg.PRismHost, cfg.PRismScheme,
		)
		reportSection := ""
		if reportLink != "" {
			reportSection = fmt.Sprintf("\n报告: %s", reportLink)
		} else {
			reportSection = fmt.Sprintf("\n报告列表: %s", cfg.ReportBaseURL())
		}

		feishuNotifier.SendToAll(fmt.Sprintf(
			"✅ PR #%d 审查完成\n仓库: %s/%s\n链接: %s\n耗时: %.2f秒%s",
			key.Number, key.Owner, key.Repo, key.URL, duration, reportSection))
	}
}
