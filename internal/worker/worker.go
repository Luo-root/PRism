package worker

import (
	"fmt"
	"sync"

	"github.com/Luo-root/pulse/components/agent"
	"github.com/Luo-root/pulse/components/chatmodel/openai"
	"github.com/luo-root/prism/internal/sandbox"

	"github.com/Luo-root/pulse/components/tools"
	"github.com/luo-root/prism/internal/config"
	"github.com/luo-root/prism/internal/generate_report"
	"github.com/luo-root/prism/internal/model"
	"github.com/luo-root/prism/internal/skills"
	"github.com/luo-root/prism/internal/store"
)

type Worker struct {
	Agent       *agent.Agent
	ReviewStore *store.ReviewStore
}

var (
	worker   *Worker
	initOnce sync.Once
	initErr  error
	mu       sync.RWMutex
)

func InitWorker(cfg *config.Config) (*Worker, error) {
	initOnce.Do(func() {
		tr := tools.NewToolRegistry()
		tools.RegisterEnvTools(tr)
		tools.RegisterWebTools(tr)
		generate_report.RegisterPRReviewTools(tr)
		sb := sandbox.NewProcessSandbox(sandbox.ProcessConfig{
			PreloadEnv: map[string]string{
				"GH_TOKEN": cfg.GitHubToken,
			},
		})
		err := sandbox.RegisterSandboxTools(tr, sb)
		if err != nil {
			return
		}

		loader := skills.InitSkillsLoader(&skills.LoaderConfig{
			Registry: tr,
		})

		if err := loader.LoadFromDir(cfg.SkillsPath); err != nil {
			initErr = fmt.Errorf("加载 Skills 失败: %w", err)
			return
		}

		thinkingCfg := &openai.Thinking{
			Type: openai.Disabled,
		}
		if cfg.ThinkEnabled {
			thinkingCfg.Type = openai.Enabled
		}

		chatModel, err := model.InitChatModel(&model.ChatModelConfig{
			BaseURL:  cfg.OpenAIBase,
			Model:    cfg.ModelName,
			ApiKey:   cfg.OpenAIKey,
			Think:    thinkingCfg,
			Registry: tr,
		})
		if err != nil {
			initErr = fmt.Errorf("初始化 ChatModel 失败: %w", err)
			return
		}

		embedder := store.InitEmbedder(&store.EmbedderConfig{
			BaseURL: cfg.EmbedderBaseURL,
			ModelID: cfg.EmbedderModelID,
		})

		controller, err := store.InitStoreController(&store.StoreConfig{
			MaxHistoryMessages: cfg.MaxHistoryMessages,
			ReserveTokens:      cfg.ReserveTokens,
			ChatModel:          chatModel,
			MemoryDBPath:       cfg.DBPath,
			Embedder:           embedder,
			EmbeddingDimension: cfg.EmbeddingDimension,
			ChunkSize:          cfg.ChunkSize,
			PromptPath:         cfg.PromptPath,
		})
		if err != nil {
			initErr = fmt.Errorf("初始化 StoreController 失败: %w", err)
			return
		}

		reviewStore, err := store.InitReviewStore(cfg.DBPath)
		if err != nil {
			initErr = fmt.Errorf("初始化 ReviewStore 失败: %w", err)
			return
		}

		agent := agent.NewAgent(
			chatModel,
			tr,
			agent.WithMaxToolRounds(cfg.MaxToolRounds),
			agent.WithUsageTracker(agent.NewUsageTracker()),
			agent.WithMemoryController(controller),
		)

		mu.Lock()
		worker = &Worker{
			Agent:       agent,
			ReviewStore: reviewStore,
		}
		mu.Unlock()
	})

	mu.RLock()
	defer mu.RUnlock()
	if initErr != nil {
		return nil, initErr
	}

	return worker, nil
}

func GetWorker() (*Worker, error) {
	mu.RLock()
	defer mu.RUnlock()

	if worker == nil {
		return nil, fmt.Errorf("Worker 尚未初始化，请先调用 InitWorker")
	}
	return worker, nil
}

func ResetWorker() {
	mu.Lock()
	defer mu.Unlock()

	initOnce = sync.Once{}
	worker = nil
	initErr = nil
}

func (w *Worker) Close() error {
	if w.ReviewStore != nil {
		return w.ReviewStore.Close()
	}
	return nil
}
