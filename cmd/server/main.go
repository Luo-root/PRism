package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/Luo-root/pulse/components/schema"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/luo-root/prism/internal/config"
	"github.com/luo-root/prism/internal/fetcher" // 新增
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

	if err := os.MkdirAll(cfg.ReportOutputDir, 0755); err != nil {
		log.Fatalf("创建报告输出目录失败: %v", err)
	}

	reviewQueue := make(chan webhook.PRKey, 10)

	reportH := handler.NewReportHandler(cfg.ReportOutputDir)
	manualH := handler.NewManualReviewHandler(reviewQueue)
	reviewPageH := handler.NewReviewPageHandler()

	// 新增：初始化上下文预取器
	prFetcher := fetcher.NewFetcher(cfg.GitHubToken)

	go startReviewWorker(ctx, cfg, reviewQueue, reportH, prFetcher)

	webhookH := handler.NewWebhookHandler(cfg, reviewQueue)

	r := gin.Default()

	r.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/review")
	})

	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "app": "prism"})
	})

	r.POST("/webhook/github", webhookH.HandleGitHub)

	r.GET("/review", reviewPageH.ServePage)
	r.POST("/review", manualH.HandleForm)
	r.POST("/api/review", manualH.HandleAPI)

	r.GET("/reports", reportH.ListReports)
	r.GET("/reports/:filename", reportH.ServeReport)

	log.Printf("PRism 服务启动于端口 :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}

// startReviewWorker 从队列中消费 PR 审查任务
func startReviewWorker(ctx context.Context, cfg *config.Config, queue chan webhook.PRKey,
	reportH *handler.ReportHandler, prFetcher *fetcher.Fetcher) {

	feishuNotifier := notifier.NewFeishuNotifier(cfg)
	hostPort := cfg.PRismHost
	scheme := cfg.PRismScheme

	for key := range queue {
		log.Printf("[Worker] 正在处理 PR #%d 的审查任务 %s/%s (%s)",
			key.Number, key.Owner, key.Repo, key.URL)

		w, err := worker.GetWorker()
		if err != nil {
			log.Printf("获取 Worker 失败: %v", err)
			continue
		}

		// ---- 创建审查记录 ----
		record := &store.ReviewRecord{
			Owner:  key.Owner,
			Repo:   key.Repo,
			Number: key.Number,
			URL:    key.URL,
			Status: store.ReviewStatusPending,
		}
		if err := w.ReviewStore.CreateRecord(record); err != nil {
			log.Printf("创建审查记录失败: %v", err)
			continue
		}
		if err := w.ReviewStore.UpdateStatus(record.ID, store.ReviewStatusRunning, ""); err != nil {
			log.Printf("更新状态为 running 失败: %v", err)
		}

		startTime := time.Now()

		// ---- L0: 预取 PR 上下文 ----
		log.Printf("[Fetcher] 正在预取 PR #%d 的上下文...", key.Number)
		prCtx, fetchErr := prFetcher.Fetch(ctx, key.Owner, key.Repo, key.Number)

		var result *schema.Message
		var reviewErr error

		if fetchErr != nil {
			// 预取失败，降级到精简 prompt
			log.Printf("[Fetcher] 预取失败: %v，使用精简 prompt", fetchErr)
			result, reviewErr = w.Agent.Send(ctx, key.ToPrompt())

		} else if fetcher.NeedsBatching(prCtx) {
			// ---- 大 PR：分批并发审查 ----
			log.Printf("[Worker] PR #%d 触发分批审查 (%d 文件, +%d -%d)",
				key.Number, len(prCtx.ChangedFiles), prCtx.TotalAdded, prCtx.TotalDeleted)

			batchResults := worker.ExecuteBatches(ctx, cfg, prCtx, key.Owner, key.Repo, key.Number)

			// 检查是否全部失败或结果为空
			allFailed := true
			if len(batchResults) == 0 {
				allFailed = true // 空结果视为全部失败
			} else {
				for _, br := range batchResults {
					if br.Err == nil {
						allFailed = false
						break
					}
				}
			}

			if allFailed {
				log.Printf("[Worker] 所有批次均失败，降级到单 Agent 全量审查")
				record.RequestPrompt = prCtx.ToPrompt(key.Owner, key.Repo, key.Number, key.URL)
				result, reviewErr = w.Agent.Send(ctx, record.RequestPrompt)
			} else {
				// 合并批次结果，主 Agent 调工具生成报告
				mergePrompt := fetcher.BuildMergePrompt(prCtx, batchResults,
					key.Owner, key.Repo, key.Number, key.URL)
				record.RequestPrompt = mergePrompt
				result, reviewErr = w.Agent.Send(ctx, mergePrompt)
			}

		} else {
			// ---- 小 PR：单 Agent 流程 ----
			log.Printf("[Worker] PR #%d 走单 Agent 审查 (%d 文件)",
				key.Number, len(prCtx.ChangedFiles))
			prompt := prCtx.ToPrompt(key.Owner, key.Repo, key.Number, key.URL)
			record.RequestPrompt = prompt
			result, reviewErr = w.Agent.Send(ctx, prompt)
		}

		duration := time.Since(startTime).Seconds()

		// ---- 处理结果 ----
		if reviewErr != nil {
			log.Printf("审查失败 PR #%d: %v", key.Number, reviewErr)
			if updateErr := w.ReviewStore.UpdateStatus(record.ID, store.ReviewStatusFailed, reviewErr.Error()); updateErr != nil {
				log.Printf("更新失败状态出错: %v", updateErr)
			}
			feishuNotifier.SendToAll(fmt.Sprintf(
				"❌ PR #%d 审查失败\n仓库: %s/%s\n链接: %s\n错误: %v",
				key.Number, key.Owner, key.Repo, key.URL, reviewErr))
			continue
		}

		if err := w.ReviewStore.CompleteRecord(record.ID, result.Content, int64(duration), "mimo-v2.5-pro"); err != nil {
			log.Printf("保存审查结果失败: %v", err)
			continue
		}

		log.Printf("✓ PR #%d 审查完成，耗时 %.2f 秒", key.Number, duration)

		// ---- 查找报告链接 ----
		reportLink := reportH.FindReportFullURL(key.Owner, key.Repo, key.Number, hostPort, scheme)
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
