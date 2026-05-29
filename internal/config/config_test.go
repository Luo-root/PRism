package config

import (
	"os"
	"testing"
)

func TestLoad(t *testing.T) {
	cfg := Load()

	if cfg == nil {
		t.Fatalf("配置加载失败：返回 nil")
	}

	t.Run("基础配置", func(t *testing.T) {
		if cfg.Port == "" {
			t.Error("Port 不能为空")
		}
		if cfg.Port != "8080" {
			t.Errorf("Port 期望 8080，实际 %s", cfg.Port)
		}

		if cfg.OpenAIBase == "" {
			t.Error("OpenAIBase 不能为空")
		}

		if cfg.ModelName == "" {
			t.Error("ModelName 不能为空")
		}

		if cfg.DBPath == "" {
			t.Error("DBPath 不能为空")
		}
	})

	t.Run("GitHub配置", func(t *testing.T) {
		if cfg.GitHubToken == "" {
			t.Log("警告: GitHubToken 未配置（可能使用系统环境变量）")
		}

		if cfg.GitHubWebhookSecret == "" {
			t.Log("警告: GitHubWebhookSecret 未配置（可能使用系统环境变量）")
		}
	})

	t.Run("思考模式配置", func(t *testing.T) {
		t.Logf("ThinkEnabled: %v", cfg.ThinkEnabled)
		t.Logf("ThinkBudgetTokens: %d", cfg.ThinkBudgetTokens)

		if cfg.ThinkBudgetTokens <= 0 {
			t.Errorf("ThinkBudgetTokens 应该大于 0，实际 %d", cfg.ThinkBudgetTokens)
		}
	})

	t.Run("记忆管理配置", func(t *testing.T) {
		if cfg.MaxHistoryMessages <= 0 {
			t.Errorf("MaxHistoryMessages 应该大于 0，实际 %d", cfg.MaxHistoryMessages)
		}

		if cfg.ReserveTokens <= 0 {
			t.Errorf("ReserveTokens 应该大于 0，实际 %d", cfg.ReserveTokens)
		}
	})

	t.Run("向量嵌入配置", func(t *testing.T) {
		if cfg.EmbedderBaseURL == "" {
			t.Error("EmbedderBaseURL 不能为空")
		}

		if cfg.EmbedderModelID == "" {
			t.Error("EmbedderModelID 不能为空")
		}

		if cfg.EmbeddingDimension <= 0 {
			t.Errorf("EmbeddingDimension 应该大于 0，实际 %d", cfg.EmbeddingDimension)
		}

		if cfg.ChunkSize <= 0 {
			t.Errorf("ChunkSize 应该大于 0，实际 %d", cfg.ChunkSize)
		}
	})

	t.Run("路径配置", func(t *testing.T) {
		if cfg.PromptPath == "" {
			t.Error("PromptPath 不能为空")
		}

		if cfg.SkillsPath == "" {
			t.Error("SkillsPath 不能为空")
		}
	})

	t.Run("工具调用配置", func(t *testing.T) {
		if cfg.MaxToolRounds <= 0 {
			t.Errorf("MaxToolRounds 应该大于 0，实际 %d", cfg.MaxToolRounds)
		}
		t.Logf("MaxToolRounds: %d", cfg.MaxToolRounds)
	})

	t.Logf("完整配置: %+v", cfg)
}

func TestEnvHelper(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		value    string
		fallback string
		expected string
	}{
		{
			name:     "环境变量存在",
			key:      "TEST_ENV_VAR",
			value:    "test_value",
			fallback: "fallback",
			expected: "test_value",
		},
		{
			name:     "环境变量不存在",
			key:      "NON_EXISTENT_VAR",
			value:    "",
			fallback: "fallback",
			expected: "fallback",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value != "" {
				os.Setenv(tt.key, tt.value)
				defer os.Unsetenv(tt.key)
			}

			result := env(tt.key, tt.fallback)
			if result != tt.expected {
				t.Errorf("env() = %v, 期望 %v", result, tt.expected)
			}
		})
	}
}

func TestEnvBoolHelper(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		fallback bool
		expected bool
	}{
		{"true 字符串", "true", false, true},
		{"1 字符串", "1", false, true},
		{"yes 字符串", "yes", false, true},
		{"false 字符串", "false", true, false},
		{"0 字符串", "0", true, false},
		{"空字符串使用 fallback", "", true, true},
		{"空字符串使用 fallback false", "", false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value != "" {
				os.Setenv("TEST_BOOL", tt.value)
				defer os.Unsetenv("TEST_BOOL")
			} else {
				os.Unsetenv("TEST_BOOL")
			}

			result := envBool("TEST_BOOL", tt.fallback)
			if result != tt.expected {
				t.Errorf("envBool() = %v, 期望 %v", result, tt.expected)
			}
		})
	}
}

func TestEnvIntHelper(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		fallback int
		expected int
	}{
		{"有效数字", "123", 0, 123},
		{"零值", "0", 999, 0},
		{"负数", "-10", 0, -10},
		{"无效字符串使用 fallback", "abc", 42, 42},
		{"空字符串使用 fallback", "", 42, 42},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.value != "" {
				os.Setenv("TEST_INT", tt.value)
				defer os.Unsetenv("TEST_INT")
			} else {
				os.Unsetenv("TEST_INT")
			}

			result := envInt("TEST_INT", tt.fallback)
			if result != tt.expected {
				t.Errorf("envInt() = %v, 期望 %v", result, tt.expected)
			}
		})
	}
}

func TestLoadEnvFile(t *testing.T) {
	t.Run("多次调用不 panic", func(t *testing.T) {
		loadEnvFile()
		loadEnvFile()
		loadEnvFile()
	})
}
