# Channels

A channel adapter receives a platform message and invokes a handler with
a source, update ID, chat ID, text and a reply function. It handles identity
checks, platform-specific limits and delivery. It does not import the
session store, provider or agent.

The gateway claims each update in SQLite, binds a chat to a session and
runs the agent in the same process. It accepts one active run per chat
and up to four in total. A busy request returns a notice rather than
adding to an unbounded queue. See [Telegram](telegram.md).
