package config

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
)

type FeishuWebhookConfig struct {
	WebhookURL string // 飞书提供的 webhook URL
	Secret     string // 签名密钥（可选）
	Name       string // 自定义名称，用于标识
}

type Config struct {
	Port                string
	GitHubToken         string
	GitHubWebhookSecret string
	OpenAIBase          string
	OpenAIKey           string
	ModelName           string
	DBPath              string

	ThinkEnabled      bool
	ThinkBudgetTokens int

	MaxHistoryMessages int
	ReserveTokens      int

	EmbedderBaseURL    string
	EmbedderModelID    string
	EmbeddingDimension int
	ChunkSize          int

	PromptPath string
	SkillsPath string

	MaxToolRounds int

	FeishuWebhooks []FeishuWebhookConfig

	// ---- 报告相关 ----
	ReportOutputDir string // 报告文件输出目录
	PRismHost       string // 服务域名，用于拼接完整报告链接（如 prism.example.com）
	PRismScheme     string // 协议，http 或 https
}

func Load() *Config {
	loadEnvFile()

	return &Config{
		Port:                env("PORT", "8080"),
		GitHubToken:         os.Getenv("GITHUB_TOKEN"),
		GitHubWebhookSecret: os.Getenv("GITHUB_WEBHOOK_SECRET"),
		OpenAIBase:          env("OPENAI_BASE_URL", "https://token-plan-cn.xiaomimimo.com/v1"),
		OpenAIKey:           os.Getenv("OPENAI_API_KEY"),
		ModelName:           env("MODEL_NAME", "mimo-v2.5-pro"),
		DBPath:              env("DB_PATH", "./prism.db"),

		ThinkEnabled: envBool("THINK_ENABLED", false),

		MaxHistoryMessages: envInt("MAX_HISTORY_MESSAGES", 50),
		ReserveTokens:      envInt("RESERVE_TOKENS", 4096),

		EmbedderBaseURL:    env("EMBEDDER_BASE_URL", "http://localhost:11434"),
		EmbedderModelID:    env("EMBEDDER_MODEL_ID", "nomic-embed-text"),
		EmbeddingDimension: envInt("EMBEDDING_DIMENSION", 768),
		ChunkSize:          envInt("CHUNK_SIZE", 1000),

		PromptPath: env("PROMPT_PATH", "./prompts"),
		SkillsPath: env("SKILLS_PATH", "./skills"),

		MaxToolRounds: envInt("MAX_TOOL_ROUNDS", 50),

		FeishuWebhooks: loadFeishuWebhooks(),

		// ---- 报告相关 ----
		ReportOutputDir: env("PR_REVIEW_OUTPUT_DIR", "output/pr-reviews"),
		PRismHost:       env("PRISM_HOST", ""),
		PRismScheme:     env("PRISM_SCHEME", "https"),
	}
}

// BaseURL 返回拼接好的完整站点前缀，如 https://prism.example.com
// 未配置 PRISM_HOST 时返回空字符串，调用方自行处理降级逻辑
func (c *Config) BaseURL() string {
	if c.PRismHost == "" {
		return ""
	}
	scheme := c.PRismScheme
	if scheme == "" {
		scheme = "https"
	}
	return scheme + "://" + c.PRismHost
}

// ReportBaseURL 返回报告页面的根路径
func (c *Config) ReportBaseURL() string {
	base := c.BaseURL()
	if base == "" {
		return "/reports"
	}
	return base + "/reports"
}

func loadFeishuWebhooks() []FeishuWebhookConfig {
	var webhooks []FeishuWebhookConfig

	feishuConfigs := os.Getenv("FEISHU_WEBHOOKS")
	if feishuConfigs == "" {
		return webhooks
	}

	pairs := strings.Split(feishuConfigs, ";")
	for _, pair := range pairs {
		parts := strings.SplitN(pair, "|", 3)
		if len(parts) >= 2 {
			config := FeishuWebhookConfig{
				Name:       strings.TrimSpace(parts[0]),
				WebhookURL: strings.TrimSpace(parts[1]),
			}
			if len(parts) == 3 {
				config.Secret = strings.TrimSpace(parts[2])
			}
			webhooks = append(webhooks, config)
		}
	}

	return webhooks
}

func loadEnvFile() {
	envPaths := []string{
		".env",
		"../.env",
		"../../.env",
		filepath.Join(".", ".env"),
	}

	for _, path := range envPaths {
		if err := godotenv.Load(path); err == nil {
			return
		}
	}

	log.Println("警告: 未找到 .env 文件，将使用默认值或系统环境变量")
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		return v == "true" || v == "1" || v == "yes"
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return fallback
}
