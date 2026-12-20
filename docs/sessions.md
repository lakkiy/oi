# Conversations

Each session has its own model, message history and token counts. A session
belongs to one workspace. Use the full ID or an unambiguous prefix to select
it from that workspace.

| Command | Selection |
| --- | --- |
| `oi -p 'Explain this code'` | Current [terminal binding](terminal.md), creating one when needed |
| `oi -c` | Most recently updated session in the workspace |
| `oi -r` | Interactive history picker |
| `oi -r ID` | Specific session |
| `oi -n -p 'Start over'` | Fresh session in this terminal |
| `oi --once -p 'Quick question'` | Skip the terminal binding |

Sessions survive process exit. An active run holds a lock until it ends.
If another command reports a busy session, wait for the first run to finish
or use a different session.

The model's editable context lives in
`$OI_HOME/sessions/<id>/transcript.json`. Shortening the context leaves
the [SQLite](storage.md) history intact. Keep the file's `history_count`
cursor unchanged when editing the messages.

## Names, trees and forks

`/name <title>` sets the display name. Without a title it opens the name
for editing. Use `oi sessions` or `oi -r` to find named conversations.

Use `/tree` to browse prompts, completed answers and branch tips.
Type a search term, move with `C-p` or `C-n`, and press Enter.

- A prompt starts a new branch just before that message. The editor
  contains the original text for revision.
- An answer starts a branch just after it. A tool call and all of its
  replies stay together.
- A tip reopens that existing branch and its saved working context.

`/fork` lists prompts in this conversation. It opens the same editable
draft as branching from a prompt, in a separate tree. Branches and
forks copy a prefix of the recorded history and start fresh usage
counters without inheriting later goals. They have their own session
IDs. The original remains available. Neither operation submits a draft,
replays commands, or rewinds files on disk.
