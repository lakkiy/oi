# Security

Use a trusted workspace and a trusted provider. oi sends project instructions,
piped input, conversation context and tool results to the provider. Local
history and output files are private to your account by default and are
stored unencrypted. Use `--once` for temporary local storage.

Local Bash defaults to enabled. There is no sandbox, approval dialog or
filesystem boundary. Commands can change files, access the network and
read other data available to your account. Environment filtering only
reduces accidental disclosure. Use `--no-bash` or an isolated system for
untrusted work. Review [Telegram access](telegram.md) separately.

Keep API credentials in environment variables. Do not put secrets in
project instructions, command lines, prompts, URLs or version control.
The HTTP client rejects redirects. Configure the final HTTPS endpoint.
