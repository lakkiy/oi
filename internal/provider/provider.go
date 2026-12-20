// Package provider translates oi turns to OpenAI-compatible HTTP APIs.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	// Local history metadata. Neither transport includes it in requests.
	ToolDuration time.Duration `json:"tool_duration_ns,omitempty"`
}

type Call struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type Usage struct {
	Input      int     `json:"input"`
	Cached     int     `json:"cached"`
	Output     int     `json:"output"`
	OutputRate float64 `json:"-"` // Tokens per second for this reply only.
}

type Request struct {
	Model, Effort, Instructions, SessionID string
	Messages                               []Message
	Bash, Summary                          bool
	Report                                 func(kind, text string)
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

// ErrUnknownModel identifies a rejected model without exposing gateway text.
var ErrUnknownModel = errors.New("unknown model")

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

// Generate requests a model turn. delta receives incremental text only. Tool
// calls are returned to the caller only after a successful, complete response.
func Generate(ctx context.Context, cfg Config, req Request, delta func(string)) (Response, error) {
	var path string
	var payload map[string]any
	var decoder streamDecoder
	switch cfg.Type {
	case "openai-responses":
		path = "/responses"
		payload = responsesPayload(req)
		d := &responsesDecoder{}
		if req.Summary {
			d.report = req.Report
		}
		decoder = d
	case "openai-chat":
		path = "/chat/completions"
		payload = chatPayload(req)
		decoder = &chatDecoder{}
	default:
		return Response{}, errors.New("provider: expected type openai-responses or openai-chat")
	}

	target, err := endpoint(cfg.BaseURL, path)
	if err != nil {
		return Response{}, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, errors.New("provider: cannot encode request")
	}
	resp, err := post(ctx, target, cfg.APIKey, body, req.Report)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()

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

// Error bodies may echo prompts or credentials. Only use them to recognize
// a model lookup failure, never as display text.
func unknownModel(body io.Reader) bool {
	data, err := io.ReadAll(io.LimitReader(body, 8192))
	if err != nil {
		return false
	}
	text := strings.ToLower(string(data))
	for _, marker := range []string{"unknown model", "unknown_model", "model_not_found", "model not found", "unknown provider for model"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

func endpoint(base, path string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return "", errors.New("provider: invalid base_url")
	}
	return u.JoinPath(path).String(), nil
}

// Retry only status codes received before the stream opens. A failed stream
// can already have shown text or described a tool invocation.
func post(ctx context.Context, endpoint, key string, body []byte, report func(string, string)) (*http.Response, error) {
	const retries = 2
	key = strings.TrimSpace(key)
	for attempt := 0; ; attempt++ {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, errors.New("provider: invalid request")
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "text/event-stream, application/json")
		// Proxy compression can collect small deltas until the gzip block fills.
		r.Header.Set("Accept-Encoding", "identity")
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		// Transport errors and HTTP bodies can contain credentials or URLs.
		resp, err := client.Do(r)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, errors.New("provider: request timed out")
			}
			return nil, errors.New("provider: request failed, check base_url and connectivity")
		}
		code := resp.StatusCode
		if code == http.StatusOK {
			return resp, nil
		}
		rejected := (code == http.StatusBadRequest || code == http.StatusNotFound) && unknownModel(resp.Body)
		resp.Body.Close()
		if rejected {
			return nil, fmt.Errorf("provider: HTTP %d %s: %w", code, http.StatusText(code), ErrUnknownModel)
		}
		switch code {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			if attempt == retries {
				return nil, fmt.Errorf("provider: HTTP %d %s after %d attempts. Check the gateway and upstream model availability",
					code, http.StatusText(code), attempt+1)
			}
		default:
			return nil, fmt.Errorf("provider: HTTP %d %s", code, http.StatusText(code))
		}
		delay := (500 * time.Millisecond) << attempt
		if report != nil {
			report("retry", fmt.Sprintf("HTTP %d · retry %d/%d in %s", code, attempt+1, retries, delay))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
}
