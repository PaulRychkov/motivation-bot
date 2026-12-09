# agent-service

A ReAct agent on an LLM via OpenRouter (OpenAI-compatible Chat Completions with tools/tool_calls; the model is set by `BOT_LLM_MODEL`). It has no database — all state goes through core REST.

## Flows

1. **Dialog** — consumer of `bot.tg-updates`: ensures the profile in core (the first message of an unknown chat_id creates a profile → onboarding greeting), stores the reply in dialog_messages, builds the system prompt from history + persona + agent_notes and runs the ReAct loop (iteration limit BOT_REACT_MAX_ITERATIONS, step timeout BOT_LLM_TIMEOUT_SECONDS); every step (assistant/tool) is stored through core, the final text → `bot.tg-outgoing`. On an LLM failure — a fallback text.
2. **Intervention texts** — consumer of `bot.agent-requests` {correlation_id, kind, context}: a short generation with the intervention.md prompt and the tone → `bot.agent-responses` {correlation_id, text, tone}; on an LLM failure — a fallback per kind.
3. **Day report** — for `kind=day_report` the request carries the facts computed by core. The day_report.md prompt asks for a one-line justification of the score and "Хорошо / Плохо / Завтра" lines from those numbers only; the agent puts the core title and facts block around them, so the LLM never writes numbers of its own. On an LLM failure or an empty answer the deterministic report from core goes out.

## Agent tools

- Internal (core REST): `get_profile`, `update_profile` (including `day_report_min`), `list_pending_interventions`, `set_intervention_outcome`, `send_ping` (free_ping/question within the budget and quiet hours), `save_note`, `get_effectiveness_stats`.
- MCP: tasks (`:8081/mcp`) and pomodoro (`:8082/mcp`) clients via `modelcontextprotocol/go-sdk` (streamable HTTP); tools are proxied with `tasks_` / `pomodoro_` prefixes; an unavailable MCP does not break the dialog — the agent gets the error text.

## Prompts

`prompts/*.md` (dialog, onboarding, intervention, day_report) are read from disk with hot reload by mtime — edits apply without a rebuild; an empty or deleted file falls back to the embedded text (`internal/agent/run/fallbacks.go`).

## Run

```
go run ./cmd/agent-service
```

Requires Kafka, core-service and `OPENROUTER_API_KEY` in `.env`. Model — `BOT_LLM_MODEL` (default `z-ai/glm-5.3-flash`). ReAct loop and day report tests with a mock LLM — `go test ./internal/agent/...`.
