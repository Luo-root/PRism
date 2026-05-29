package config

import (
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
