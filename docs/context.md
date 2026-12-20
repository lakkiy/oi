# Editing context

Each session has a private `transcript.json`. The `messages` array is the
context for the next model request. The `history_count` field is a cursor
into the complete SQLite conversation. Keep it unchanged even when removing
older messages.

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
