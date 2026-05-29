package config

import (
	"testing"
)

func TestName(t *testing.T) {
	cfg := Load()
	if cfg == nil {
		t.Fatalf("未加载到配置文件")
	}
	t.Logf("%v", cfg)
}
