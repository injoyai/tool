package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/injoyai/conv/cfg"
)

func TestTrayConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("tray_test_env", "available")
	writeConfig := func(dir, key string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(path, []byte("password: "+key+"\nnotice:\n  serverchan:\n    key: "+key+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	writeConfig("config", "working-dir")
	exe := writeConfig(filepath.Join(t.TempDir(), "config"), "executable")
	user := writeConfig(filepath.Join(t.TempDir(), "timer", "config"), "user")
	empty := writeConfig(t.TempDir(), `""`)
	blank := writeConfig(t.TempDir(), `"   "`)
	for _, tc := range []struct{ user, exe, want string }{
		{user, exe, "user"},
		{empty, exe, "executable"},
		{blank, empty, "working-dir"},
		{"missing.yaml", exe, "executable"},
		{"missing.yaml", "missing.yaml", "working-dir"},
	} {
		initTrayConfig(tc.user, tc.exe)
		if cfg.GetString("notice.serverchan.key") != tc.want {
			t.Errorf("未读取预期的 %s 配置", tc.want)
		}
		if cfg.GetString("tray_test_env") != "available" {
			t.Error("环境变量回退失效")
		}
		if cfg.GetString("password") != "working-dir" {
			t.Error("通知配置不应覆盖原来的登录密码")
		}
	}
}
