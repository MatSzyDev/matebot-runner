// Package config stores the local runner configuration in ~/.matebot-runner/config.json.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	DirName     = ".matebot-runner"
	FileName    = "config.json"
	TokenPrefix = "mbnode_"
)

// Config is the persistent runner configuration.
type Config struct {
	HubURL           string `json:"hub_url"`
	Token            string `json:"token"`
	Name             string `json:"name"`
	Workdir          string `json:"workdir"`
	OpenRouterAPIKey string `json:"openrouter_api_key,omitempty"`
	TaskTimeoutSec   int    `json:"task_timeout_sec,omitempty"`
}

// DefaultDir returns ~/.matebot-runner.
func DefaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, DirName), nil
}

// DefaultPath returns ~/.matebot-runner/config.json.
func DefaultPath() (string, error) {
	dir, err := DefaultDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, FileName), nil
}

// Load reads a config file and applies defaults.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	cfg.ApplyDefaults()
	return &cfg, nil
}

// Save writes the config as 0600 (Unix) and creates the directory as 0700.
func Save(path string, cfg *Config) error {
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o700)
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

// ApplyDefaults fills empty fields with safe defaults.
func (c *Config) ApplyDefaults() {
	c.HubURL = strings.TrimRight(strings.TrimSpace(c.HubURL), "/")
	c.Token = strings.TrimSpace(c.Token)
	c.Name = strings.TrimSpace(c.Name)
	c.Workdir = strings.TrimSpace(c.Workdir)
	c.OpenRouterAPIKey = strings.TrimSpace(c.OpenRouterAPIKey)
	if c.Name == "" {
		if host, err := os.Hostname(); err == nil && host != "" {
			c.Name = host
		} else {
			c.Name = "matebot-runner"
		}
	}
	if c.TaskTimeoutSec <= 0 {
		c.TaskTimeoutSec = 180
	}
}

// Validate checks the minimal required fields.
func (c *Config) Validate() error {
	if c.HubURL == "" {
		return errors.New("hub URL is required")
	}
	if !strings.HasPrefix(c.HubURL, "http://") && !strings.HasPrefix(c.HubURL, "https://") {
		return errors.New("hub URL must start with http:// or https://")
	}
	if !strings.HasPrefix(c.Token, TokenPrefix) {
		return fmt.Errorf("node token must start with %q", TokenPrefix)
	}
	return nil
}

// ApplyEnv overrides config fields from MATEBOT_* and OPENROUTER_API_KEY.
func (c *Config) ApplyEnv(getenv func(string) string) {
	if v := strings.TrimSpace(getenv("MATEBOT_HUB_URL")); v != "" {
		c.HubURL = v
	}
	if v := strings.TrimSpace(getenv("MATEBOT_NODE_TOKEN")); v != "" {
		c.Token = v
	}
	if v := strings.TrimSpace(getenv("MATEBOT_NODE_NAME")); v != "" {
		c.Name = v
	}
	if v := strings.TrimSpace(getenv("MATEBOT_WORKDIR")); v != "" {
		c.Workdir = v
	}
	if v := strings.TrimSpace(getenv("OPENROUTER_API_KEY")); v != "" {
		c.OpenRouterAPIKey = v
	}
	c.ApplyDefaults()
}
