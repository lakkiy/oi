---
name: commit-message
description: Draft or review GNU Emacs style commit messages for oi from a diff or a described change.
---

# Write a commit message for oi

Use the supplied diff or inspect the staged changes with `git diff --cached`.
If nothing is staged, identify which working tree edits belong to the
requested change. Keep unrelated edits out of the description. Draft one
message per independently verified logical change.

Write in English. Start with an imperative subject near 50 characters.
Omit a category prefix and the final period. Leave one blank line.
Explain the reason for a non-obvious change in a short paragraph when useful.

Add GNU ChangeLog entries. Start each file with `* path` relative to the
repository root. Put the affected function, type or variable names in
parentheses, followed by a colon and an imperative description. Group
related symbols when they share a change. Use the exact names from the
diff. Include tests and documentation. Wrap the body near 72 columns.

```text
Resume a conversation by ID prefix

* internal/session/store.go (Get): Reject ambiguous prefixes.
* internal/session/store_test.go (TestPrefix): Cover collisions.
* docs/cli.md: Explain how to resume a session.
```

For a drafting request, return the message without staging, committing,
pushing or tagging. When a commit is independently authorized, verify the
staged diff matches the message before committing.
