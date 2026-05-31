package worker

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/Luo-root/pulse/components/agent"
	"github.com/Luo-root/pulse/components/chatmodel/openai"
	"github.com/Luo-root/pulse/components/memory"
	"github.com/Luo-root/pulse/components/schema"
	"github.com/Luo-root/pulse/components/tools"
	"github.com/luo-root/prism/internal/config"
	"github.com/luo-root/prism/internal/fetcher"
)

// MaxBatchConcurrency 最大并发批次数
const MaxBatchConcurrency = 3

// MaxBatchRetries 批次审查最大重试次数
const MaxBatchRetries = 2

// batchSystemPrompt 批次 Agent 的系统提示词（无工具，纯审查输出）
const batchSystemPrompt = `你是一位资深代码审查专家。你的任务是对给定的代码变更进行精确审查。
要求：
1. 只关注 diff 中的真实问题，不审查未变更的代码
2. 每条问题必须指明文件名和行号
3. 给出具体的修复建议和代码
4. 区分严重程度：Critical > Warning > Suggestion > Nitpick
5. 对每条问题标注置信度（high/medium/low）
6. 宁可漏报也不要误报，保持高精确度
7. 不要使用任何工具，直接输出审查结果
`

// createBatchAgent 创建批次审查用的临时 Agent
// 每个 Agent 持有独立的 ChatModel 实例，保证并发安全
func createBatchAgent(cfg *config.Config) *agent.Agent {
	chatModel := openai.NewClient(&openai.ChatModelConfig{
		BaseURL:  cfg.OpenAIBase,
		Model:    cfg.ModelName,
		APIKey:   cfg.OpenAIKey,
		Thinking: openai.Thinking{Type: openai.Disabled},
		TimeOut:  120 * time.Second,
	})

	// 空注册表，批次 agent 不需要工具
	registry := tools.NewToolRegistry()

	wm := memory.NewWindowManager(memory.WindowConfig{
		MaxHistoryMessages: 20,
		ReserveTokens:      4096,
	}, chatModel, nil)

	mc := memory.NewController(
		[]*schema.Message{schema.SystemMessage(batchSystemPrompt)},
		memory.NewSimpleWindowMemory(wm),
		nil, // 无长期记忆
	)

	return agent.NewAgent(chatModel, registry, agent.WithMemoryController(mc))
}

// ExecuteBatches 并发审查所有批次，结果按原始顺序排列
func ExecuteBatches(ctx context.Context, cfg *config.Config,
	prCtx *fetcher.PRContext, owner, repo string, number int) []fetcher.BatchOutput {

	batches := fetcher.SplitIntoBatches(prCtx.ChangedFiles)
	if len(batches) == 0 {
		return nil
	}

	results := make([]fetcher.BatchOutput, len(batches))
	var wg sync.WaitGroup
	sem := make(chan struct{}, MaxBatchConcurrency)

	for i, batch := range batches {
		sem <- struct{}{}
		wg.Add(1)
		go func(idx int, files []fetcher.ChangedFile) {
			defer wg.Done()
			defer func() { <-sem }()

			prompt := fetcher.BuildBatchPrompt(prCtx, files, owner, repo, number, idx+1, len(batches))
			batchAgent := createBatchAgent(cfg)

			var resp *schema.Message
			var err error

			out := fetcher.BatchOutput{BatchIndex: idx, FileNames: make([]string, len(files))}
			for j, f := range files {
				out.FileNames[j] = f.Filename
			}

			// 简单的重试逻辑
			for attempts := 0; attempts < MaxBatchRetries; attempts++ {
				resp, err = batchAgent.Send(ctx, prompt)
				if err == nil {
					break
				}
				// 如果是限流错误，等待后重试
				if isRateLimitError(err) {
					log.Printf("[Batch %d] 触发限流，等待 5s 后重试...", idx+1)
					select {
					case <-time.After(5 * time.Second):
						// 等待结束，继续重试
					case <-ctx.Done():
						out.Err = ctx.Err()
						results[idx] = out
						return
					}
				} else {
					break
				}
			}

			names := make([]string, len(files))
			for j, f := range files {
				names[j] = f.Filename
			}

			if err != nil {
				out.Err = err
			} else if resp != nil {
				out.Content = resp.Content
			} else {
				out.Err = fmt.Errorf("batch %d: agent returned nil response", idx+1)
			}
			results[idx] = out
		}(i, batch)
	}

	wg.Wait()
	return results
}

// isRateLimitError 检查错误是否为限流错误
func isRateLimitError(err error) bool {
	// 优先检查类型化错误
	type httpStatusError interface{ StatusCode() int }
	if he, ok := err.(httpStatusError); ok && he.StatusCode() == 429 {
		return true
	}
	// 回退到关键词匹配
	errMsg := err.Error()
	return strings.Contains(errMsg, "429") ||
		strings.Contains(errMsg, "rate_limit") ||
		strings.Contains(errMsg, "rate limit") ||
		strings.Contains(errMsg, "too many requests") ||
		strings.Contains(errMsg, "limitation")
}
