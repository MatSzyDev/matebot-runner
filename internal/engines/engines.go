// Package engines detects local CLI engines and executes tasks for MateBot.
package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Known engines in the same order as MateBot.
var Known = []string{"agy", "kilo", "opencode", "openrouter"}

// DefaultOpenRouterEndpoint can be overridden in tests.
var DefaultOpenRouterEndpoint = "https://openrouter.ai/api/v1/chat/completions"

// Info describes one engine for the heartbeat.
type Info struct {
	ID        string   `json:"id"`
	Available bool     `json:"available"`
	Models    []string `json:"models"`
}

// Message is one history entry.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Options controls one task execution.
type Options struct {
	Model             string
	FallbackModel     string
	Workdir           string
	DefaultWorkdir    string
	System            string
	History           []Message
	Timeout           time.Duration
	OpenRouterKey     string
	OpenRouterURL     string
	OpenRouterReferer string
}

// Result is the normalized outcome.
type Result struct {
	OK           bool
	Output       string
	Error        string
	Steps        string
	Usage        map[string]any
	ModelUsed    string
	FallbackUsed bool
	PrimaryError string
}

// Detect finds installed CLIs and models. OpenRouter is available when a key is set.
func Detect(openRouterKey string) []Info {
	var out []Info
	for _, name := range Known {
		if name == "openrouter" {
			models := []string{}
			if strings.TrimSpace(openRouterKey) != "" {
				models = []string{"openrouter/auto"}
			}
			out = append(out, Info{ID: name, Available: models != nil && len(models) > 0, Models: models})
			continue
		}
		path, err := exec.LookPath(name)
		available := err == nil && path != ""
		models := []string{}
		if available {
			models = listModels(name)
		}
		out = append(out, Info{ID: name, Available: available, Models: models})
	}
	return out
}

func listModels(engine string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, engine, "models")
	hideWindow(cmd)
	raw, err := cmd.Output()
	if err != nil {
		return []string{}
	}
	seen := map[string]bool{}
	var models []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.Contains(line, "Error") || strings.Contains(strings.ToLower(line), "sign in") {
			continue
		}
		if engine == "kilo" && !strings.Contains(line, "/") {
			continue
		}
		if !seen[line] {
			seen[line] = true
			models = append(models, line)
		}
		if len(models) >= 250 {
			break
		}
	}
	sort.Strings(models)
	return models
}

// BuildPrompt mirrors MateBot's PHP prompt composition.
func BuildPrompt(system string, history []Message, prompt string) string {
	var parts []string
	if strings.TrimSpace(system) != "" {
		parts = append(parts, strings.TrimSpace(system))
	}
	var lines []string
	start := 0
	if len(history) > 10 {
		start = len(history) - 10
	}
	for _, m := range history[start:] {
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		role := "Użytkownik"
		if m.Role == "assistant" {
			role = "Asystent"
		}
		lines = append(lines, role+": "+truncateRunes(content, 1500))
	}
	if len(lines) > 0 {
		parts = append(parts, "Kontekst wcześniejszej rozmowy:\n"+strings.Join(lines, "\n"))
	}
	parts = append(parts, "Nowe polecenie użytkownika:\n"+prompt)
	return strings.Join(parts, "\n\n")
}

// Run executes an engine with optional fallback model.
func Run(ctx context.Context, engine, prompt string, opt Options) Result {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return Result{Error: "Puste polecenie."}
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 180 * time.Second
	}
	opt.Workdir = safeWorkdir(opt.Workdir, opt.DefaultWorkdir)

	res := runOnce(ctx, engine, prompt, opt, opt.Model)
	res.ModelUsed = opt.Model
	if res.OK {
		return res
	}
	primaryError := res.Error
	if opt.FallbackModel != "" && opt.FallbackModel != opt.Model {
		second := runOnce(ctx, engine, prompt, opt, opt.FallbackModel)
		second.ModelUsed = opt.FallbackModel
		second.FallbackUsed = true
		second.PrimaryError = primaryError
		return second
	}
	return res
}

func runOnce(ctx context.Context, engine, prompt string, opt Options, model string) Result {
	switch engine {
	case "opencode":
		args := []string{"run"}
		if model != "" {
			args = append(args, "--model", model)
		}
		args = append(args, prompt)
		return runCLI(ctx, engine, args, opt.Workdir, nil)
	case "agy":
		timeoutSec := int(opt.Timeout.Seconds())
		if timeoutSec <= 0 {
			timeoutSec = 180
		}
		args := []string{"--print=" + prompt, "--output-format=text", "--print-timeout=" + strconv.Itoa(timeoutSec)}
		if model != "" {
			args = append(args, "--model", model)
		}
		if os.Getenv("AGY_SKIP_PERMISSIONS") == "1" {
			args = append(args, "--dangerously-skip-permissions")
		}
		return runCLI(ctx, engine, args, opt.Workdir, nil)
	case "kilo":
		if model == "" {
			model = "kilo/kilo-auto/free"
		}
		args := []string{"run", "--format", "json", "--model", model, "--auto", prompt}
		res := runCLI(ctx, engine, args, opt.Workdir, nil)
		return parseKilo(res)
	case "openrouter":
		return runOpenRouter(ctx, prompt, opt, model)
	default:
		return Result{Error: "Nieznany silnik: " + engine}
	}
}

func runCLI(ctx context.Context, engine string, args []string, workdir string, env []string) Result {
	path, err := exec.LookPath(engine)
	if err != nil {
		return Result{Error: fmt.Sprintf("CLI %s nie jest zainstalowane lub nie ma go w PATH.", engine)}
	}
	cmd := exec.CommandContext(ctx, path, args...)
	hideWindow(cmd)
	cmd.Dir = workdir
	baseEnv := os.Environ()
	baseEnv = append(baseEnv, "NO_COLOR=1", "TERM=dumb")
	if len(env) > 0 {
		baseEnv = append(baseEnv, env...)
	}
	cmd.Env = baseEnv
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	out := strings.TrimSpace(stdout.String())
	errText := strings.TrimSpace(stderr.String())
	if ctx.Err() == context.DeadlineExceeded {
		return Result{Output: out, Error: "Przekroczono limit czasu zadania."}
	}
	if err != nil {
		if errText == "" {
			errText = err.Error()
		}
		return Result{Output: out, Error: errText}
	}
	if out == "" {
		return Result{Output: out, Error: "Silnik nie zwrócił tekstu."}
	}
	return Result{OK: true, Output: out}
}

func parseKilo(res Result) Result {
	if !res.OK {
		return res
	}
	var texts, steps []string
	var errs []string
	usage := map[string]any{}
	hasUsage := false
	for _, line := range strings.Split(res.Output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] != '{' {
			continue
		}
		var event map[string]any
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		switch event["type"] {
		case "text":
			if part, ok := event["part"].(map[string]any); ok {
				if text, _ := part["text"].(string); strings.TrimSpace(text) != "" {
					texts = append(texts, strings.TrimSpace(text))
				}
			}
		case "tool_use":
			if part, ok := event["part"].(map[string]any); ok {
				name, _ := part["tool"].(string)
				if name == "" {
					name = "narzędzie"
				}
				steps = append(steps, "• "+name)
			}
		case "step_finish":
			if part, ok := event["part"].(map[string]any); ok {
				if tokens, ok := part["tokens"].(map[string]any); ok {
					for _, key := range []string{"input", "output"} {
						if v, ok := tokens[key].(float64); ok {
							usage[key] = int(v)
							hasUsage = true
						}
					}
					if cache, ok := tokens["cache"].(map[string]any); ok {
						if v, ok := cache["read"].(float64); ok {
							usage["cache_read"] = int(v)
						}
						if v, ok := cache["write"].(float64); ok {
							usage["cache_write"] = int(v)
						}
					}
				}
				if metrics, ok := part["metrics"].(map[string]any); ok {
					if v, ok := metrics["cost"].(float64); ok {
						usage["cost"] = v
					}
				}
			}
		case "error":
			if msg, ok := event["error"].(map[string]any); ok {
				if text, _ := msg["message"].(string); text != "" {
					errs = append(errs, text)
				}
			}
		}
	}
	text := strings.TrimSpace(strings.Join(texts, "\n\n"))
	if text == "" {
		if len(errs) > 0 {
			return Result{Output: res.Output, Error: strings.Join(errs, "\n")}
		}
		return Result{Output: res.Output, Error: "Model nie zwrócił tekstu. Spróbuj innego modelu, np. kilo/kilo-auto/free."}
	}
	stepText := ""
	if len(steps) > 0 {
		stepText = strings.Join(steps, "\n")
	}
	var usageOut map[string]any
	if hasUsage {
		usageOut = usage
	}
	return Result{OK: true, Output: text, Steps: stepText, Usage: usageOut}
}

func runOpenRouter(ctx context.Context, prompt string, opt Options, model string) Result {
	key := strings.TrimSpace(opt.OpenRouterKey)
	if key == "" {
		return Result{Error: "Brak OPENROUTER_API_KEY. Ustaw klucz w configu lub ENV."}
	}
	if model == "" {
		model = "openrouter/auto"
	}
	messages := []map[string]string{}
	if strings.TrimSpace(opt.System) != "" {
		messages = append(messages, map[string]string{"role": "system", "content": strings.TrimSpace(opt.System)})
	}
	start := 0
	if len(opt.History) > 10 {
		start = len(opt.History) - 10
	}
	for _, m := range opt.History[start:] {
		role := m.Role
		if role != "assistant" {
			role = "user"
		}
		if strings.TrimSpace(m.Content) != "" {
			messages = append(messages, map[string]string{"role": role, "content": m.Content})
		}
	}
	messages = append(messages, map[string]string{"role": "user", "content": prompt})
	body, _ := json.Marshal(map[string]any{"model": model, "messages": messages})
	endpoint := opt.OpenRouterURL
	if endpoint == "" {
		endpoint = DefaultOpenRouterEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Result{Error: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "matebot-runner")
	if opt.OpenRouterReferer != "" {
		req.Header.Set("HTTP-Referer", opt.OpenRouterReferer)
	}
	resp, err := (&http.Client{Timeout: opt.Timeout}).Do(req)
	if err != nil {
		return Result{Error: err.Error()}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{Error: fmt.Sprintf("OpenRouter HTTP %d: %s", resp.StatusCode, truncateRunes(string(raw), 300))}
	}
	var data struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage map[string]any `json:"usage"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return Result{Error: "Nieprawidłowa odpowiedź OpenRouter: " + err.Error()}
	}
	if len(data.Choices) == 0 || strings.TrimSpace(data.Choices[0].Message.Content) == "" {
		return Result{Error: "OpenRouter nie zwrócił treści."}
	}
	return Result{OK: true, Output: strings.TrimSpace(data.Choices[0].Message.Content), Usage: data.Usage}
}

func safeWorkdir(want, fallback string) string {
	clean := strings.TrimSpace(want)
	if clean != "" && !strings.Contains(clean, "..") && isDir(clean) {
		return clean
	}
	if fb := strings.TrimSpace(fallback); fb != "" && !strings.Contains(fb, "..") && isDir(fb) {
		return fb
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// InfoMap is a helper for doctor output.
func InfoMap(list []Info) map[string]Info {
	out := map[string]Info{}
	for _, info := range list {
		out[info.ID] = info
	}
	return out
}

// BinaryName returns the platform-specific runner file name.
func BinaryName() string {
	name := "matebot-runner"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// ResolveBinary returns the absolute path of the running binary.
func ResolveBinary() string {
	if exe, err := os.Executable(); err == nil {
		if abs, err := filepath.Abs(exe); err == nil {
			return abs
		}
		return exe
	}
	return BinaryName()
}

// ErrNotFound is returned when an engine is missing.
var ErrNotFound = errors.New("engine not found")
