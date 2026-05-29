package store

import "github.com/Luo-root/pulse/components/memory"

type EmbedderConfig struct {
	BaseURL string
	ModelID string
}

func InitEmbedder(cfg *EmbedderConfig) memory.Embedder {
	return memory.NewOllamaEmbedder(cfg.BaseURL, cfg.ModelID)
}
