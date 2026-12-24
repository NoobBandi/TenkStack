# The model API

`/v1` on the console is the OpenAI and Anthropic API in front of every model
llama-swap runs. It takes an API key (Settings → API keys) as
`Authorization: Bearer` or `x-api-key`, or a signed-in session.

| Path | Format |
|---|---|
| `/v1/chat/completions` | OpenAI Chat Completions |
| `/v1/responses` | OpenAI Responses, where the engine has it (vLLM, CrocInfer) |
| `/v1/messages` | Anthropic Messages, where the engine has it (llama.cpp, vLLM, CrocInfer) |
| `/v1/models` | The models, with context window and capabilities |

## Hosted web search

The hosted web tools of the two APIs work with any local model. The console
runs them itself, through the SearXNG it installs:

| API | What to send | What comes back |
|---|---|---|
| Anthropic | `{"type": "web_search_20250305", "name": "web_search"}` in `tools`; `web_fetch_20250910` to read pages | `server_tool_use` and `web_search_tool_result` / `web_fetch_tool_result` blocks, and `usage.server_tool_use` |
| Responses | `{"type": "web_search"}` (or `web_search_preview`) in `tools` | `web_search_call` items with the query and sources |
| Chat Completions | `"web_search_options": {}`, or `{"type": "web_search"}` in `tools` | The answer only, as OpenAI's search models give it |

TenkStack's own names work in all three APIs as well: `{"type": "ts_web_search"}`
to search and `{"type": "ts_web_fetch"}` to read pages, with or without a
version after them (`ts_web_search_20261224`). They take the same options as
the official names, and each means exactly one tool. `ts_web_search` alone
never reads pages, not even for an administrator.

Each hosted tool becomes an ordinary function tool for the engine. When the
model calls it, the console searches or reads the page, adds the result to
the conversation and asks the engine again, until the model answers without
a search. The client gets one reply, streamed if it asked for a stream, with
the usage of all the engine's replies added up. Its own function tools work
beside the hosted ones: a reply that calls one of them goes back to the
client as usual.

Supported options:

- Anthropic: `max_uses`, `allowed_domains` and `blocked_domains` on both
  tools, and `max_content_tokens` on `web_fetch`.
- OpenAI: `search_context_size` (low 4, medium 6, high 8 results) and
  `filters.allowed_domains`.

Who may use them:

- **Searching** is open to every key and every user. It only asks SearXNG.
- **Reading pages** is limited to administrators' keys and sessions. It makes
  the machine fetch whatever URL the model names. The reader refuses this
  machine and private, link-local and Tailscale addresses, but anyone else
  could still use the machine as a fetcher. A member's request with
  `web_fetch` gets 403. With OpenAI's `web_search`, an administrator's model
  can also open pages (shown as `open_page` actions), and a member's can
  only search.

A conversation sent back with earlier searches in it works as well. Claude's
blocks become tool calls and results again for the engine, with the snippets
carried in `encrypted_content`. The Responses API's `web_search_call` items
are dropped, since they carry no results. One request asks the engine at
most 10 times, and the last time without the web tools, so the model has to
answer.
