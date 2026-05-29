package model

import (
	"fmt"

	"github.com/Luo-root/pulse/components/chatmodel"
	"github.com/Luo-root/pulse/components/chatmodel/openai"
	"github.com/Luo-root/pulse/components/tools"
)

type ChatModelConfig struct {
	BaseURL  string
	Model    string
	ApiKey   string
	Think    *openai.Thinking
	Registry *tools.ToolRegistry
}

func InitChatModel(cfg *ChatModelConfig) (chatmodel.BaseModel, error) {
	if cfg == nil {
		return nil, fmt.Errorf("配置不能为空")
	}

	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("BaseURL 不能为空")
	}

	if cfg.Model == "" {
		return nil, fmt.Errorf("Model 不能为空")
	}

	if cfg.ApiKey == "" {
		return nil, fmt.Errorf("ApiKey 不能为空")
	}

	if cfg.Registry == nil {
		return nil, fmt.Errorf("ToolRegistry 不能为空")
	}

	return openai.NewChatModel(&openai.ChatModelConfig{
		BaseURL:  cfg.BaseURL,
		Model:    cfg.Model,
		APIKey:   cfg.ApiKey,
		Thinking: *cfg.Think,
		Tools:    cfg.Registry.GetEnabledTools(),
	})
}
