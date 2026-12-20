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
