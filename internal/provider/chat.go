package provider

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
)

func chatPayload(req Request) map[string]any {
	messages := make([]map[string]any, 0, len(req.Messages)+1)
	if req.Instructions != "" {
		messages = append(messages, map[string]any{"role": "system", "content": req.Instructions})
	}
	for _, msg := range req.Messages {
		item := map[string]any{"role": msg.Role, "content": msg.Content}
		if msg.Role == "tool" {
			item["tool_call_id"] = msg.CallID
		}
		if len(msg.Calls) > 0 {
			calls := make([]map[string]any, 0, len(msg.Calls))
			for _, c := range msg.Calls {
				calls = append(calls, map[string]any{
					"id": c.ID, "type": "function",
					"function": map[string]string{"name": c.Name, "arguments": c.Arguments},
				})
			}
			item["tool_calls"] = calls
		}
		messages = append(messages, item)
	}
	body := map[string]any{
		"model": req.Model, "stream": true, "messages": messages,
		"stream_options": map[string]bool{"include_usage": true},
	}
	if req.Effort != "" {
		body["reasoning_effort"] = req.Effort
	}
	if req.Bash {
		body["tools"] = []any{map[string]any{"type": "function", "function": bashTool()}}
	}
	return body
}

type chatPart struct {
	Content string
	Calls   []struct {
		ID       string
		Index    *int
		Function struct{ Name, Arguments string }
	} `json:"tool_calls"`
}

type chatDecoder struct {
	done      bool
	calls     map[int]Call
	usage     Usage
	reasoning int
}

func (d *chatDecoder) decode(data []byte, text *output) (bool, error) {
	var chunk struct {
		Error   *json.RawMessage
		Choices []struct {
			Index   int
			Message *chatPart
			Delta   chatPart
			Finish  string `json:"finish_reason"`
		}
		Usage *struct {
			Input         int `json:"prompt_tokens"`
			Output        int `json:"completion_tokens"`
			OutputDetails struct {
				Reasoning int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
			Cached  int `json:"prompt_cache_hit_tokens"`
			Details struct {
				Cached int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		}
	}
	if json.Unmarshal(data, &chunk) != nil {
		return false, errInvalid
	}
	if chunk.Error != nil {
		return false, errors.New("provider: Chat Completions API error")
	}
	if u := chunk.Usage; u != nil {
		cached := u.Details.Cached
		if cached == 0 {
			cached = u.Cached
		}
		d.reasoning = u.OutputDetails.Reasoning
		d.usage = Usage{Input: u.Input, Cached: cached, Output: u.Output}
	}
	for _, choice := range chunk.Choices {
		if choice.Index != 0 {
			continue
		}
		if d.done {
			return false, errInvalid
		}
		part := choice.Delta
		if choice.Message != nil {
			part = *choice.Message
		}
		text.appendText(part.Content)
		for index, c := range part.Calls {
			if d.calls == nil {
				d.calls = make(map[int]Call)
			}
			if c.Index != nil {
				index = *c.Index
			}
			call := d.calls[index]
			if c.ID != "" {
				call.ID = c.ID
			}
			if c.Function.Name != "" {
				call.Name = c.Function.Name
			}
			call.Arguments += c.Function.Arguments
			d.calls[index] = call
		}
		switch choice.Finish {
		case "stop", "tool_calls":
			d.done = true
		case "":
		default:
			return false, errInterrupted
		}
	}
	// The last usage-only chunk follows finish_reason.
	return false, nil
}

func (d *chatDecoder) result(text *output) (Response, error) {
	if !d.done {
		return Response{}, errInterrupted
	}
	msg := Message{Role: "assistant", Content: text.String()}
	for _, idx := range slices.Sorted(maps.Keys(d.calls)) {
		msg.Calls = append(msg.Calls, d.calls[idx])
	}
	if len(msg.Calls) == 0 {
		d.usage.OutputRate = text.rate(d.usage.Output, d.reasoning)
	}
	return Response{Message: msg, Usage: d.usage}, nil
}
