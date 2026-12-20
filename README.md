# oi

An AI agent for myself, written in Go.

Ask a question from the shell, follow up in the same tab, then open the
conversation in a TUI. All three run the agent directly in the foreground.
SQLite keeps the conversation between commands.

```sh
oi "Where does the parser live?"
oi -p "What happens with empty input?"
git diff | oi "Does this change fix it?"
oi --here
```

## Get started

Install Go with automatic toolchain selection enabled. From this checkout,
run `make install` and add your Go bin directory to PATH. The module selects
Go 1.28rc1. The binary has no external language runtime dependency.

Run `oi login` to connect OpenRouter, DeepSeek or a custom endpoint.
Pick a model with `/model` and a reasoning level with `/thinking`.
You can also [configure a connection](docs/configuration.md) directly.
For the built-in OpenAI
connection, supply `OPENAI_API_KEY` through your environment and set
`OI_MODEL=openai/your-model`. For a proxy, use its own connection name,
base URL and key variable. Try `oi --no-bash "Say hello"` first.

**Local Bash commands run with your permissions without confirmation.**
Only run oi in trusted workspaces. Use `--no-bash` to turn the tool off
for one invocation, or set `"bash": false` in `~/.oi/config.json`.

| Command | Action |
| --- | --- |
| `oi` | Open a fresh interactive conversation |
| `oi login` | Add or update a named connection |
| `oi models` | List configured and discovered models |
| `oi -m proxy/model:high "Explain the bug"` | Pick a connection, model and reasoning level |
| `oi --here` | Open this tab's conversation in the TUI |
| `oi -c` | Continue the most recent conversation in this workspace |
| `oi -r` | Choose from recent sessions |
| `oi -n "Start over"` | Replace the tab binding with a new session |
| `oi --once "Quick question"` | Leave no persistent session or tool logs |
| `oi telegram` | Run a private bot in this workspace |

## Documentation

- [CLI](docs/cli.md) · [TUI](docs/tui.md) · [Terminal memory](docs/terminal.md) · [Sessions](docs/sessions.md)
- [Configuration](docs/configuration.md) · [Providers](docs/providers.md) · [Cache](docs/cache.md)
- [Agent](docs/agent.md) · [Instructions](docs/prompts.md) · [Skills](docs/skills.md) · [Context](docs/context.md) · [Tools](docs/tools.md)
- [Channels](docs/channels.md) · [Telegram](docs/telegram.md) · [Security](docs/security.md)
- [Architecture](docs/architecture.md) · [Storage](docs/storage.md) · [Development](docs/development.md)
- [Roadmap](docs/roadmap.md) · [License](LICENSE) (MITNC-1.0)
