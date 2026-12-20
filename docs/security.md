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

Environment variables allow you to avoid saving a key on disk. The
optional `/login` flow writes unencrypted keys to private files in the
oi home directory (mode 0600 on Unix). Keep that directory out of
shared backups. Commands running as your user can read these files.
Automatic model discovery sends credentials to each enabled endpoint.
An HTTP connection exposes the credential and traffic on the network.
Use HTTPS for remote services. Do not put secrets in
project instructions, command lines, prompts, URLs or version control.
The HTTP client rejects redirects. Configure the final HTTPS endpoint.
