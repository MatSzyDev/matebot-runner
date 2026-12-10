package service

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestPaths(t *testing.T) {
	home := t.TempDir()
	cases := map[string]string{
		"darwin":  filepath.Join(home, "Library", "LaunchAgents", "eu.matebot.runner.plist"),
		"linux":   filepath.Join(home, ".config", "systemd", "user", "matebot-runner.service"),
		"windows": "Task Scheduler: MateBotRunner",
	}
	for goos, want := range cases {
		got, err := ManifestPathFor(goos, home)
		if err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		if got != want {
			t.Fatalf("%s path = %q, want %q", goos, got, want)
		}
	}
	if _, err := ManifestPathFor("plan9", home); err == nil {
		t.Fatal("expected unsupported OS error")
	}
}

func TestLaunchdPlist(t *testing.T) {
	home := t.TempDir()
	plist := LaunchdPlist(home, "/usr/local/bin/matebot-runner", "/Users/x/.matebot-runner/config.json")
	for _, want := range []string{"eu.matebot.runner", "<string>start</string>", "--config", "RunAtLoad", "KeepAlive", "matebot-runner.out.log"} {
		if !strings.Contains(plist, want) {
			t.Fatalf("plist missing %q:\n%s", want, plist)
		}
	}
}

func TestSystemdUnit(t *testing.T) {
	unit := SystemdUnit("/home/x/bin/matebot-runner", "/home/x/.matebot-runner/config.json")
	for _, want := range []string{"[Unit]", "ExecStart=", "start --config", "Restart=on-failure", "WantedBy=default.target"} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
}

func TestWindowsCommand(t *testing.T) {
	cmd := WindowsCommand(`C:\Tools\matebot-runner.exe`, `C:\Users\x\.matebot-runner\config.json`)
	for _, want := range []string{"schtasks", "/Create", "ONLOGON", "MateBotRunner", "start --config"} {
		if !strings.Contains(cmd, want) {
			t.Fatalf("windows command missing %q:\n%s", want, cmd)
		}
	}
}

func TestStatusNotInstalled(t *testing.T) {
	mgr := &Manager{
		GOOS:       "linux",
		Home:       t.TempDir(),
		BinPath:    "/bin/true",
		ConfigPath: "/tmp/config.json",
		Output:     func(string, ...string) (string, error) { return "", nil },
	}
	if got := mgr.Status(); got != "not installed" {
		t.Fatalf("status = %q", got)
	}
}
