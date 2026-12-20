# Editing context

Each session has a private `transcript.json`. The `messages` array is the
context for the next model request. The `history_count` field is a cursor
into the active path through the SQLite message tree. Keep it and the
optional `tree_revision` unchanged when removing older messages.

Changing position with `/tree` invalidates the previous working snapshot.
The next turn rebuilds context from the selected path. This excludes
sibling branches even when their message counts match. Manual edits and
`/compact` summaries belong to the working snapshot and are lost when
switching paths. Reopening the current position keeps the snapshot.

```json
{
  "history_count": 2,
  "messages": [
    {"role": "user", "content": "Find the build target."},
    {"role": "assistant", "content": "Run make build."}
  ]
}
```

The model can use Bash to edit the file named by `$OI_TRANSCRIPT`. oi
reloads the file after running tools, then appends the current assistant
message and tool replies. Keep every call and the matching tool reply
together. Remove the entire group to drop a tool invocation.

Invalid JSON or broken tool pairs during a command cause oi to ignore that
edit. At startup a missing or invalid file falls back to the full local
history. If SQLite has newer committed messages, oi also imports that tail.
A structurally valid edit can still be rejected by a provider. To recover,
move the transcript aside with the session idle and resume from SQLite.

Keeping the beginning of the context stable can help [cache reuse](cache.md).
There is no automatic summary threshold.

## Manual compaction

Run `/compact` or give the model a focus, for example
`/compact retain test failures and outstanding decisions`. The selected
model summarizes the editable context with tools disabled. A short
recent exchange is kept verbatim when there is older context. A pending
tool result remains available for `/retry`. A pinned goal is stored
separately and is included on the next normal turn.

oi applies a shorter summary by atomically replacing the working snapshot.
Cancellation, invalid replies and longer summaries leave the prior context
intact. SQLite retains the original messages, so the screen and `/tree`
still show them. The summary request contributes to usage. The status line
shows the latest reported input count until the next turn measures the
shortened context. Rewriting the prefix can reduce prompt cache reuse.
