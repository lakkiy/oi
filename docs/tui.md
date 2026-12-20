# Terminal interface

Run `oi` in a terminal. The conversation and the agent run in the same
process. Exiting the UI restores the previous terminal screen. There is
no background worker to keep a command running after the UI closes.

Use `oi -c` for the most recent session in the workspace or `oi -r` to
choose a session. In the picker, move with ↑ and ↓ (or k and j), press
Enter to resume, or Esc to cancel.

## Keys

| Input | Action |
| --- | --- |
| Enter | Send the current draft |
| Ctrl+J | Insert a newline |
| Shift+Enter or Alt+Enter | Insert a newline if the terminal reports the modifier |
| Page Up, Page Down | Scroll conversation history |
| Ctrl+End | Jump to the latest message |
| Ctrl+C or Ctrl+D | Stop a running request, or exit while idle |
| `/help` | Show key bindings |
| `/usage` | Show the session ID and cumulative input, cached input and output tokens |
| `/quit` | Exit while idle |

You can edit the next draft while a reply streams. Press Enter after the
current turn finishes to send it. Scrolling away from the bottom pauses
automatic scrolling. Return to the end to follow the output again.

The transcript shows a short command preview and its final status. Commands
can run with your user permissions if Bash is enabled. Tool output and
assistant messages are displayed as plain text with terminal escapes removed.
