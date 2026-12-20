package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// The server will not finish until the client has painted the first delta.
// A test that only inspects deltas after Generate returns misses buffering.
func TestDeltaBeforeCompletion(t *testing.T) {
	for _, tc := range []struct{ kind, first, last string }{
		{"openai-responses", `{"type":"response.output_text.delta","delta":"早"}`,
			`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"早"}]}]}}`},
		{"openai-chat", `{"choices":[{"delta":{"content":"早"}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"stop"}]}`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			received := make(chan struct{}, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Accept-Encoding") != "identity" {
					t.Error("stream may be buffered by compression")
				}
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\n\n", tc.first)
				w.(http.Flusher).Flush()
				select {
				case <-received:
				case <-time.After(5 * time.Second):
					t.Error("no incremental response before completion")
				}
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", tc.last)
			}))
			defer srv.Close()
			var got string
			reply, err := Generate(t.Context(), Config{Type: tc.kind, BaseURL: srv.URL}, Request{}, func(s string) {
				got += s
				select {
				case received <- struct{}{}:
				default:
				}
			})
			if err != nil || got != "早" || reply.Message.Content != "早" {
				t.Fatal("lost or duplicated streamed text", err)
			}
		})
	}
}

func TestPublicSummary(t *testing.T) {
	const sse = `data: {"type":"response.reasoning_text.delta","delta":"not for display"}

data: {"type":"response.reasoning_summary_text.delta","output_index":0,"summary_index":0,"delta":"Read"}

data: {"type":"response.reasoning_summary_text.delta","output_index":0,"summary_index":0,"delta":" files"}

data: {"type":"response.reasoning_summary_text.done","output_index":0,"summary_index":0,"text":"Read files"}

data: {"type":"response.reasoning_summary_part.done","output_index":0,"summary_index":0,"part":{"type":"summary_text","text":"Read files"}}

data: {"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","summary":[{"type":"summary_text","text":"Read files"}]}}

data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"Read files"},{"type":"summary_text","text":"Check tests"}]},{"type":"message","content":[{"type":"output_text","text":"All done."}]}]}}

`
	for _, enabled := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Reasoning struct{ Summary, Effort string }
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Reasoning.Effort != "high" || (req.Reasoning.Summary == "auto") != enabled {
				t.Error("summary setting not honored")
			}
			io.WriteString(w, sse)
		}))
		var report, reply string
		req := Request{Summary: enabled, Effort: "high", Report: func(kind, text string) {
			if kind != "summary" {
				t.Errorf("unexpected event %q", kind)
			}
			report += text
		}}
		got, err := Generate(t.Context(), Config{Type: "openai-responses", BaseURL: srv.URL}, req, func(s string) { reply += s })
		srv.Close()
		want := ""
		if enabled {
			want = "Read files\nCheck tests"
		}
		if err != nil || report != want || got.Message.Content != "All done." || reply != "All done." {
			t.Errorf("bad summary or final text, enabled=%v, err=%v", enabled, err)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGatewayRetry(t *testing.T) {
	for _, tc := range []struct {
		name     string
		statuses []int
		stream   string
		cancel   bool
		wantErr  string
	}{
		{"recovers", []int{502, 503, 200}, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"done"}]}]}`, false, ""},
		{"limit", []int{504, 502, 502}, "", false, "HTTP 502 Bad Gateway after 3 attempts"},
		{"cancellation", []int{502}, "", true, "context canceled"},
		{"auth", []int{401}, "", false, "401"},
		{"interruption", []int{200}, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n", false, "incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				prev := client
				defer func() { client = prev }()
				var calls atomic.Int32
				var first string
				// Keep time virtual and intercept the request before any socket is opened.
				client = &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
					n := int(calls.Add(1)) - 1
					if n >= len(tc.statuses) {
						return nil, errors.New("extra request")
					}
					data, _ := io.ReadAll(r.Body)
					r.Body.Close()
					if n == 0 {
						first = string(data)
					} else if first != string(data) {
						t.Error("payload changed on retry")
					}
					status := tc.statuses[n]
					body := "private error details"
					if status == 200 {
						body = tc.stream
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				retries := 0
				req := Request{Report: func(kind, text string) {
					if kind != "retry" || strings.Contains(text, "private") {
						t.Error("invalid retry report")
					}
					retries++
					if tc.cancel {
						cancel()
					}
				}}
				start := time.Now()
				result, err := Generate(ctx, Config{Type: "openai-responses", BaseURL: "https://example.invalid/v1"}, req, nil)
				if int(calls.Load()) != len(tc.statuses) {
					t.Fatalf("wrong attempt count %d", calls.Load())
				}
				wantRetries := len(tc.statuses) - 1
				if tc.cancel {
					wantRetries = 1
					if !errors.Is(err, context.Canceled) || time.Since(start) != 0 {
						t.Error("cancel did not interrupt retry")
					}
				}
				if retries != wantRetries {
					t.Fatalf("want %d reports, got %d", wantRetries, retries)
				}
				if tc.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "private") {
						t.Fatalf("unexpected failure %v", err)
					}
				} else if err != nil || result.Message.Content != "done" || time.Since(start) < time.Second {
					t.Fatal("retry failed", err)
				}
			})
		})
	}
}

func TestUnknownModelError(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
		want bool
	}{
		{400, `{"error":{"message":"Unknown model: example","type":"invalid_request_error"}}`, true},
		{404, `{"error":{"code":"model_not_found"}}`, true},
		{400, `{"error":{"message":"unsupported reasoning effort"}}`, false},
		{400, strings.Repeat("x", 8192) + "unknown model", false},
		{401, "unknown model", false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.code)
			io.WriteString(w, "private "+tc.body)
		}))
		_, err := Generate(t.Context(), Config{Type: "openai-responses", BaseURL: srv.URL}, Request{}, nil)
		srv.Close()
		if err == nil || errors.Is(err, ErrUnknownModel) != tc.want || strings.Contains(err.Error(), "private") ||
			!strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", tc.code)) {
			t.Errorf("status %d, want unknown model %t, got %v", tc.code, tc.want, err)
		}
	}
}

func TestStreamOutputRate(t *testing.T) {
	for _, tc := range []struct {
		name, first, last string
		decoder           streamDecoder
	}{
		{"responses", `{"type":"response.output_text.delta","delta":"one"}`, `{"type":"response.output_text.delta","delta":"two"}

data: {"type":"response.completed","response":{"status":"completed","usage":{"output_tokens":120,"output_tokens_details":{"reasoning_tokens":20}}}}`, &responsesDecoder{}},
		{"chat", `{"choices":[{"delta":{"content":"one"}}]}`, `{"choices":[{"delta":{"content":"two"},"finish_reason":"stop"}],"usage":{"completion_tokens":120,"completion_tokens_details":{"reasoning_tokens":20}}}`, &chatDecoder{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, w := io.Pipe()
				defer r.Close()
				go func() {
					defer w.Close()
					time.Sleep(3 * time.Second)
					fmt.Fprintf(w, "data: %s\n\n", tc.first)
					time.Sleep(500 * time.Millisecond)
					fmt.Fprintf(w, "data: %s\n\n", tc.last)
					if tc.name == "chat" {
						time.Sleep(time.Second)
						io.WriteString(w, "data: [DONE]\n\n")
					}
				}()
				resp, err := readResponse(r, tc.decoder, &output{})
				if err != nil || resp.Usage.OutputRate != 200 || resp.Usage.Output != 120 {
					t.Fatal(resp.Usage, err)
				}
			})
		})
	}
}
