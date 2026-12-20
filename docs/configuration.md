# Configuration

oi reads `~/.oi/config.json` at startup. Set `OI_HOME` to an absolute
directory to keep settings, [session data](storage.md) and tool logs
together elsewhere. Use one JSON object with no comments. Unknown fields
are rejected.

## Saved logins

[Login](providers.md#login-and-discovery) saves each connection and its
API key in one private file at `$OI_HOME/logins/<name>.json`. A saved
login takes precedence over the same name in `config.json`. Remove the
login file while oi is closed to return to environment configuration.
Use a different name for each gateway. Change the default model for new
conversations with `model` or `OI_MODEL`.

## Choose a model

The built-in connection `openai` uses the Responses API at
`https://api.openai.com/v1` and reads `OPENAI_API_KEY`. With the credential
already in the environment, the following is a complete configuration.
Replace the model name with one available to your account.

```json
{
  "model": "openai/your-model"
}
```

Model selection in CLI and TUI runs follows this order, highest first.

1. `-m provider/model[:effort]`
2. The saved model of a resumed or bound session
3. `OI_MODEL`
4. `model` in the configuration file

When the selected model has no effort suffix, oi requests `high`. Use
`:default` for providers that do not accept an explicit reasoning effort.

New sessions need a model. To use a gateway, define a named connection in
`providers`. Set the credential in the named environment variable outside
the project. See [providers](providers.md) for supported endpoints, model
tags and reasoning levels.

```json
{
  "providers": {
    "proxy": {
      "type": "openai-responses",
      "base_url": "https://proxy.example.com/v1",
      "api_key_env": "OI_PROXY_KEY",
      "reasoning_summary": true
    }
  },
  "model": "proxy/your-model:high",
  "context_windows": { "proxy/your-model": 128000 },
  "max_steps": 50,
  "bash": false,
  "prices": {
    "proxy/your-model": { "input": 2, "cached": 0.5, "output": 4 }
  }
}
```

## Context and reasoning in the TUI

The context count shows the input tokens reported for the latest model
request, including cached tokens. It measures context used on that request.
The remaining capacity depends on the model, upcoming messages and tool
results. The status line shows session input and output totals and the percentage
of input tokens served from cache. Use `/usage` for the exact counts.

Use `context_windows` to specify the denominator for the displayed
percentage. Each key is a connection and model name without the effort
suffix. The sample limit above is illustrative. For `gpt-6.3-astra`, oi
defaults to the Codex catalog's standard 272,000-token window. Override
it if your gateway uses another size. A zero disables the estimate.
For unknown limits, oi displays only the latest input count. This
setting only affects the display.

On Responses connections, the TUI requests a provider-generated reasoning
summary when the effective effort is set and differs from `none`.
This includes the default `high` effort.
Omit `reasoning_summary` to keep that default. Set it to `true` on a
connection to always request a summary in the TUI, or `false` if the gateway
rejects summary requests. Availability and timing depend on the provider.

## Tools and limits

- `bash` defaults to true locally. Commands execute with your permissions
  without confirmation. Set it to false or use `--no-bash` to disable
  [command execution](tools.md).
- `max_steps` limits model calls per submitted prompt, including follow-up
  calls after tools run. It must be positive and defaults to 50.

## Cost estimates

The optional `prices` map uses exact connection/model names without effort.
The sample rates above are illustrative USD per million tokens. With
`--usage`, oi uses the `input` rate for uncached input, `cached` for
[cache hits](cache.md) and `output` for generated tokens.
Supply all three rates. If the model has no price entry, oi displays counts
only. The provider's bill may differ.

## Telegram

For `oi telegram`, add a `telegram` object to the same file. Set
`allowed_users` to the numeric IDs of trusted private users. The
`token_env` field names the environment variable containing the bot token
and defaults to `OI_TELEGRAM_TOKEN`. The bot requires a nonempty allowlist,
a token and a model. The following example uses a placeholder user ID.

```json
{
  "model": "openai/your-model",
  "telegram": {
    "allowed_users": [123456789],
    "token_env": "OI_TELEGRAM_TOKEN",
    "bash": false
  }
}
```

Telegram Bash is off by default. Both `bash` and `telegram.bash` must be
true to allow it. Approved accounts can list and resume sessions in the
bot's workspace, so keep this bot private.
