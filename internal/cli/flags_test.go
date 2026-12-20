package cli

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		args string
		want options
	}{
		{"", options{}},
		{"帮我看看 这个项目", options{print: true, prompt: "帮我看看 这个项目"}},
		{"fix --all tests", options{print: true, prompt: "fix --all tests"}},
		{"-- sessions", options{print: true, prompt: "sessions"}},
		{"-- -x", options{print: true, prompt: "-x"}},
		{"-c", options{mode: "continue"}},
		{"-r", options{mode: "resume"}},
		{"--resume a123 -p review", options{print: true, prompt: "review", mode: "resume", resume: "a123"}},
		{"-m host/model:high -p check --no-bash --usage", options{
			print: true, model: "host/model:high", prompt: "check", noBash: true, usage: true,
		}},
		{"--once --model host/org/model:free review", options{
			print: true, model: "host/org/model:free", mode: "once", prompt: "review",
		}},
		{"--new --print hi", options{mode: "new", print: true, prompt: "hi"}},
		{"--here review", options{mode: "here", print: true, prompt: "review"}},
		{"login", options{action: "login"}},
		{"login custom", options{action: "login", prompt: "custom"}},
		{"models", options{action: "models"}},
		{"telegram --no-bash", options{action: "telegram", noBash: true}},
	} {
		got, err := parse(strings.Fields(tc.args))
		if err != nil || got != tc.want {
			t.Errorf("%q: got %#v, %v, want %#v", tc.args, got, err, tc.want)
		}
	}
}

func TestRejectInvalidFlags(t *testing.T) {
	for _, args := range []string{"--", "-bad", "-c -r", "--new --once", "--here -n", "-m", "-m bad", "-p",
		"--print hello -p again", "-p one two", "sessions -c", "telegram --print hi"} {
		if _, err := parse(strings.Fields(args)); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}
