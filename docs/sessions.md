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

Use `/tree` to move within the same session. The selected position
survives a restart. The session ID, terminal binding, name, goal, model
and cumulative token totals stay the same.

- Select a prompt to return to the point before it. Edit the original
  text in the input box and press Enter when ready.
- Select an answer to continue after it. A tool call and all its results
  form one selectable step.
- Select the current position to close the tree without moving.

Moving leaves the existing messages intact. Sending from an earlier
position creates a sibling branch. To return to the original path, open
`/tree` again and select its last answer. See the [tree keys](tui.md#session-tree)
and how navigation affects [working context](context.md).

Use `/fork` to create a separate session. Select a prompt from any branch
to copy the history up to but excluding that prompt. The new session
starts with the prompt in the editor, fresh usage counters and no goal.
It becomes the current session for the terminal.

Neither command sends the draft, reruns tools or changes files on disk
in the workspace. Sessions created by older versions of `/tree` remain
separate and available through `oi -r`.
