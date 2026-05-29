package worker

import (
	"fmt"
	"sync"

	"github.com/Luo-root/pulse/components/agent"
	"github.com/Luo-root/pulse/components/chatmodel/openai"
	"github.com/Luo-root/pulse/components/sandbox"
	"github.com/Luo-root/pulse/components/tools"
	"github.com/luo-root/prism/internal/config"
	"github.com/luo-root/prism/internal/model"
	"github.com/luo-root/prism/internal/skills"
	"github.com/luo-root/prism/internal/store"
)

var (
	workerInstance agent.AgentInterface
	initOnce       sync.Once
	initErr        error
)

func InitWorker(cfg config.Config) (agent.AgentInterface, error) {
	initOnce.Do(func() {
		tr := tools.NewToolRegistry()
		tools.RegisterEnvTools(tr)
		tools.RegisterWebTools(tr)
		sb := sandbox.NewProcessSandbox(sandbox.ProcessConfig{})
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

		workerInstance = agent.NewAgent(
			chatModel,
			tr,
			agent.WithMaxToolRounds(cfg.MaxToolRounds),
			agent.WithUsageTracker(agent.NewUsageTracker()),
			agent.WithMemoryController(controller),
		)
	})

	if initErr != nil {
		return nil, initErr
	}

	return workerInstance, nil
}

func GetWorker() (agent.AgentInterface, error) {
	if workerInstance == nil {
		return nil, fmt.Errorf("Worker 尚未初始化，请先调用 InitWorker")
	}
	return workerInstance, nil
}

func ResetWorker() {
	initOnce = sync.Once{}
	workerInstance = nil
	initErr = nil
}
