package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Luo-root/pulse/components/schema"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"github.com/luo-root/prism/internal/config"
	"github.com/luo-root/prism/internal/fetcher"
	"github.com/luo-root/prism/internal/handler"
	"github.com/luo-root/prism/internal/notifier"
	"github.com/luo-root/prism/internal/store"
	"github.com/luo-root/prism/internal/task"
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

	// ---- Shared instances ----
	taskManager := task.NewTaskManager()
	reportH := handler.NewReportHandler(cfg.ReportOutputDir)
	manualH := handler.NewManualReviewHandler(reviewQueue, taskManager)
	reviewPageH := handler.NewReviewPageHandler()
	prFetcher := fetcher.NewFetcher(cfg.GitHubToken)

	go startReviewWorker(ctx, cfg, reviewQueue, reportH, prFetcher, taskManager)

	// 启动每日定时清理任务
	go startDailyCleanup(taskManager)

	webhookH := handler.NewWebhookHandler(cfg, reviewQueue)

	r := gin.Default()

	r.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusMovedPermanently, "/review")
	})

	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "app": "prism"})
	})

	// Webhook (auto-trigger)
	r.POST("/webhook/github", webhookH.HandleGitHub)

	// Manual review — page + form + API + SSE
	r.GET("/review", reviewPageH.ServePage)
	r.POST("/review", manualH.HandleForm)
	r.POST("/api/review", manualH.HandleAPI)
	r.GET("/api/review/:owner/:repo/:number/stream", manualH.HandleSSE)

	// Reports
	r.GET("/reports", reportH.ListReports)
	r.GET("/reports/:filename", reportH.ServeReport)

	log.Printf("PRism 服务启动于端口 :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
}

// ============================================================================
//  Worker
// ============================================================================

func startReviewWorker(ctx context.Context, cfg *config.Config, queue chan webhook.PRKey,
	reportH *handler.ReportHandler, prFetcher *fetcher.Fetcher, taskMgr *task.TaskManager) {

	feishuNotifier := notifier.NewFeishuNotifier(cfg)
	hostPort := cfg.PRismHost
	scheme := cfg.PRismScheme

	for key := range queue {
		log.Printf("[Worker] 正在处理 PR #%d 的审查任务 %s/%s (%s)",
			key.Number, key.Owner, key.Repo, key.URL)

		// ---- Look up streaming task (nil for webhook-triggered reviews) ----
		reviewTask := taskMgr.Get(key.Owner, key.Repo, key.Number)

		w, err := worker.GetWorker()
		if err != nil {
			log.Printf("获取 Worker 失败: %v", err)
			if reviewTask != nil {
				reviewTask.Fail(err)
			}
			continue
		}

		// ---- Create review record ----
		record := &store.ReviewRecord{
			Owner:  key.Owner,
			Repo:   key.Repo,
			Number: key.Number,
			URL:    key.URL,
			Status: store.ReviewStatusPending,
		}
		if err := w.ReviewStore.CreateRecord(record); err != nil {
			log.Printf("创建审查记录失败: %v", err)
			if reviewTask != nil {
				reviewTask.Fail(err)
			}
			continue
		}
		if err := w.ReviewStore.UpdateStatus(record.ID, store.ReviewStatusRunning, ""); err != nil {
			log.Printf("更新状态为 running 失败: %v", err)
		}

		startTime := time.Now()

		// ---- L0: Fetch PR context ----
		if reviewTask != nil {
			reviewTask.SetStatus(task.StatusFetching)
		}
		log.Printf("[Fetcher] 正在预取 PR #%d 的上下文...", key.Number)
		prCtx, fetchErr := prFetcher.Fetch(ctx, key.Owner, key.Repo, key.Number)

		var result *schema.Message
		var reviewErr error

		if fetchErr != nil {
			// Fallback: simplified prompt
			log.Printf("[Fetcher] 预取失败: %v，使用精简 prompt", fetchErr)
			if reviewTask != nil {
				reviewTask.SetStatus(task.StatusRunning)
			}
			record.RequestPrompt = key.ToPrompt()
			result, reviewErr = streamOrSend(ctx, w.Agent, key.ToPrompt(), reviewTask)

		} else if fetcher.NeedsBatching(prCtx) {
			// Large PR: batched review
			log.Printf("[Worker] PR #%d 触发分批审查 (%d 文件, +%d -%d)",
				key.Number, len(prCtx.ChangedFiles), prCtx.TotalAdded, prCtx.TotalDeleted)
			if reviewTask != nil {
				reviewTask.SetStatus(task.StatusBatching)
			}

			batchResults := worker.ExecuteBatches(ctx, cfg, prCtx, key.Owner, key.Repo, key.Number)

			allFailed := len(batchResults) == 0
			if !allFailed {
				allFailed = true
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
				if reviewTask != nil {
					reviewTask.SetStatus(task.StatusRunning)
				}
				result, reviewErr = streamOrSend(ctx, w.Agent, record.RequestPrompt, reviewTask)
			} else {
				mergePrompt := fetcher.BuildMergePrompt(prCtx, batchResults,
					key.Owner, key.Repo, key.Number, key.URL)
				record.RequestPrompt = mergePrompt
				if reviewTask != nil {
					reviewTask.SetStatus(task.StatusRunning)
				}
				result, reviewErr = streamOrSend(ctx, w.Agent, mergePrompt, reviewTask)
			}

		} else {
			// Small PR: single agent
			log.Printf("[Worker] PR #%d 走单 Agent 审查 (%d 文件)",
				key.Number, len(prCtx.ChangedFiles))
			prompt := prCtx.ToPrompt(key.Owner, key.Repo, key.Number, key.URL)
			record.RequestPrompt = prompt
			if reviewTask != nil {
				reviewTask.SetStatus(task.StatusRunning)
			}
			result, reviewErr = streamOrSend(ctx, w.Agent, prompt, reviewTask)
		}

		duration := time.Since(startTime).Seconds()

		// ---- Handle result ----
		if reviewErr != nil {
			log.Printf("审查失败 PR #%d: %v", key.Number, reviewErr)
			if updateErr := w.ReviewStore.UpdateStatus(record.ID, store.ReviewStatusFailed, reviewErr.Error()); updateErr != nil {
				log.Printf("更新失败状态出错: %v", updateErr)
			}
			if reviewTask != nil {
				reviewTask.Fail(reviewErr)
			}
			feishuNotifier.SendToAll(fmt.Sprintf(
				"❌ PR #%d 审查失败\n仓库: %s/%s\n链接: %s\n错误: %v",
				key.Number, key.Owner, key.Repo, key.URL, reviewErr))
			continue
		}

		if err := w.ReviewStore.CompleteRecord(record.ID, result.Content, int64(duration), "mimo-v2.5-pro"); err != nil {
			log.Printf("保存审查结果失败: %v", err)
			if reviewTask != nil {
				reviewTask.Fail(err)
			}
			continue
		}

		log.Printf("✓ PR #%d 审查完成，耗时 %.2f 秒", key.Number, duration)

		if reviewTask != nil {
			reviewTask.Complete()
		}

		// ---- Report link ----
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

// ============================================================================
//  Streaming helper
// ============================================================================

// streamOrSend dispatches to Agent.SendStream (with live SSE streaming) when a
// ReviewTask is present, or falls back to Agent.Send for webhook-triggered reviews.
func streamOrSend(ctx context.Context, agent interface {
	Send(context.Context, string) (*schema.Message, error)
	SendStream(context.Context, string, func(*schema.Message, bool) bool) (*schema.Message, error)
}, prompt string, rt *task.ReviewTask) (*schema.Message, error) {

	if rt == nil {
		return agent.Send(ctx, prompt)
	}

	var prevContent string

	return agent.SendStream(ctx, prompt, func(msg *schema.Message, isToolCall bool) bool {
		if isToolCall {
			rt.EmitToolCall("")
			prevContent = ""
			return true
		}

		if msg.Content == "" || msg.Content == prevContent {
			return true
		}

		// Compute delta from accumulated msg.Content
		if strings.HasPrefix(msg.Content, prevContent) {
			delta := msg.Content[len(prevContent):]
			if delta != "" {
				rt.AppendChunk(delta)
			}
		} else {
			// Content reset (new round) or unexpected change — send full content
			rt.AppendChunk(msg.Content)
		}

		prevContent = msg.Content
		return true
	})
}

// startDailyCleanup 每天定时清理已完成的任务，防止内存泄漏
func startDailyCleanup(tm *task.TaskManager) {
	// 首次启动后立即执行一次
	tm.CleanupBefore(time.Now().Add(-24 * time.Hour))

	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()

	for range ticker.C {
		cutoff := time.Now().Add(-24 * time.Hour)
		tm.CleanupBefore(cutoff)
		log.Printf("[Cleanup] 已清理 24 小时前完成的任务 (截止时间: %s)", cutoff.Format(time.RFC3339))
	}
}
