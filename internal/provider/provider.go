// Package provider translates oi turns to OpenAI-compatible HTTP APIs.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	Type    string `json:"type"`
	BaseURL string `json:"base_url"`
	APIKey  string `json:"-"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	CallID  string `json:"call_id,omitempty"`
	Calls   []Call `json:"calls,omitempty"`
}

type Call struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type Usage struct {
	Input  int `json:"input"`
	Cached int `json:"cached"`
	Output int `json:"output"`
}

type Request struct {
	Model, Effort, Instructions, SessionID string
	Messages                               []Message
	Bash                                   bool
}

type Response struct {
	Message Message
	Usage   Usage
}

var client = &http.Client{
	// A redirect could forward both the bearer token and the full transcript.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Timeout:       15 * time.Minute,
}

var errInvalid = errors.New("provider: malformed response")
var errInterrupted = errors.New("provider: incomplete response")

func bashTool() map[string]any {
	return map[string]any{
		"name":        "bash",
		"description": "Run a shell command in the working directory. Returns combined stdout and stderr with exit status.",
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command":   map[string]string{"type": "string"},
				"timeout_s": map[string]string{"type": "integer", "description": "Optional timeout in seconds"},
			},
			"required":             []string{"command"},
			"additionalProperties": false,
		},
	}
}

// Generate calls the provider once. delta receives incremental text only. Tool
// calls are returned to the caller only after a successful, complete response.
func Generate(ctx context.Context, cfg Config, req Request, delta func(string)) (Response, error) {
	var path string
	var payload map[string]any
	var decoder streamDecoder
	switch cfg.Type {
	case "openai-responses":
		path = "/responses"
		payload = responsesPayload(req)
		decoder = &responsesDecoder{}
	case "openai-chat":
		path = "/chat/completions"
		payload = chatPayload(req)
		decoder = &chatDecoder{}
	default:
		return Response{}, errors.New("provider: expected type openai-responses or openai-chat")
	}

	u, err := url.Parse(cfg.BaseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return Response{}, errors.New("provider: invalid base_url")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, errors.New("provider: cannot encode request")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, u.JoinPath(path).String(), bytes.NewReader(body))
	if err != nil {
		return Response{}, errors.New("provider: invalid request")
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/event-stream, application/json")
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}

	// Proxy errors and HTTP error bodies can contain request headers or URLs.
	resp, err := client.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return Response{}, errors.New("provider: request timed out")
		}
		return Response{}, errors.New("provider: request failed, check base_url and connectivity")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("provider: HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	text := &output{delta: delta}
	result, err := readResponse(resp.Body, decoder, text)
	if ctx.Err() != nil {
		return Response{}, ctx.Err()
	}
	if err != nil {
		return Response{}, err
	}
	msg := result.Message
	if msg.Content == "" && len(msg.Calls) == 0 {
		return Response{}, errors.New("provider: empty response")
	}
	seen := make(map[string]bool)
	for _, c := range msg.Calls {
		if c.ID == "" || c.Name == "" || seen[c.ID] {
			return Response{}, errInvalid
		}
		seen[c.ID] = true
	}
	return result, nil
}
