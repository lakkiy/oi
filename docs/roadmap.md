# Roadmap

The first version runs CLI, TUI and a private Telegram channel directly
against the same Go agent and SQLite sessions.

Possible next steps, in order of use:

1. Additional native provider support, MCP and reusable skills.
2. An optional remote transport with authentication, replay and explicit
   server selection when creating a conversation.
3. A MyGo desktop application with the same in-process local path, plus
   a browser interface.
4. Lark, WeChat, isolated multi-user workers and optional PostgreSQL
   storage if needed.

These are planned areas. See the [CLI reference](cli.md) for current commands.
