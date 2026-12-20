# Slash command skills

A skill adds a command to the TUI. Put a `SKILL.md` file in a named
subdirectory of one of these directories, in search order.

1. `.agents/skills` at the workspace root
2. `.oi/skills` at the workspace root
3. `$OI_HOME/skills` (normally `~/.oi/skills`)

Use lowercase letters, digits and hyphens in names. An optional header
has single-line `name` and `description` fields. The folder supplies the
default name. The first matching skill wins. Skills use the
`/skill:<name>` namespace so built-in commands stay distinct. Restart the TUI to discover newly added skills.

```markdown
---
name: explain-change
description: Explain the impact of a patch.
---

Summarize changed behavior, risks and tests. Leave files untouched.
```

Type `/skill:explain-change` with an optional request. The skill's body is
read on invocation and included with the request as user instructions.
The file size limit is 128 KiB. Inspect project skills before using them.
They can influence tool calls and are sent to your selected provider.

In this repository, [`/skill:commit`](../.agents/skills/commit/SKILL.md)
drafts a GNU Emacs style message from the relevant diff.
