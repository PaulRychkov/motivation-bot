# agent-service

A ReAct agent on an LLM via OpenRouter (OpenAI-compatible Chat Completions with tools/tool_calls; the model is set by `BOT_LLM_MODEL`). It has no database — all state goes through core REST.

## Flows

1. **Dialog** — consumer of `bot.tg-updates`: ensures the profile in core (the first message of an unknown chat_id creates a profile → onboarding greeting), stores the message and opens an order for it, then works on the orders of the chat one by one: reads the order, builds the system prompt from history + persona + agent_notes + the order and runs the ReAct loop (iteration limit BOT_REACT_MAX_ITERATIONS, at least 14 for an order; step timeout BOT_LLM_TIMEOUT_SECONDS). The final text goes to core only with a permit of the order gate (`internal/agent/gate`, see the root README). If no draft passes, nothing is sent and the order is tried again later.
2. **Intervention texts** — consumer of `bot.agent-requests` {correlation_id, kind, context}: a short generation with the intervention.md prompt and the tone → `bot.agent-responses` {correlation_id, text, tone}; on an LLM failure — a fallback per kind. An `order` request from core's scheduler resumes an order whose next attempt is due.
3. **Day report** — for `kind=day_report` core sends the finished text and the figures; the agent passes the text on without a model call and stores the figures with the run, so the chat can show them.

## Agent tools

- Internal (core REST): `get_profile`, `update_profile` (including `day_report_min` and `phone_limit_min`), `list_pending_interventions`, `set_intervention_outcome`, `save_note`, `get_effectiveness_stats`.
- MCP: tasks (`:8081/mcp`) and pomodoro (`:8082/mcp`) clients via `modelcontextprotocol/go-sdk` (streamable HTTP); tools are proxied with `tasks_` / `pomodoro_` prefixes; an unavailable MCP does not break the dialog — the agent gets the error text.

## Prompts

`prompts/*.md` (dialog, order, judge, question, onboarding, intervention, self_review, photo) are read from disk with hot reload by mtime — edits apply without a rebuild; an empty or deleted file falls back to the embedded text (`internal/agent/run/fallbacks.go`).

## Run

```
go run ./cmd/agent-service
```

Requires Kafka, core-service and `OPENROUTER_API_KEY` in `.env`. Model — `BOT_LLM_MODEL` (default `z-ai/glm-5.3-flash`). ReAct loop tests with a mock LLM — `go test ./internal/agent/...`.
