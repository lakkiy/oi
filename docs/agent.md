# One turn

The agent locks the session, resolves its working context and adds the
user's request. Each step sends the current conversation to the model.
Text deltas reach the TUI immediately. With a complete response, oi runs
requested Bash commands in order and sends the results back to the model.
The first reply without calls becomes the final answer.

A transaction appends each complete assistant/tool batch to SQLite. A
partial network response never starts a command. Stopping a command records
its cancellation and keeps the other call IDs paired. Provider errors,
cancellation and the configurable step limit stop the loop. oi does not
automatically retry commands that may have had side effects.

Use `--usage` in print mode for input, cached input, output and optional
estimated cost. The TUI tracks cumulative session usage. See [cache](cache.md).
