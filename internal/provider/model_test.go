package provider

import "testing"

func TestParseModel(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  ModelSpec
	}{
		{"openai/gpt-6.3-astra:high", ModelSpec{"openai", "gpt-6.3-astra", "high"}},
		{"router/team/model:free", ModelSpec{"router", "team/model:free", "high"}},
		{"local/qwen3:8b", ModelSpec{"local", "qwen3:8b", "high"}},
		{"router/team/model:free:low", ModelSpec{"router", "team/model:free", "low"}},
		{"chat/model", ModelSpec{"chat", "model", "high"}},
		{"chat/model:default", ModelSpec{"chat", "model", ""}},
		{"chat/model:none", ModelSpec{"chat", "model", "none"}},
	} {
		got, err := ParseModel(tc.input)
		if err != nil || got != tc.want {
			t.Errorf("ParseModel(%q) = %+v, %v, want %+v", tc.input, got, err, tc.want)
		}
		if saved, err := ParseModel(got.String()); err != nil || saved != tc.want {
			t.Errorf("resuming %q = %+v, %v, want %+v", got.String(), saved, err, tc.want)
		}
	}
}

func TestRejectInvalidModel(t *testing.T) {
	for _, input := range []string{"", "gpt", "/gpt", "openai/", "openai//gpt", "a/b/", "a/:high", "a/b:", "a/b::high", "a:b/c", "x/a b"} {
		if got, err := ParseModel(input); err == nil {
			t.Errorf("ParseModel(%q) unexpectedly returned %+v", input, got)
		}
	}
}
