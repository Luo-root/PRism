package config

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
)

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
	}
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
