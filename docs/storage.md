# Storage

oi keeps each workspace's conversations in a local SQLite database. Set
`OI_HOME` to a private, absolute directory to separate one installation's
data from another. Use a local filesystem that supports file locks.

| Table | Contents |
| --- | --- |
| `sessions` | ID, workspace, title, model, last update and cumulative token counts |
| `session_context` | Input tokens reported for the latest committed model request |
| `messages` | Ordered messages including tool calls and results |
| `goals` | Objective and state of a session goal |
| `message_links` | Parent message, depth and input token count at each step |
| `session_heads` | Selected message and navigation revision for each session |
| `bindings` | Current session for a terminal or channel in a workspace |
| `processed_updates` | Claimed channel deliveries by source and update ID |

The context count includes cached input and may shrink after context edits.
Session totals continue accumulating. The first open adds the table to
older databases without changing their messages or counters. A stored zero
means the latest count is unknown, including sessions saved before the upgrade.

When opening a pre-tree database, oi links the existing messages of each
session in order and selects its last message. Moving through the tree
updates the selected position. New messages attach to that position.

The database uses WAL. A transaction commits each batch of messages and
its usage counters together. The runtime holds a per-session file lock
during model calls and tool execution, leaving SQLite available to other
sessions. The OS releases that lock on exit. An empty file in the locks
directory does not mean the session is busy. Do not delete these files
while oi is running.

Channel delivery IDs are recorded before processing. A crash between
claiming and completing an update requires sending a fresh message.

Back up the whole oi home directory with oi stopped. History and command
outputs can contain confidential data. SQLite is unencrypted.
