# Model providers

Choose a connection and a model with `oi -m provider/model[:effort]`. A connection
name is a key in the `providers` map in `$OI_HOME/config.json` (default
`~/.oi/config.json`). The model name is sent to the service without the
connection prefix. Only the first slash separates them.

```json
{
  "model": "proxy/gpt-6.3-astra:high",
  "providers": {
    "proxy": {
      "type": "openai-responses",
      "base_url": "https://proxy.example.com/v1",
      "api_key_env": "OI_PROXY_KEY"
    },
    "local": {
      "type": "openai-chat",
      "base_url": "http://127.0.0.1:11434/v1"
    }
  }
}
```

## Login and discovery

Run `oi login` or `/login` in the TUI. OpenRouter and DeepSeek have
built-in Chat Completions presets. For a gateway choose Custom, enter
a unique name, specify the base URL and choose Chat Completions or
Responses. Paste the key into the masked prompt. Select a saved provider
to replace its key. `oi login NAME` opens that prompt directly. Login
saves the key locally and opens the model picker. A successful model
request confirms that the endpoint accepts it.

The TUI fetches `GET /models` at startup and after login. `oi models`
performs the same discovery from the shell. Configured connections
with missing key variables are skipped. Each request uses its own
connection's credentials and sends no conversation or workspace data.
Responses must have a `data` array with model IDs. The picker also lists
the configured model, entries from prices and context windows, and any
`models` array of IDs on a provider. On a gateway without discovery,
enter `/model connection/model` directly.

Model changes apply to the current conversation. The selection is saved
immediately for existing sessions, and on session creation for new ones.
Changing a provider sends subsequent context to the selected endpoint.

## Environment configuration

Replace the example URL with your service's base URL and supply the credential
through its named environment variable. Omit `api_key_env` for an endpoint
that needs no credentials. Use HTTPS outside loopback. oi sends the current
conversation, project instructions and tool outputs to the selected service.
Choose a trusted endpoint before resuming a session with a different provider.

| Connection type | Appended path | Effort field |
| --- | --- | --- |
| `openai-responses` | `/responses` | `reasoning.effort` |
| `openai-chat` | `/chat/completions` | `reasoning_effort` |

Without an effort suffix, oi requests `high`. The optional final suffix
can be `none`, `minimal`, `low`, `medium`, `high`,
`xhigh` or `max`. The service decides which values its model supports.
Other suffixes remain in the model name, including `local/qwen3:8b` and
`router/team/model:free`. Use `:default` or `/thinking default` to omit
the effort field and let the provider choose.

Both transports request streaming and accept a plain JSON reply. A truncated
stream never hands partial tool calls to the agent. The client refuses HTTP
redirects and suppresses server error bodies, which may contain private data.
For a 3xx error, configure the final base URL. For a 4xx error, check the
credential, endpoint type, model and optional effort.

See [prompt caching](cache.md) for how conversation history affects billing.

## Streaming and gateway errors

oi requests an uncompressed stream so a gzip buffer cannot hold small
updates until the end of a reply. The first text delta is delivered as
soon as the service flushes its SSE event. A gateway that buffers upstream
traffic or returns a single JSON object still delivers the text all at once.

The Responses interface can request public reasoning summaries by sending
`reasoning.summary = "auto"`. When enabled, oi forwards only explicit
summary text from the service, independently of the answer. Some models
do not provide summaries. A summary is never sent back as a user message.

A gateway returning HTTP 502, 503 or 504 before the response starts gets
two more attempts after 500 ms and 1 s. Cancellation also interrupts this
wait. oi only repeats the HTTP request. It never replays a command for a
retry and never automatically retries after a stream has begun. If the
gateway continues to report an error, check its upstream model availability
and configuration. Gateway error bodies are kept out of the display.

When a gateway reports an unknown model with HTTP 400 or 404, oi can
recognize the error without displaying the response body. The TUI suggests
a `/model` command if exactly one model on the same connection differs
only in hyphens or letter case. The suggestion keeps the selected effort.
Review the name, switch models and use `/retry` to resume the failed step.
