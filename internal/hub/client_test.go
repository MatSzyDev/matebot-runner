package hub

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPollChunkComplete(t *testing.T) {
	var chunkBody, completeBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer mbnode_test" {
			t.Errorf("authorization header = %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "matebot-runner/9.9.9" {
			t.Errorf("user-agent = %q", got)
		}
		switch r.URL.Path {
		case "/api/runner/poll":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"ok":true,"node":{"id":"n1","name":"node"},"task":{"id":"t1","type":"chat","engine":"opencode","model":"m","payload":{"message":"hej","history":[{"role":"user","content":"hi"}],"fallback_model":"f"}},"next_poll_ms":1500,"queued":1}`)
		case "/api/runner/tasks/t1/chunk":
			raw, _ := io.ReadAll(r.Body)
			chunkBody = string(raw)
			io.WriteString(w, `{"ok":true}`)
		case "/api/runner/tasks/t1/complete":
			raw, _ := io.ReadAll(r.Body)
			completeBody = string(raw)
			io.WriteString(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := New(srv.URL, "mbnode_test", "9.9.9")
	resp, err := client.Poll(context.Background(), PollRequest{Hostname: "h", Engines: []EngineReport{{ID: "opencode", Available: true}}})
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if resp.Task == nil || resp.Task.ID != "t1" || resp.Task.Payload.Message != "hej" || resp.Task.Payload.FallbackModel != "f" {
		t.Fatalf("unexpected task: %+v", resp.Task)
	}
	if resp.NextPollMS != 1500 || resp.Queued != 1 {
		t.Fatalf("unexpected poll metadata: %+v", resp)
	}
	if err := client.Chunk(context.Background(), "t1", ChunkRequest{ProgressText: "start"}); err != nil {
		t.Fatalf("chunk: %v", err)
	}
	if !strings.Contains(chunkBody, `"progress_text":"start"`) {
		t.Fatalf("chunk body: %s", chunkBody)
	}
	usage := map[string]any{"input": 1, "output": 2}
	if err := client.Complete(context.Background(), "t1", CompleteRequest{Status: "done", ResultText: "ok", ModelUsed: "m", Usage: usage}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if !strings.Contains(completeBody, `"status":"done"`) || !strings.Contains(completeBody, `"model_used":"m"`) {
		t.Fatalf("complete body: %s", completeBody)
	}
}

func TestUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"ok":false,"error":"invalid_node_token"}`)
	}))
	defer srv.Close()

	client := New(srv.URL, "mbnode_bad", "1")
	_, err := client.Poll(context.Background(), PollRequest{})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
}

func TestPollError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ok":false,"error":"boom"}`)
	}))
	defer srv.Close()
	client := New(srv.URL, "mbnode_x", "1")
	_, err := client.Poll(context.Background(), PollRequest{})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected hub error, got %v", err)
	}
}
