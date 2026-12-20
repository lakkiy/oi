# Private Telegram bot

Create a Telegram bot with BotFather and put its token in the environment
variable named by `telegram.token_env`. Add your own numeric user ID to
`telegram.allowed_users` in the [configuration](configuration.md#telegram).
Keep the list private. **Every listed account can read and resume the local
workspace's conversations.** There is no tenant boundary.

Run `oi telegram` from the intended working directory and leave it running.
It uses outbound long polling. Use a single polling instance per token
and disable any existing webhook. No inbound listener is needed.

| Message | Result |
| --- | --- |
| A private text message | Send to the bound session and receive the final answer |
| `/sessions` | List the ten most recent workspace sessions |
| `/resume ID` | Select a session by ID or prefix, including one started locally |
| `/new` | Create a fresh conversation |
| `/status` or `/usage` | Show the active session and token counts |
| `/stop` | Cancel this chat's active run |
| `/help` | Show commands |

Bash is disabled for Telegram unless both global and Telegram settings
enable it. Enabling it gives the bot's allowed users the ability to run
commands as your account. Commands and output are kept locally. The bot
sends the final text in chunks. Messages sent via Telegram are subject to
Telegram's own privacy and retention practices.
