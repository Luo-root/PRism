package store

import (
	"github.com/Luo-root/pulse/components/chatmodel"
	"github.com/Luo-root/pulse/components/memory"
	"github.com/Luo-root/pulse/components/schema"
	"github.com/Luo-root/pulse/components/tools"
	"gorm.io/gorm/logger"
)

type StoreConfig struct {
	MaxHistoryMessages int
	ReserveTokens      int
	ChatModel          chatmodel.BaseModel
	MemoryDBPath       string
	Embedder           memory.Embedder
	EmbeddingDimension int
	ChunkSize          int
	PromptPath         string
}

func InitStoreController(cfg *StoreConfig) (*memory.Controller, error) {
	wm := memory.NewWindowManager(
		memory.WindowConfig{
			MaxHistoryMessages: cfg.MaxHistoryMessages,
			ReserveTokens:      cfg.ReserveTokens,
		},
		cfg.ChatModel,
		nil,
	)

	sm := memory.NewWindowShortMemory(wm, cfg.ChatModel, memory.DefaultSummaryFunc())

	lgc := memory.DefaultGormStoreConfig()

	lgc.DBPath = cfg.MemoryDBPath
	lgc.EmbeddingDimension = cfg.EmbeddingDimension
	lgc.ChunkSize = cfg.ChunkSize
	lgc.LogLevel = logger.Error

	lm, err := memory.NewGormStore(lgc, cfg.Embedder.Embed)
	if err != nil {
		return nil, err
	}

	systemPrompt, err := tools.NewPromptLoader(cfg.PromptPath).LoadAllDefaultPrompt()
	if err != nil {
		return nil, err
	}

	return memory.NewController([]*schema.Message{schema.SystemMessage(systemPrompt)}, sm, lm), nil
}
