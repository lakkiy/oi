# Command line

Configure a [provider and model](configuration.md), then run `oi` to start
a fresh [interactive conversation](tui.md). It runs in the foreground and
needs no local server. To send one message and return to the shell, give the
question directly or use `-p`.

```sh
oi Find the entry point
oi -p 'Which packages does it use?'
git diff | oi --no-bash 'Review this patch in light of that answer'
oi --here
```

In a recognized terminal, the first three commands share a session for this
tab and workspace. The last opens that session in the TUI. See
[terminal memory](terminal.md) for workspace detection and `OI_SHELL_ID`.

## Prompts and pipes

Put options before a positional question. All remaining words become the
prompt, joined with spaces. Use quotes to preserve whitespace and protect
shell operators, variables and wildcards. The shell interprets them before
oi sees the command. Use `--` when the prompt starts with a dash or a command
name. The `-p` form takes one argument.

```sh
oi -- help me understand this function
oi -- '--verbose causes a crash'
oi --usage -p 'Explain the meaning of $HOME'
```

With a prompt, oi appends piped or redirected input after a blank line.
The limit is 4 MiB. Check for sensitive text before sending it. Supply an
explicit prompt even when piping data. On a terminal, replies stream to
stdout as they arrive, including any commentary before a command. Redirecting or piping
stdout yields only the complete final answer. Command previews, retries,
usage, warnings and errors go to stderr.

## Options

| Option or command | Behavior |
| --- | --- |
| `-p`, `--print TEXT` | Send one message and print the reply |
| `-m`, `--model NAME` | Select `provider/model[:effort]` for the session |
| `--usage` | Print per-run token counts and any configured price estimate in print mode |
| `--no-bash` | Disable the [Bash tool](tools.md) for this invocation |
| `oi login [NAME]` | Open the [login picker](providers.md#login-and-discovery) or edit a connection |
| `oi models` | List discovered and locally configured models |
| `oi sessions` | List up to 100 recent workspace sessions with their IDs |
| `oi telegram` | Run the configured private Telegram bot in the foreground |
| `-h`, `--help`, `oi help` | Show help |
| `-v`, `--version`, `oi version` | Show the build and Go versions |

Choose at most one [session](sessions.md) option.

| Option | Selection |
| --- | --- |
| `-n`, `--new` | Start fresh and bind the new session here |
| `-c`, `--continue` | Resume the latest workspace session, even from another tab |
| `-r`, `--resume [ID]` | Pick a session or supply its full ID or unique prefix |
| `--here` | Require this terminal's current binding |
| `--once` | Use temporary session storage and leave the current binding untouched |

Use `oi -r ID -p 'Continue the review'` in scripts. Omitting the ID opens a
terminal picker. Without a reliable terminal identity, ordinary print calls
start fresh but still leave history. Use `--once` to remove the temporary
history on exit. Workspace edits and requests sent to providers still take
effect.
