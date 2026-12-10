// Command matebot-runner is a lightweight MateBot node client.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/MatSzyDev/matebot-runner/internal/config"
	"github.com/MatSzyDev/matebot-runner/internal/engines"
	"github.com/MatSzyDev/matebot-runner/internal/hub"
	"github.com/MatSzyDev/matebot-runner/internal/service"
	"github.com/MatSzyDev/matebot-runner/internal/telemetry"
)

var (
	version   = "0.1.0"
	commit    = "dev"
	buildDate = "unknown"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "matebot-runner:", err)
		os.Exit(1)
	}
}

func logf(format string, args ...any) {
	fmt.Printf("[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

func defaultConfigPath() string {
	if path, err := config.DefaultPath(); err == nil {
		return path
	}
	return "config.json"
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	switch args[0] {
	case "init":
		return cmdInit(args[1:])
	case "start":
		return cmdStart(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "service":
		return cmdService(args[1:])
	case "version", "--version", "-v":
		fmt.Printf("matebot-runner %s (commit %s, built %s, %s/%s)\n", version, commit, buildDate, runtime.GOOS, runtime.GOARCH)
		return nil
	case "help", "--help", "-h":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage() {
	fmt.Print(`matebot-runner — lokalny węzeł MateBot (Go, bez zależności)

Użycie:
  matebot-runner init --url https://bot.matebot.eu --token mbnode_... [--name ...] [--workdir ...]
  matebot-runner start [--once] [--config PATH] [--url ...] [--token ...] [--name ...] [--workdir ...]
  matebot-runner doctor [--config PATH]
  matebot-runner service install|uninstall|status [--config PATH]
  matebot-runner version

ENV: MATEBOT_HUB_URL, MATEBOT_NODE_TOKEN, MATEBOT_NODE_NAME,
     MATEBOT_WORKDIR, OPENROUTER_API_KEY
`)
}

type commonFlags struct {
	url, token, name, workdir, configPath, openrouterKey string
	timeoutSec                                           int
}

func addCommon(fs *flag.FlagSet, c *commonFlags, withTimeout bool) {
	fs.StringVar(&c.url, "url", "", "Hub URL (np. https://bot.matebot.eu)")
	fs.StringVar(&c.token, "token", "", "node token mbnode_...")
	fs.StringVar(&c.name, "name", "", "node name")
	fs.StringVar(&c.workdir, "workdir", "", "default working directory")
	fs.StringVar(&c.configPath, "config", defaultConfigPath(), "config file path")
	fs.StringVar(&c.openrouterKey, "openrouter-key", "", "OpenRouter API key")
	if withTimeout {
		fs.IntVar(&c.timeoutSec, "timeout", 0, "per-task timeout in seconds (default 180)")
	}
}

func (c *commonFlags) apply(cfg *config.Config, fs *flag.FlagSet) {
	if fs.Lookup("url") != nil && c.url != "" {
		cfg.HubURL = c.url
	}
	if c.token != "" {
		cfg.Token = c.token
	}
	if c.name != "" {
		cfg.Name = c.name
	}
	if c.workdir != "" {
		cfg.Workdir = c.workdir
	}
	if c.openrouterKey != "" {
		cfg.OpenRouterAPIKey = c.openrouterKey
	}
	if c.timeoutSec > 0 {
		cfg.TaskTimeoutSec = c.timeoutSec
	}
	cfg.ApplyDefaults()
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	var c commonFlags
	addCommon(fs, &c, true)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := &config.Config{}
	cfg.ApplyEnv(os.Getenv)
	c.apply(cfg, fs)
	if err := cfg.Validate(); err != nil {
		return err
	}
	client := hub.New(cfg.HubURL, cfg.Token, version)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := client.Poll(ctx, hub.PollRequest{
		Hostname:  hostname(),
		OSInfo:    osInfo(),
		Engines:   []hub.EngineReport{},
		Telemetry: telemetryMap(version),
	})
	if err != nil {
		return fmt.Errorf("connection test failed: %w", err)
	}
	if err := config.Save(c.configPath, cfg); err != nil {
		return err
	}
	logf("Config saved to %s (0600). Node: %s", c.configPath, cfg.Name)
	logf("Start the runner with: matebot-runner start")
	return nil
}

func cmdStart(args []string) error {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	var c commonFlags
	addCommon(fs, &c, true)
	once := fs.Bool("once", false, "run one poll cycle and exit")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig(c.configPath)
	if err != nil {
		return err
	}
	cfg.ApplyEnv(os.Getenv)
	c.apply(cfg, fs)
	if err := cfg.Validate(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	client := hub.New(cfg.HubURL, cfg.Token, version)
	logf("Runner start: %s → %s", cfg.Name, cfg.HubURL)

	backoff := 2 * time.Second
	for {
		cycleCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		resp, err := client.Poll(cycleCtx, hub.PollRequest{
			Hostname:  hostname(),
			OSInfo:    osInfo(),
			Engines:   engineReports(cfg.OpenRouterAPIKey),
			Telemetry: telemetryMap(version),
		})
		cancel()
		if err != nil {
			if errors.Is(err, hub.ErrUnauthorized) {
				return errors.New("node token rejected (401). Check whether this node was revoked")
			}
			logf("Poll failed: %v. Retrying in %s.", err, backoff)
			if *once {
				return err
			}
			if !sleepCtx(ctx, backoff) {
				return nil
			}
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			continue
		}
		backoff = 2 * time.Second
		if resp.Task != nil {
			runTask(ctx, client, cfg, *resp.Task)
			if *once {
				return nil
			}
			continue
		}
		if *once {
			logf("No queued tasks.")
			return nil
		}
		delay := time.Duration(resp.NextPollMS) * time.Millisecond
		if delay < time.Second {
			delay = time.Second
		}
		if !sleepCtx(ctx, delay) {
			return nil
		}
	}
}

func runTask(parent context.Context, client *hub.Client, cfg *config.Config, task hub.Task) {
	prompt := strings.TrimSpace(task.Payload.Message)
	if prompt == "" {
		prompt = strings.TrimSpace(task.Payload.Prompt)
	}
	engine := strings.TrimSpace(task.Engine)
	model := strings.TrimSpace(task.Model)
	logf("Task %s (%s) engine=%s model=%s", task.ID, task.Type, engine, valueOr(model, "default"))

	startCtx, cancel := context.WithTimeout(parent, 20*time.Second)
	_ = client.Chunk(startCtx, task.ID, hub.ChunkRequest{
		ProgressText: "Runner uruchomił silnik " + engine + ".",
		StepsText:    "• Odebrano zadanie na " + hostname() + "\n• Uruchamiam " + engine + "\n",
	})
	cancel()

	if prompt == "" {
		completeTask(parent, client, task, hub.CompleteRequest{Status: "error", ErrorText: "Zadanie bez treści.", ModelUsed: model})
		return
	}

	taskTimeout := time.Duration(cfg.TaskTimeoutSec) * time.Second
	if taskTimeout <= 0 {
		taskTimeout = 180 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, taskTimeout)
	defer cancel()

	history := make([]engines.Message, 0, len(task.Payload.History))
	for _, m := range task.Payload.History {
		history = append(history, engines.Message{Role: m.Role, Content: m.Content})
	}

	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				chunkCtx, chunkCancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = client.Chunk(chunkCtx, task.ID, hub.ChunkRequest{
					ProgressText: "Silnik " + engine + " nadal pracuje…",
					StepsText:    "• Silnik pracuje\n",
				})
				chunkCancel()
			}
		}
	}()
	started := time.Now()
	res := engines.Run(ctx, engine, prompt, engines.Options{
		Model:          model,
		FallbackModel:  task.Payload.FallbackModel,
		Workdir:        task.Payload.Workdir,
		DefaultWorkdir: cfg.Workdir,
		System:         task.Payload.System,
		History:        history,
		Timeout:        taskTimeout,
		OpenRouterKey:  cfg.OpenRouterAPIKey,
	})
	close(done)
	elapsed := time.Since(started).Round(100 * time.Millisecond)

	req := hub.CompleteRequest{
		Status:     "done",
		ResultText: res.Output,
		ModelUsed:  valueOr(res.ModelUsed, model),
	}
	steps := res.Steps
	if steps != "" {
		steps += "\n"
	}
	steps += "• Czas: " + elapsed.String()
	if res.FallbackUsed {
		steps += "\n• Fallback model: " + res.ModelUsed
	}
	req.StepsText = steps
	if !res.OK {
		req.Status = "error"
		req.ErrorText = res.Error
		if res.PrimaryError != "" {
			req.ErrorText += "\nPrimary: " + res.PrimaryError
		}
		req.ResultText = res.Output
	}
	req.Usage = res.Usage
	completeTask(parent, client, task, req)
}

func completeTask(parent context.Context, client *hub.Client, task hub.Task, req hub.CompleteRequest) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	if err := client.Complete(ctx, task.ID, req); err != nil {
		logf("Could not complete task %s: %v", task.ID, err)
		return
	}
	logf("Task %s finished: %s", task.ID, req.Status)
}

func cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	path := fs.String("config", defaultConfigPath(), "config file path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Printf("matebot-runner %s (commit %s, built %s)\n", version, commit, buildDate)
	fmt.Printf("OS: %s/%s  host: %s  go: %s\n", runtime.GOOS, runtime.GOARCH, hostname(), runtime.Version())

	cfg, err := loadConfig(*path)
	_, statErr := os.Stat(*path)
	status := "not configured"
	if err == nil && statErr == nil {
		status = "ok"
	}
	fmt.Printf("Config: %s (%s)\n", *path, status)
	if cfg != nil {
		fmt.Printf("Hub: %s\nNode: %s\nWorkdir: %s\nToken: %s\n", cfg.HubURL, cfg.Name, valueOr(cfg.Workdir, "(current directory)"), maskToken(cfg.Token))
	}

	fmt.Println("Engines:")
	for _, info := range engines.Detect(openRouterKey(cfg)) {
		modelInfo := "no models"
		if len(info.Models) > 0 {
			shown := info.Models
			if len(shown) > 5 {
				shown = shown[:5]
			}
			modelInfo = strings.Join(shown, ", ")
			if len(info.Models) > len(shown) {
				modelInfo += "…"
			}
		}
		fmt.Printf("  %-11s %-10s %s\n", info.ID, availability(info.Available), modelInfo)
	}

	if err == nil && statErr == nil {
		client := hub.New(cfg.HubURL, cfg.Token, version)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		resp, pollErr := client.Poll(ctx, hub.PollRequest{
			Hostname: hostname(), OSInfo: osInfo(), Engines: engineReports(cfg.OpenRouterAPIKey), Telemetry: telemetryMap(version),
		})
		if pollErr != nil {
			fmt.Printf("Hub test: FAIL (%v)\n", pollErr)
		} else {
			fmt.Printf("Hub test: OK (node %s, queued %d)\n", resp.Node.Name, resp.Queued)
		}
	}

	if mgr, mgrErr := service.New(engines.ResolveBinary(), *path); mgrErr == nil {
		fmt.Printf("Service: %s\n", mgr.Status())
	}
	return nil
}

func cmdService(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: matebot-runner service install|uninstall|status")
	}
	fs := flag.NewFlagSet("service", flag.ContinueOnError)
	path := fs.String("config", defaultConfigPath(), "config file path")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	mgr, err := service.New(engines.ResolveBinary(), *path)
	if err != nil {
		return err
	}
	switch args[0] {
	case "install":
		if err := mgr.Install(); err != nil {
			return err
		}
		fmt.Println("Service installed and started.")
		return nil
	case "uninstall":
		if err := mgr.Uninstall(); err != nil {
			return err
		}
		fmt.Println("Service removed.")
		return nil
	case "status":
		fmt.Println(mgr.Status())
		return nil
	default:
		return fmt.Errorf("unknown service action %q", args[0])
	}
}

func loadConfig(path string) (*config.Config, error) {
	cfg, err := config.Load(path)
	if err != nil {
		if os.IsNotExist(err) {
			cfg = &config.Config{}
			cfg.ApplyEnv(os.Getenv)
			cfg.ApplyDefaults()
			return cfg, nil
		}
		return nil, err
	}
	return cfg, nil
}

func openRouterKey(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	return cfg.OpenRouterAPIKey
}

func engineReports(key string) []hub.EngineReport {
	list := engines.Detect(key)
	out := make([]hub.EngineReport, 0, len(list))
	for _, info := range list {
		out = append(out, hub.EngineReport{ID: info.ID, Available: info.Available, Models: info.Models})
	}
	return out
}

func telemetryMap(v string) map[string]any {
	s := telemetry.Snapshot(v)
	return map[string]any{
		"cpu_count":    s.CPUCount,
		"cpu_load":     s.CPULoad,
		"ram_used_mb":  s.RAMUsedMB,
		"ram_total_mb": s.RAMTotalMB,
		"disk_free_mb": s.DiskFreeMB,
		"uptime_sec":   s.UptimeSec,
		"os":           s.OS,
		"arch":         s.Arch,
		"hostname":     s.Hostname,
		"runner":       s.Runner,
	}
}

func hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "matebot-runner"
	}
	return h
}

func osInfo() string {
	return fmt.Sprintf("%s/%s (matebot-runner v%s)", runtime.GOOS, runtime.GOARCH, version)
}

func maskToken(token string) string {
	if len(token) <= 12 {
		return "mbnode_…"
	}
	return token[:12] + "…"
}

func availability(ok bool) string {
	if ok {
		return "available"
	}
	return "missing"
}

func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
