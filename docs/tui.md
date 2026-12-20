# Terminal interface

Run `oi` to open a fresh conversation, `oi --here` for the current tab's
[conversation](terminal.md), or `oi -c` for the most recently used session
in this workspace. The terminal UI runs the agent in the same process.
Exiting the UI closes the agent.

The input box stays below the conversation. The status line shows the
project, Git branch when available, provider and model, plus session totals
for input, output and cached input tokens. Cached input is already included
in the input total. The context count uses input tokens from the most recent
model request. It can change after the model edits its context.

Assistant text appears as the provider sends it. A thinking indicator shows
when the agent is waiting for a reply. Providers may include a public
reasoning summary. Tool calls show the command and its outcome. Review
[Bash permissions](tools.md#privileges) before using an unfamiliar project.

## Slash commands

Type `/` to see available commands. Continue typing to filter the list.
Use `C-n` and `C-p` to select a command, `Tab` to complete it or `Enter`
to run it. `C-g` dismisses suggestions without erasing the draft.
Completing `/mo` adds a space so you can enter a model name.

| Command | Action |
| --- | --- |
| `/help` | Show commands and key bindings |
| `/usage` | Show session token totals |
| `/model` | Show the current model |
| `/model proxy/team/model:high` | Switch [connection, model and effort](providers.md) |
| `/diff` | Inspect tracked changes against Git HEAD |
| `/retry` | Retry the last failed model step |
| `/new` | Start a fresh conversation |
| `/clear` | Clear the display and keep saved history and model context |
| `/quit` or `/exit` | Exit while idle |

The diff includes both staged and unstaged edits to tracked files, up
to 96 KiB. A new file appears once it is staged. The local command does
not send the patch to the model. A Bash result starting with a Git patch
also shows an inline preview. Green and red distinguish additions and
deletions, and a check or cross marks each command's exit status.

If a [gateway error](providers.md#streaming-and-gateway-errors) persists,
use `/retry` in the same conversation before sending a different question.
When a tool has already finished, oi continues from its saved output.
It refuses to resume that step if the session has advanced elsewhere.

## Emacs keys

`C-` means Control. `M-` means Meta or Alt. In a terminal that uses Option
to type special characters, press `Esc` then the letter. For example, press
`Esc`, release it, then press `v` to scroll back.

| Keys | Action |
| --- | --- |
| Enter | Send the draft |
| Ctrl+J | Insert a newline |
| Shift+Enter or Alt+Enter | Insert a newline when the terminal reports the modifier |
| C-b / C-f | Move backward / forward one character |
| M-b / M-f | Move backward / forward one word |
| C-a / C-e | Move to the beginning / end of the line |
| C-p / C-n | Move to the previous / next line or suggestion |
| C-h / C-d | Delete the previous / next character |
| C-t | Transpose characters |
| C-k / C-u | Cut to the end / beginning of the line |
| C-w / M-d | Cut the previous / next word |
| C-y | Insert the most recent cut, including consecutive cuts |
| M-v / C-v | Scroll backward / forward one screen |
| M-< / M-> | Jump to the beginning / end of the conversation |
| C-l | Redraw the screen |
| C-g | Dismiss suggestions or cancel the active task |
| C-c | Stop the running task or exit while idle |
| C-d on an empty draft | Stop the running task or exit while idle |

Use your terminal's paste shortcut. You can edit the next draft while a
reply streams. Scroll away from the bottom to pause following new text.
Use `M->` to return to the latest message.

## Session picker

Run `oi -r` to choose a saved session. Use `C-p` and `C-n` to move,
`M-v` and `C-v` to page, or `M-<` and `M->` to jump to either end.
Press Enter to resume or `C-g` to dismiss the picker.
