# Project instructions

oi prepends its [built-in prompt](../internal/agent/prompt.md) and actual
working directory to a model request. At the workspace root it reads the first
existing file in this order, up to 256 KiB.

1. `oi.md`
2. `AGENTS.md`
3. `CLAUDE.md`

Only one file is used. The workspace is the nearest enclosing Git worktree
or the current directory outside Git. The file is read again on the next
user message. Its text is sent to the configured provider even when Bash is
off. Inspect untrusted projects before use.
