// Package service installs the runner as a per-user background service.
package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Label is the service identifier used by launchd, systemd and Task Scheduler.
const Label = "matebot-runner"

// Manager installs, removes and queries the user service.
type Manager struct {
	GOOS       string
	Home       string
	BinPath    string
	ConfigPath string
	Run        func(name string, args ...string) error
	Output     func(name string, args ...string) (string, error)
}

// New returns a Manager for the current OS.
func New(binPath, configPath string) (*Manager, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Manager{
		GOOS:       runtime.GOOS,
		Home:       home,
		BinPath:    binPath,
		ConfigPath: configPath,
		Run: func(name string, args ...string) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			return cmd.Run()
		},
		Output: func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).CombinedOutput()
			return string(out), err
		},
	}, nil
}

// ManifestPath returns the manifest location for the OS.
func (m *Manager) ManifestPath() (string, error) {
	return ManifestPathFor(m.GOOS, m.Home)
}

// ManifestPathFor is testable across operating systems.
func ManifestPathFor(goos, home string) (string, error) {
	if home == "" {
		return "", errors.New("home directory is required")
	}
	switch goos {
	case "darwin":
		return filepath.Join(home, "Library", "LaunchAgents", "eu.matebot.runner.plist"), nil
	case "linux":
		return filepath.Join(home, ".config", "systemd", "user", "matebot-runner.service"), nil
	case "windows":
		return "Task Scheduler: MateBotRunner", nil
	default:
		return "", fmt.Errorf("unsupported OS: %s", goos)
	}
}

// Manifest returns the service file path and content for the OS.
func Manifest(goos, home, binPath, configPath string) (string, string, error) {
	path, err := ManifestPathFor(goos, home)
	if err != nil {
		return "", "", err
	}
	switch goos {
	case "darwin":
		return path, LaunchdPlist(home, binPath, configPath), nil
	case "linux":
		return path, SystemdUnit(binPath, configPath), nil
	case "windows":
		return path, WindowsCommand(binPath, configPath), nil
	}
	return "", "", fmt.Errorf("unsupported OS: %s", goos)
}

// LaunchdPlist builds a launchd agent definition.
func LaunchdPlist(home, binPath, configPath string) string {
	logs := filepath.Join(home, "Library", "Logs")
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>eu.matebot.runner</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>start</string>
    <string>--config</string>
    <string>%s</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ProcessType</key><string>Background</string>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, xmlEscape(binPath), xmlEscape(configPath), xmlEscape(filepath.Join(logs, "matebot-runner.out.log")), xmlEscape(filepath.Join(logs, "matebot-runner.err.log")))
}

// SystemdUnit builds a user unit.
func SystemdUnit(binPath, configPath string) string {
	return fmt.Sprintf(`[Unit]
Description=MateBot Runner (local AI node)
After=network-online.target

[Service]
Type=simple
ExecStart=%s start --config %s
Restart=on-failure
RestartSec=5
Environment=NO_COLOR=1

[Install]
WantedBy=default.target
`, quoteExec(binPath), quoteExec(configPath))
}

// WindowsCommand returns the schtasks command line.
func WindowsCommand(binPath, configPath string) string {
	return fmt.Sprintf(`schtasks /Create /SC ONLOGON /TN MateBotRunner /TR "\"%s\" start --config \"%s\"" /F`, binPath, configPath)
}

// Install writes and enables the service.
func (m *Manager) Install() error {
	path, content, err := Manifest(m.GOOS, m.Home, m.BinPath, m.ConfigPath)
	if err != nil {
		return err
	}
	switch m.GOOS {
	case "darwin":
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
		_ = m.Run("launchctl", "unload", path)
		return m.Run("launchctl", "load", "-w", path)
	case "linux":
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
		if err := m.Run("systemctl", "--user", "daemon-reload"); err != nil {
			return err
		}
		return m.Run("systemctl", "--user", "enable", "--now", "matebot-runner.service")
	case "windows":
		tr := fmt.Sprintf(`"%s" start --config "%s"`, m.BinPath, m.ConfigPath)
		return m.Run("schtasks", "/Create", "/SC", "ONLOGON", "/TN", "MateBotRunner", "/TR", tr, "/F")
	}
	return fmt.Errorf("unsupported OS: %s", m.GOOS)
}

// Uninstall disables and removes the service.
func (m *Manager) Uninstall() error {
	path, _, err := Manifest(m.GOOS, m.Home, m.BinPath, m.ConfigPath)
	if err != nil {
		return err
	}
	switch m.GOOS {
	case "darwin":
		_ = m.Run("launchctl", "unload", path)
		return os.Remove(path)
	case "linux":
		_ = m.Run("systemctl", "--user", "disable", "--now", "matebot-runner.service")
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		_ = m.Run("systemctl", "--user", "daemon-reload")
		return nil
	case "windows":
		return m.Run("schtasks", "/Delete", "/TN", "MateBotRunner", "/F")
	}
	return fmt.Errorf("unsupported OS: %s", m.GOOS)
}

// Status returns a short human-readable state.
func (m *Manager) Status() string {
	path, _, err := Manifest(m.GOOS, m.Home, m.BinPath, m.ConfigPath)
	if err != nil {
		return "unsupported"
	}
	switch m.GOOS {
	case "darwin":
		if _, statErr := os.Stat(path); statErr != nil {
			return "not installed"
		}
		if out, runErr := m.Output("launchctl", "list", "eu.matebot.runner"); runErr == nil && strings.Contains(out, "PID") {
			return "running"
		}
		return "installed, not running"
	case "linux":
		if _, statErr := os.Stat(path); statErr != nil {
			return "not installed"
		}
		if _, runErr := m.Output("systemctl", "--user", "is-active", "--quiet", "matebot-runner.service"); runErr == nil {
			return "running"
		}
		return "installed, not running"
	case "windows":
		if _, runErr := m.Output("schtasks", "/Query", "/TN", "MateBotRunner"); runErr == nil {
			return "installed"
		}
		return "not installed"
	}
	return "unsupported"
}

func quoteExec(value string) string {
	if strings.ContainsAny(value, " \t\"") {
		return `"` + strings.ReplaceAll(value, `"`, `\"`) + `"`
	}
	return value
}

func xmlEscape(value string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(value)
}
