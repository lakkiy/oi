# Working on oi

oi is a personal AI agent written in Go. Read [architecture](docs/architecture.md)
and the relevant topic in the [documentation index](README.md#documentation)
before changing behavior.

- Prefer the standard library. Add an interface at its consumer when there is
  a concrete need. Keep the CLI and TUI in-process.
- Keep code, errors, docs and comments in English. Explain why in comments.
- Use environment credentials or private login files. Never print credentials,
  headers, raw provider errors, or bot API URLs.
- Propagate cancellation through model calls, tools and active tasks. Keep
  buffers and queues bounded. Measure before optimizing.
- Use offline fakes for tests. Never contact a live provider or bot from
  tests. Cover behavior changes with tests and update the corresponding docs.
- Check prompt and tool schema changes explicitly. They affect both model
  behavior and cache reuse.
- Format with `make fmt` (goimports). Run `make check` and `make race`.
  Use `make bench`, `make size` and `make vuln` when relevant.
- Commit each verified logical change separately. Follow the
  [commit-message skill](.agents/skills/commit-message/SKILL.md) for the
  project's GNU Emacs commit format.
- Keep local credentials, transcripts and build artifacts out of Git.
  Leave unrelated edits alone. Do not push or tag unless asked.
