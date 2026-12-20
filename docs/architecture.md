# Architecture

```text
cmd/oi    → cli ────→ agent → provider (Responses / Chat)
              ├→ tui ↗   ├─→ tool (Bash)
              └→ gateway ├─→ session (SQLite + file locks)
                   ↑     └─→ transcript.json
         channel/telegram
```

The foreground command determines the lifetime of its Go process. The CLI
creates an agent value and calls Run directly or gives the TUI a Send
callback. The callback streams events back to the view. No local server,
RPC transport or persistent worker is involved.

A terminal binding chooses a conversation, while a session ID identifies
its durable history. A per-session lock protects the whole model/tool loop
across processes. Short SQLite transactions keep other sessions available.

Telegram uses the same agent package. The channel adapter only sees messages
and replies. The gateway maps chats to sessions and owns cancellation.
Future remote transports can live at this boundary. Local runs should
continue to work with networking disabled except for the chosen model API.
