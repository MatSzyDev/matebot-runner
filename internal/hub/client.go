// Package hub is a small REST client for the MateBot runner queue.
package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrUnauthorized is returned for HTTP 401 (revoked or invalid node token).
var ErrUnauthorized = errors.New("runner token rejected (401)")

// HistoryMessage is one prior chat message.
type HistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// TaskPayload is the decoded payload_json of a queued task.
type TaskPayload struct {
	Message        string           `json:"message"`
	Prompt         string           `json:"prompt"`
	System         string           `json:"system"`
	History        []HistoryMessage `json:"history"`
	Workdir        string           `json:"workdir"`
	FallbackModel  string           `json:"fallback_model"`
	ConversationID string           `json:"conversation_title"`
}

// Task is one claimed job.
type Task struct {
	ID      string      `json:"id"`
	Type    string      `json:"type"`
	Engine  string      `json:"engine"`
	Model   string      `json:"model"`
	Payload TaskPayload `json:"payload"`
}

// EngineReport is sent in the heartbeat.
type EngineReport struct {
	ID        string   `json:"id"`
	Available bool     `json:"available"`
	Models    []string `json:"models"`
}

// PollRequest is the heartbeat body.
type PollRequest struct {
	Hostname  string         `json:"hostname"`
	OSInfo    string         `json:"os_info"`
	Engines   []EngineReport `json:"engines"`
	Telemetry map[string]any `json:"telemetry"`
}

// PollResponse is the server response.
type PollResponse struct {
	OK         bool   `json:"ok"`
	Task       *Task  `json:"task"`
	NextPollMS int    `json:"next_poll_ms"`
	Queued     int    `json:"queued"`
	Error      string `json:"error"`
	Node       struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"node"`
}

// ChunkRequest reports progress for a running task.
type ChunkRequest struct {
	ProgressText string `json:"progress_text"`
	StepsText    string `json:"steps_text"`
}

// CompleteRequest finishes a task.
type CompleteRequest struct {
	Status     string         `json:"status"`
	ResultText string         `json:"result_text"`
	StepsText  string         `json:"steps_text"`
	Usage      map[string]any `json:"usage"`
	ErrorText  string         `json:"error_text"`
	ModelUsed  string         `json:"model_used"`
}

// Client talks to one MateBot hub.
type Client struct {
	BaseURL string
	Token   string
	Version string
	HTTP    *http.Client
}

// New creates a client with sane timeouts.
func New(baseURL, token, version string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		Version: version,
		HTTP:    &http.Client{Timeout: 45 * time.Second},
	}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("User-Agent", "matebot-runner/"+c.Version)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("hub HTTP %d: %s", resp.StatusCode, msg)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("invalid hub JSON: %w", err)
	}
	return nil
}

// Poll sends telemetry and returns an optional task.
func (c *Client) Poll(ctx context.Context, in PollRequest) (*PollResponse, error) {
	var out PollResponse
	if err := c.do(ctx, http.MethodPost, "/api/runner/poll", in, &out); err != nil {
		return nil, err
	}
	if !out.OK {
		if out.Error != "" {
			return nil, errors.New(out.Error)
		}
		return nil, errors.New("hub returned ok=false")
	}
	return &out, nil
}

// Chunk reports progress and renews the lease.
func (c *Client) Chunk(ctx context.Context, taskID string, in ChunkRequest) error {
	var out struct {
		OK bool `json:"ok"`
	}
	return c.do(ctx, http.MethodPost, "/api/runner/tasks/"+taskID+"/chunk", in, &out)
}

// Complete stores the final result.
func (c *Client) Complete(ctx context.Context, taskID string, in CompleteRequest) error {
	var out struct {
		OK bool `json:"ok"`
	}
	return c.do(ctx, http.MethodPost, "/api/runner/tasks/"+taskID+"/complete", in, &out)
}
