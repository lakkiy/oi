package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestGenerate(t *testing.T) {
	cases := []struct{ kind, path, sse string }{
		{"openai-responses", "/v1/responses", `
: keepalive

event: response.output_text.delta
data: {"type":"response.output_text.delta","delta":"Here"}

data: {"type":"response.output_text.delta","delta":"."}

data: {"type":"response.output_item.added","output_index":1,
data: "item":{"type":"function_call","call_id":"call1","name":"bash"}}

data: {"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"command\":"}

data: {"type":"response.function_call_arguments.delta","output_index":1,"delta":"\"pwd\"}"}

data: {"type":"response.completed","response":{"status":"completed",
data: "usage":{"input_tokens":12,"output_tokens":5,"input_tokens_details":{"cached_tokens":7}}}}

`},
		{"openai-chat", "/v1/chat/completions", `data: {"choices":[{"delta":{"role":"assistant","content":"Here"}}]}

data: {"choices":[{"delta":{"content":".","tool_calls":[{"index":0,"id":"call1",
data: "function":{"name":"bash","arguments":"{\"command\":"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"pwd\"}"}}]},"finish_reason":"tool_calls"}]}

data: {"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":5,"prompt_cache_hit_tokens":7}}

data: [DONE]

`},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			req := Request{
				Model: "model", Effort: "high", Instructions: "help", SessionID: "session", Bash: true,
				Messages: []Message{
					{Role: "user", Content: "pwd?"},
					{Role: "assistant", Calls: []Call{{ID: "prev", Name: "bash", Arguments: `{"command":"pwd"}`}}},
					{Role: "tool", CallID: "prev", Content: "/work"},
				},
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != tc.path {
					t.Error("incorrect request target")
				}
				if r.Header.Get("Authorization") != "" {
					t.Error("unexpected credentials")
				}
				var wire struct {
					Model        string
					Stream       bool
					Instructions string
					Reasoning    struct{ Effort string }
					Key          string `json:"prompt_cache_key"`
					Effort       string `json:"reasoning_effort"`
					Input        []struct {
						Type, Output string
						CallID       string `json:"call_id"`
					}
					Messages []struct {
						Role, Content string
						CallID        string `json:"tool_call_id"`
					}
					Tools []struct {
						Type, Name string
						Function   struct{ Name string }
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
					t.Error(err)
				}
				if wire.Model != req.Model || !wire.Stream || len(wire.Tools) != 1 || wire.Tools[0].Type != "function" {
					t.Error("missing request fields")
				} else if tc.kind == "openai-responses" {
					if wire.Instructions != req.Instructions || wire.Key != req.SessionID || wire.Reasoning.Effort != req.Effort ||
						len(wire.Input) != 3 || wire.Input[1].CallID != "prev" || wire.Input[2].CallID != "prev" ||
						wire.Input[2].Output != "/work" || wire.Tools[0].Name != "bash" {
						t.Error("wrong Responses payload")
					}
				} else {
					if wire.Effort != req.Effort || len(wire.Messages) != 4 || wire.Messages[0].Role != "system" ||
						wire.Messages[3].CallID != "prev" || wire.Messages[3].Content != "/work" || wire.Tools[0].Function.Name != "bash" {
						t.Error("wrong Chat Completions payload")
					}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, tc.sse)
			}))
			defer srv.Close()
			var deltas []string
			cfg := Config{Type: tc.kind, BaseURL: srv.URL + "/v1/"}
			got, err := Generate(t.Context(), cfg, req, func(s string) { deltas = append(deltas, s) })
			if err != nil {
				t.Fatal(err)
			}
			want := Response{Message: Message{Role: "assistant", Content: "Here.", Calls: []Call{
				{ID: "call1", Name: "bash", Arguments: `{"command":"pwd"}`},
			}}, Usage: Usage{Input: 12, Cached: 7, Output: 5}}
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(deltas, []string{"Here", "."}) {
				t.Fatalf("response = %#v, deltas = %q", got, deltas)
			}
		})
	}
}

func TestNonstreamingReplyAndPartialErrors(t *testing.T) {
	for _, tc := range []struct {
		kind, body string
		ok         bool
	}{
		{"openai-responses", `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"hello"}]}]}`, true},
		{"openai-chat", `{"choices":[{"message":{"content":"hello"},"finish_reason":"stop"}]}`, true},
		{"openai-responses", `data: {"type":"response.output_text.delta","delta":"hello"}`, false},
		{"openai-responses", `data: {"type":"response.failed","response":{"error":{"message":"private text"}}}`, false},
		{"openai-responses", `data: {"type":"response.incomplete"}`, false},
		{"openai-chat", `data: {"choices":[{"delta":{"content":"hello"},"finish_reason":"length"}]}`, false},
		{"openai-chat", `data: {"error":{"message":"private text"}}`, false},
		{"openai-chat", `data: {"choices":[{"delta":{"content":"hello"}}]}`, false},
		{"openai-chat", `data: [DONE]`, false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) }))
			defer srv.Close()
			result, err := Generate(t.Context(), Config{Type: tc.kind, BaseURL: srv.URL}, Request{}, nil)
			if tc.ok {
				if err != nil || result.Message.Content != "hello" {
					t.Fatalf("response=%#v, err=%v", result, err)
				}
			} else if err == nil || strings.Contains(err.Error(), "private text") || result.Message.Content != "" {
				t.Errorf("expected safe failure, got %#v, err=%v", result, err)
			}
		})
	}
}

func TestStopOnRedirectAndOmitResponseBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" {
			t.Error("redirect followed")
		}
		w.Header().Set("Location", "/other")
		w.WriteHeader(http.StatusTemporaryRedirect)
		fmt.Fprint(w, "private text")
	}))
	defer srv.Close()
	_, err := Generate(t.Context(), Config{Type: "openai-responses", BaseURL: srv.URL}, Request{}, nil)
	if err == nil || !strings.Contains(err.Error(), "307") || strings.Contains(err.Error(), "private text") {
		t.Fatal(err)
	}
}

func TestCanceledStream(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	_, err := Generate(ctx, Config{Type: "openai-responses", BaseURL: srv.URL}, Request{}, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
