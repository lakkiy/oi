package provider

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
)

func responsesPayload(req Request) map[string]any {
	input := make([]map[string]string, 0, len(req.Messages))
	for _, msg := range req.Messages {
		if msg.Role == "tool" {
			input = append(input, map[string]string{
				"type": "function_call_output", "call_id": msg.CallID, "output": msg.Content,
			})
			continue
		}
		if msg.Content != "" || len(msg.Calls) == 0 {
			input = append(input, map[string]string{"role": msg.Role, "content": msg.Content})
		}
		for _, call := range msg.Calls {
			input = append(input, map[string]string{
				"type": "function_call", "name": call.Name, "call_id": call.ID, "arguments": call.Arguments,
			})
		}
	}
	body := map[string]any{
		"model": req.Model, "instructions": req.Instructions, "input": input,
		"stream": true, "store": false,
	}
	if req.SessionID != "" {
		body["prompt_cache_key"] = req.SessionID
	}
	if req.Effort != "" {
		body["reasoning"] = map[string]string{"effort": req.Effort}
	}
	if req.Bash {
		tool := bashTool()
		tool["type"] = "function"
		// An optional timeout is incompatible with the strict default schema.
		tool["strict"] = false
		body["tools"] = []any{tool}
	}
	return body
}

type outputItem struct {
	Type, Name, Arguments string
	CallID                string `json:"call_id"`
	Content               []struct{ Type, Text, Refusal string }
}

type responseBody struct {
	Status string
	Output []outputItem
	Error  *json.RawMessage
	Usage  struct {
		Input   int `json:"input_tokens"`
		Output  int `json:"output_tokens"`
		Details struct {
			Cached int `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	}
}

type responsesDecoder struct {
	completed *responseBody
	items     map[int]outputItem
}

func (d *responsesDecoder) decode(data []byte, text *output) (bool, error) {
	var event struct {
		Type, Delta, Arguments string
		Index                  int `json:"output_index"`
		Item                   outputItem
		Response               *responseBody
		responseBody
	}
	if json.Unmarshal(data, &event) != nil {
		return false, errInvalid
	}
	if event.Error != nil {
		return false, errors.New("provider: Responses API error")
	}
	if d.items == nil {
		d.items = make(map[int]outputItem)
	}
	switch event.Type {
	case "error", "response.failed":
		return false, errors.New("provider: Responses API error")
	case "response.incomplete":
		return false, errInterrupted
	case "response.output_text.delta", "response.refusal.delta":
		text.appendText(event.Delta)
	case "response.output_item.added", "response.output_item.done":
		d.items[event.Index] = event.Item
	case "response.function_call_arguments.delta", "response.function_call_arguments.done":
		item := d.items[event.Index]
		if event.Type == "response.function_call_arguments.delta" {
			item.Arguments += event.Delta
		} else {
			item.Arguments = event.Arguments
		}
		d.items[event.Index] = item
	case "response.completed":
		if event.Response == nil {
			return false, errInvalid
		}
		d.completed = event.Response
	case "":
		if event.Output == nil {
			return false, errInvalid
		}
		d.completed = &event.responseBody
	}
	return d.completed != nil, nil
}

func (d *responsesDecoder) result(text *output) (Response, error) {
	body := d.completed
	if body == nil || body.Error != nil || (body.Status != "" && body.Status != "completed") {
		return Response{}, errInterrupted
	}
	items := body.Output
	// Some gateways omit the output array in the final event.
	if len(items) == 0 {
		for _, i := range slices.Sorted(maps.Keys(d.items)) {
			items = append(items, d.items[i])
		}
	}
	msg := Message{Role: "assistant"}
	streamed := text.Len() > 0
	for _, item := range items {
		switch item.Type {
		case "function_call":
			msg.Calls = append(msg.Calls, Call{ID: item.CallID, Name: item.Name, Arguments: item.Arguments})
		case "message":
			if streamed {
				continue
			}
			for _, part := range item.Content {
				switch part.Type {
				case "output_text":
					text.appendText(part.Text)
				case "refusal":
					text.appendText(part.Refusal)
				}
			}
		}
	}
	msg.Content = text.String()
	u := body.Usage
	return Response{Message: msg, Usage: Usage{Input: u.Input, Cached: u.Details.Cached, Output: u.Output}}, nil
}
