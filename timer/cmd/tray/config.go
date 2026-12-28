package main

import (
	"strings"

	"github.com/injoyai/conv"
	"github.com/injoyai/conv/cfg"
)

func initTrayConfig(userFile, exeFile string) {
	// 只补充托盘版的通知密钥，避免空模板或其他字段覆盖原有配置（例如登录密码）。
	const field = "notice.serverchan.key"
	overrides := conv.NewMap(nil)
	for _, file := range []string{userFile, exeFile} {
		source := cfg.WithFile(file)
		if source == nil {
			continue
		}
		if key := strings.TrimSpace(source.GetVar(field).String()); key != "" {
			overrides.Set(field, key)
			break
		}
	}
	cfg.Init(overrides, cfg.WithDefaultFile(), cfg.WithEnv())
}
