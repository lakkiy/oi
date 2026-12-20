package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/lakkiy/oi/internal/provider"
)

const help = `oi — An AI agent for myself, written in Go.

  oi                                  Start an interactive conversation
  oi [options] question...            Ask in this terminal's conversation
  oi -p "question"                    Print the final reply and exit
  git diff | oi "review this"         Include standard input
  oi login [provider]                 Connect a provider in the TUI
  oi models                           Discover available models
  oi sessions                         List conversations in this workspace
  oi telegram                         Start the private Telegram bot

  -c, --continue                      Resume the latest workspace session
  -r, --resume [ID]                   Pick a session or resume a unique ID prefix
      --here                          Use this tab's bound session
  -n, --new                           Start a fresh session and bind it here
      --once                          Use a temporary session without a binding
  -m, --model provider/model[:effort] Select a model for the session
      --no-bash                       Disable local commands for this run
      --usage                         Write per-run token counts to stderr
  -v, --version                       Show version
  -h, --help                          Show help

Use -- before a question that starts with a dash or matches a command.
Bash runs with your privileges. Use trusted projects or disable it with --no-bash.
`

type options struct {
	action, model, prompt, resume, mode string
	print, noBash, usage                bool
}

func parse(args []string) (options, error) {
	var o options
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "-v", "--version", "version":
			o.action = "version"
		case "-h", "--help", "help":
			o.action = "help"
		case "login":
			o.action = "login"
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				o.prompt = args[i]
			}
		case "models", "sessions", "telegram":
			o.action = arg
		case "--no-bash":
			o.noBash = true
		case "--usage":
			o.usage = true
		case "-p", "--print", "-m", "--model":
			i++
			if i == len(args) || strings.TrimSpace(args[i]) == "" {
				return o, fmt.Errorf("%s needs a value", arg)
			}
			if arg == "-m" || arg == "--model" {
				o.model = args[i]
				if _, err := provider.ParseModel(o.model); err != nil {
					return o, err
				}
			} else {
				if o.print {
					return o, errors.New("only one prompt is allowed")
				}
				o.print = true
				o.prompt = args[i]
			}
		case "-c", "--continue", "-n", "--new", "--once", "--here", "-r", "--resume":
			if o.mode != "" {
				return o, errors.New("choose one of -c, -n, -r, --here or --once")
			}
			switch arg {
			case "-r", "--resume":
				o.mode = "resume"
				if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
					i++
					o.resume = args[i]
				}
			case "-n", "--new":
				o.mode = "new"
			case "-c", "--continue":
				o.mode = "continue"
			default:
				o.mode = arg[2:]
			}
		default:
			if arg == "--" {
				i++
			} else if strings.HasPrefix(arg, "-") {
				return o, fmt.Errorf("unknown option %s", arg)
			}
			if o.print || i >= len(args) || o.action != "" {
				return o, errors.New("unexpected positional argument")
			}
			o.print = true
			o.prompt = strings.Join(args[i:], " ")
			if strings.TrimSpace(o.prompt) == "" {
				return o, errors.New("empty prompt")
			}
			i = len(args)
		}
	}
	if o.action != "" && (o.print || o.mode != "") {
		return o, errors.New("a command cannot take a conversation or prompt")
	}
	return o, nil
}
