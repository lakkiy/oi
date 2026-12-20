# Terminal interface

Run `oi` to open a fresh conversation, `oi --here` for the current tab's
[conversation](terminal.md), or `oi -c` for the most recently used session
in this workspace. The terminal UI runs the agent in the same process.
Exiting the UI closes the agent.

The TUI waits until you try to send a prompt to show missing model or
credential details. It keeps the unsent draft. Successful `/model` and
`/thinking` changes update the status bar without adding a chat message.

One rule separates the conversation from the draft. The editor leaves
the input empty after the prompt and positions the terminal cursor at the
insertion point so input methods can anchor their candidate window there.
Activity and elapsed time appear inside the rule. Suggestions open above
it. Sent messages have a shaded background. Errors and their recovery
hints share a red background that spans the terminal.
Assistant text streams without a speaker label. Public reasoning summaries
appear in muted italics when the provider supplies them. Both share the
same margins as tool commands. Headings, code blocks and tables have a
blank line between them and surrounding text. Tables show row dividers
and an outer border when space permits.

Review [Bash permissions](tools.md#privileges)
before working in an unfamiliar project.

A blank row separates the draft from the one-line status bar. For example,

```text
↑29k ↓13k 200tok/s CH99% 4.0%/1M   oi (master)             (proxy) model • high
```

- `↑` and `↓` show total input and output tokens for the session.
- `tok/s` shows the average delivery speed of the last streamed answer
  once the provider reports usage. oi divides output tokens, excluding
  separately reported reasoning tokens, by the time between the first
  and last text chunks. Waiting for the first chunk and running tools
  do not count. Buffered replies, bursts under 100 ms and responses
  without token counts omit the rate. Use `/usage` on narrow terminals.
- `CH` is the percentage of input tokens served from cache across the
  session. Cached tokens are included in the input count.
- `4.0%/1M` means the most recent request used 4% of a million-token
  [context window](configuration.md#context-and-reasoning-in-the-tui).
  An unknown window shows the latest input count with `/?`, for example `40k/?`.
- The project and branch follow the counters. The provider, model and effort appear
  at the right when there is room. Use `/usage` for exact counts and
  `/model` to check the active connection and model.

## Tool output

Each tool block starts with the command in bold, without a shell prompt.
Blank rows separate the command, output and exit status. A green
background indicates success and a red one indicates failure. New calls
also show elapsed time, which stays in the local history when you resume.
Long commands initially show two rows. For output longer than six rows,
oi shows the first and last three, measured after wrapping.

Press `C-o` to expand all tool results and press it again to collapse them.
This only changes the display. The [Bash output limit](tools.md#output-and-context)
still applies to the saved result. Expanding never reruns a command.

## Slash commands

Type `/` to see available commands. Continue typing to filter the list.
Use `C-n` and `C-p` to select a command, `Tab` to complete it or `Enter`
to run it. `C-g` dismisses suggestions without erasing the draft.
In a picker, type to filter, use `C-n` and `C-p` to move, press Enter
to select or `C-g` to cancel. Project [skills](skills.md) appear alongside
the built-in commands. Use the mouse wheel or a trackpad to scroll in
terminals that forward wheel events. Hold Shift for native selection in
terminals that support it.

| Command | Action |
| --- | --- |
| `/help` | Show commands and key bindings |
| `/usage` | Show exact token counts and latest context size |
| `/login` | Connect OpenRouter, DeepSeek, Custom or a saved provider |
| `/model` | Search and switch [available models](providers.md) |
| `/thinking` | Pick the reasoning effort, or use `/thinking high` directly |
| `/goal` | Inspect the goal, or start one with `/goal <objective>` |
| `/compact [focus]` | [Summarize](context.md) earlier context without deleting history |
| `/name <title>` | Set the display name in `oi -r` and `oi sessions` |
| `/skill:<name>` | Run a [skill](skills.md), for example `/skill:commit` |
| `/tree` | [Navigate message history](sessions.md) within this session |
| `/fork` | Create an independent copy before a selected prompt |
| `/model proxy/team/model:high` | Switch [connection, model and effort](providers.md) |
| `/diff` | Inspect tracked changes against Git HEAD |
| `/retry` | Retry the last failed model step |
| `/new` | Start a fresh conversation |
| `/clear` | Clear the display and keep saved history and model context |
| `/quit` | Exit while idle. The unlisted alias `/exit` also works. |

A goal starts a foreground turn immediately. While active, it remains
pinned across turns, compaction and session resumes. Use `/goal pause`
to unpin it, `/goal resume` to continue, `/goal done` to mark completion
or `/goal clear` to remove it. Interrupt a running turn with `C-g` first.
The normal step limit applies. Goals never schedule background runs.

`/thinking default` leaves effort to the provider. `/thinking none`
explicitly requests no reasoning. This control is independent of the
provider's ability to return a public summary. Switching within a
connection retains the current effort unless a suffix overrides it.
Switching connections starts with the new provider's default unless
you specify an effort.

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
| C-o | Expand or collapse tool output |
| C-l | Redraw the screen |
| C-g | Dismiss suggestions or cancel the active task |
| C-c | Stop the running task or exit while idle |
| C-d on an empty draft | Stop the running task or exit while idle |

Use your terminal's paste shortcut. You can edit the next draft while a
reply streams. Scroll away from the bottom to pause following new text.
Use `M->` to return to the latest message.

## Session tree

Open `/tree` to see the current path first. A `•` marks each step on that
path and `●` marks the current position. The highlighted row is the
selection. Type one or more words to search the role and preview.

Use `C-p` and `C-n` or the mouse wheel to move, `M-v` and `C-v` to page,
and `M-<` and `M->` to jump to either end. Press `C-t` to cycle through
all messages, hide tools or show prompts only. With an empty search,
`Tab` folds or unfolds the selected subtree. Press Enter to navigate
or `C-g` to cancel. Use `/fork` for a separate conversation.

## Session picker

Run `oi -r` to choose a saved session. Use `C-p` and `C-n` to move,
`M-v` and `C-v` to page, or `M-<` and `M->` to jump to either end.
Press Enter to resume or `C-g` to dismiss the picker.
