# Prompt caching

oi rebuilds each request from the current conversation. Resuming a conversation
restores its local messages even after a provider's cache expires.

The Responses transport sends the session ID as `prompt_cache_key` and sets
`store` to `false`. The key helps compatible services route related calls.
Cache reuse still depends on a matching input prefix and provider-side policy.
For example, replacing an early tool result can make the later messages
ineligible for reuse even when their text is identical.

Chat Completions requests ask for streaming usage. oi reads
`prompt_tokens_details.cached_tokens` or `prompt_cache_hit_tokens`.
Responses uses `input_tokens_details.cached_tokens`. A missing count is
recorded as zero, so a zero value can also mean the gateway omitted usage.

Cached tokens are already included in input tokens. With prices expressed
per million tokens, the estimate is

```text
((input - cached) * inputRate + cached * cachedRate + output * outputRate) / 1,000,000
```

For provider-specific pricing, cache writes or long-context surcharges,
consult the service's billing records.
