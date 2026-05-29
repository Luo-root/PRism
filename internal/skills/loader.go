package skills

import (
	"github.com/Luo-root/pulse/components/skill"
	"github.com/Luo-root/pulse/components/tools"
)

type LoaderConfig struct {
	Registry *tools.ToolRegistry
}

func InitSkillsLoader(cfg *LoaderConfig) *skill.SkillLoader {
	sr := skill.NewSkillRegistry()
	return skill.NewSkillLoader(sr, cfg.Registry)
}
