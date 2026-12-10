package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveLoadAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.json")
	cfg := &Config{HubURL: "https://bot.example/", Token: "mbnode_abc", Name: "node-1", Workdir: "/tmp", TaskTimeoutSec: 90}
	if err := Save(path, cfg); err != nil {
		t.Fatalf("save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600, got %o", info.Mode().Perm())
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.HubURL != "https://bot.example" || got.Name != "node-1" || got.TaskTimeoutSec != 90 {
		t.Fatalf("unexpected config: %+v", got)
	}
}

func TestValidate(t *testing.T) {
	cases := []Config{
		{HubURL: "", Token: "mbnode_x"},
		{HubURL: "ftp://example", Token: "mbnode_x"},
		{HubURL: "https://example", Token: "wrong"},
	}
	for _, cfg := range cases {
		cfg.ApplyDefaults()
		if err := cfg.Validate(); err == nil {
			t.Fatalf("expected validation error for %+v", cfg)
		}
	}
	ok := &Config{HubURL: "https://example", Token: "mbnode_abc"}
	ok.ApplyDefaults()
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestApplyEnv(t *testing.T) {
	env := map[string]string{
		"MATEBOT_HUB_URL":    " https://hub.test/ ",
		"MATEBOT_NODE_TOKEN": "mbnode_zzz",
		"MATEBOT_NODE_NAME":  "node-env",
		"MATEBOT_WORKDIR":    "/work",
		"OPENROUTER_API_KEY": "sk-or-test",
	}
	cfg := &Config{}
	cfg.ApplyEnv(func(k string) string { return env[k] })
	if cfg.HubURL != "https://hub.test" || cfg.Token != "mbnode_zzz" || cfg.Name != "node-env" || cfg.Workdir != "/work" || cfg.OpenRouterAPIKey != "sk-or-test" {
		t.Fatalf("env not applied: %+v", cfg)
	}
	if cfg.TaskTimeoutSec != 180 {
		t.Fatalf("expected default timeout 180, got %d", cfg.TaskTimeoutSec)
	}
}
