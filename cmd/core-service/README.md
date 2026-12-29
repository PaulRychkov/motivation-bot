# core-service

The bot core and the only owner of the bot database (PostgreSQL, port 5435). HTTP port 8083.

## What it does

- **Migrations** — golang-migrate from `migrations/` at start (chat_profiles, interventions, inbox_events, dialog_messages, agent_notes, events_outbox, device_events).
- **Scheduler** — morning_plan / day_report (evening_review only with the report turned off) at the profile times in its timezone; anti-duplication via partial UNIQUE (chat_profile_id, kind, local_date); quiet hours (also across midnight) and paused_until hold sending.
- **Deadlines (pull)** — polling tasks REST: tasks due today/tomorrow + today's pending occurrences with a past start_time; suppression by occurrence.skipped from the inbox.
- **Inbox + dispatcher** — consumer of tasks.events / pomodoro.events / phone.events → inbox_events (idempotent by UNIQUE(source, event_id)) → one dispatcher runs the event through the activation matcher (data-model §4 rules) in one transaction.
- **Phone events** — `phone.activity.events` batches are stored directly in device_events (insert-or-ignore by (device_id, occurred_at, kind, package, title)); `logic.BuildPhoneTimeline` turns them into app, screen and media intervals.
- **Day report** — at `day_report_min` (default 22:00) builds the day from tasks, pomodoro sessions, the laptop activity report, the phone timeline, the band and the previous days, finds what decided it and sends it as a `day_report` intervention; see the root README.
- **Workers** — closing expired windows (~5 min, pending → ignored with empty evidence), resending unsent interventions, retention (dialog 30 days / last 200, inbox 90 days, device events `BOT_DEVICE_EVENTS_RETENTION_DAYS`), outbox relay → `bot.events`.
- **Dialog orders** — every scheduler tick sends the open orders with `next_at <= now` to the agent as `bot.agent-requests` `{correlation_id: "order:<id>:<attempts>", kind: "order", context: {chat_id, order_id}}` (quiet hours do not apply) and moves `next_at` 10 minutes ahead as a lease; a failed send leaves `next_at` as it was.
- **Intervention texts** — a request to the agent via `bot.agent-requests` {correlation_id, kind, context}; the answer `bot.agent-responses` {text, tone} → sent to `bot.tg-outgoing`; the `bot.tg-sent` confirmation stores telegram_message_id and emits intervention.sent.

## REST API

Public (`/api/v1`):
- `GET /healthz`
- `GET /api/v1/profiles/{chat_id}` — profile
- `PATCH /api/v1/profiles/{chat_id}` — partial update (timezone, morning_plan_min, evening_review_min, day_report_min (null — global default), quiet_start_min+quiet_end_min as a pair, free_ping_daily_budget, default_tone, persona, paused_until)
- `GET /api/v1/interventions?chat_id=&limit=` — list of interventions

Ingest (`/ingest/v1`, bearer `BOT_PHONE_INGEST_TOKEN`):
- `POST /phone-usage` — CloudEvent `phone.usage.snapshot` (202, goes to `phone.events`), `phone.activity.events` (200 {status: stored, received, stored, duplicates, skipped}; 503 when the database write fails), `phone.app.heartbeat` or `phone.chat.sync` (200)

The phone data may come from two senders with the same device id and record ids: the Focus app and the chat app. `phone.chat.sync` is the chat app's report of what it could read and send ("ok", "ask", "failed", "unavailable"). The Focus silence warning still follows `BOT_PHONE_APP_SILENT_MINUTES` and says what the chat app covers meanwhile; only screen access counts as knowing what the phone does. A workout record keeps its heart rate and calories when a sender without them sends it again. Sleep, workouts and body figures alone do not count as screen coverage.

Internal for agent-service and tools (`/internal/v1`):
- `POST /profiles/ensure` {chat_id} → {profile, created} — onboarding
- `GET /dialog/{chat_id}?limit=` / `POST /dialog/{chat_id}` — dialog history and new messages (a user reply activates open evening_review/question)
- `GET /interventions/pending?chat_id=`
- `POST /interventions` {chat_id, kind: free_ping|question, task_source?, task_external_id?, target_date?, context?} — the agent starts a touch; answer {status: created|suppressed, intervention?}; free_ping spends the daily budget, both kinds respect quiet hours, paused_until and suppression by occurrence.skipped
- `POST /interventions/{id}/outcome` {outcome: activated|partial|ignored|refused|rescheduled}
- `GET /notes` / `PUT /notes/{key}` {value, expires_at}
- `GET /stats/effectiveness?chat_id=` — kind × outcome counters
- `GET /phone/activity/{chat_id}` — the latest phone usage snapshot
- `GET /day/{chat_id}` — the day snapshot (tasks + pomodoro plan)
- `GET /activity/{chat_id}/phone?date=YYYY-MM-DD` — the phone timeline of a local day
- `GET /day-report/{chat_id}?date=YYYY-MM-DD` — day report preview {report, message} without sending anything
- `GET /orders/{chat_id}/latest` — the newest dialog order in any status, `{"order": {...}}` or `{"order": null}`
- `GET /orders/{chat_id}/{id}` — one dialog order of the chat (404 for an order of another chat)
- `PUT /orders/{chat_id}` — insert or fully update an order by id; the core sets chat_profile_id and updated_at, validates the status (400 otherwise), sets closed_at and clears next_at on answered/dropped, clears closed_at on open; saving an open order drops the other open orders of the chat
- `POST /messages/{chat_id}?channel=` — a bot message with a required `origin`; a `dialog` message goes out only with a `permit` that covers its text, a `run_id` and an order of this chat, otherwise 400

Errors: `{"error":{"code":"...","message":"..."}}`.

## Run

```
go run ./cmd/core-service
```

Configuration is env with the BOT_ prefix (see the root README). Matcher, timeline and report tests — `go test ./internal/core/...`.
