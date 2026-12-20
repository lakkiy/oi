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

Replace the example URL with your service's base URL and supply the credential
through its named environment variable. Omit `api_key_env` for an endpoint
that needs no credentials. Use HTTPS outside loopback. oi sends the current
conversation, project instructions and tool outputs to the selected service.
Choose a trusted endpoint before resuming a session with a different provider.

| Connection type | Appended path | Effort field |
| --- | --- | --- |
| `openai-responses` | `/responses` | `reasoning.effort` |
| `openai-chat` | `/chat/completions` | `reasoning_effort` |

The optional final suffix can be `none`, `minimal`, `low`, `medium`, `high`,
`xhigh` or `max`. The service decides which values its model supports.
Other suffixes remain in the model name, including `local/qwen3:8b` and
`router/team/model:free`. Omit effort to use the provider default.

Both transports request streaming and accept a plain JSON reply. A truncated
stream never hands partial tool calls to the agent. The client refuses HTTP
redirects and suppresses server error bodies, which may contain private data.
For a 3xx error, configure the final base URL. For a 4xx error, check the
credential, endpoint type, model and optional effort.

See [prompt caching](cache.md) for how conversation history affects billing.
