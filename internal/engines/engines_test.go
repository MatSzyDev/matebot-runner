package engines

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func requireShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts not available on Windows")
	}
}

func writeScript(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func withPath(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("PATH", dir)
}

func TestBuildPrompt(t *testing.T) {
	got := BuildPrompt("SYSTEM", []Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}}, "now")
	for _, want := range []string{"SYSTEM", "Użytkownik: hi", "Asystent: hello", "Nowe polecenie użytkownika:\nnow"} {
		if !strings.Contains(got, want) {
			t.Fatalf("prompt missing %q:\n%s", want, got)
		}
	}
}

func TestDetectAndRunOpenCode(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	writeScript(t, dir, "opencode", `if [ "$1" = "models" ]; then echo "openai/gpt-test"; echo "Error: nope"; else echo "RUN:$*"; fi`)
	withPath(t, dir)

	infos := InfoMap(Detect(""))
	oc := infos["opencode"]
	if !oc.Available || len(oc.Models) != 1 || oc.Models[0] != "openai/gpt-test" {
		t.Fatalf("detection failed: %+v", oc)
	}
	if infos["openrouter"].Available {
		t.Fatal("openrouter should be unavailable without a key")
	}
	if !InfoMap(Detect("sk-or-x"))["openrouter"].Available {
		t.Fatal("openrouter should be available with a key")
	}

	res := Run(context.Background(), "opencode", "hello", Options{Model: "m1", Timeout: 5 * time.Second})
	if !res.OK || !strings.Contains(res.Output, "RUN:run --model m1 hello") || res.ModelUsed != "m1" {
		t.Fatalf("unexpected run result: %+v", res)
	}
}

func TestFallbackModel(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	writeScript(t, dir, "opencode", `case "$*" in *bad*) echo "primary exploded" >&2; exit 1;; esac; echo "OK:$*"`)
	withPath(t, dir)
	res := Run(context.Background(), "opencode", "hello", Options{Model: "bad", FallbackModel: "good", Timeout: 5 * time.Second})
	if !res.OK || !res.FallbackUsed || res.ModelUsed != "good" || !strings.Contains(res.Output, "OK:") {
		t.Fatalf("fallback failed: %+v", res)
	}
	if res.PrimaryError == "" {
		t.Fatal("expected primary error to be recorded")
	}
}

func TestKiloJSONParsing(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	writeScript(t, dir, "kilo", `printf '%s\n' '{"type":"text","part":{"text":"Witaj"}}' '{"type":"step_finish","part":{"tokens":{"input":3,"output":4},"metrics":{"cost":0.01}}}'`)
	withPath(t, dir)
	res := Run(context.Background(), "kilo", "hello", Options{Timeout: 5 * time.Second})
	if !res.OK || res.Output != "Witaj" {
		t.Fatalf("kilo output failed: %+v", res)
	}
	if res.Usage == nil || res.Usage["input"] != 3 || res.Usage["output"] != 4 {
		t.Fatalf("kilo usage failed: %+v", res.Usage)
	}
}

func TestOpenRouter(t *testing.T) {
	var auth, model string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		model = string(raw)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":" z OpenRouter "}}],"usage":{"total_tokens":7}}`))
	}))
	defer srv.Close()

	res := Run(context.Background(), "openrouter", "hello", Options{
		Model: "openrouter/auto", OpenRouterKey: "sk-or-test", OpenRouterURL: srv.URL, Timeout: 5 * time.Second,
	})
	if !res.OK || res.Output != "z OpenRouter" {
		t.Fatalf("openrouter failed: %+v", res)
	}
	if auth != "Bearer sk-or-test" || !strings.Contains(model, "openrouter/auto") {
		t.Fatalf("unexpected request auth=%q body=%s", auth, model)
	}
	if res.Usage["total_tokens"] != float64(7) {
		t.Fatalf("usage missing: %+v", res.Usage)
	}
}

func TestUnknownEngineAndEmptyPrompt(t *testing.T) {
	if res := Run(context.Background(), "nope", "hello", Options{}); res.OK || !strings.Contains(res.Error, "Nieznany") {
		t.Fatalf("unknown engine: %+v", res)
	}
	if res := Run(context.Background(), "opencode", "   ", Options{}); res.OK || res.Error == "" {
		t.Fatalf("empty prompt: %+v", res)
	}
}
