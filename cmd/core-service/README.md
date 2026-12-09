# core-service

The bot core and the only owner of the bot database (PostgreSQL, port 5435). HTTP port 8083.

## What it does

- **Migrations** — golang-migrate from `migrations/` at start (chat_profiles, interventions, inbox_events, dialog_messages, agent_notes, events_outbox, device_events).
- **Scheduler** — morning_plan / evening_review / day_report at the profile times in its timezone; anti-duplication via partial UNIQUE (chat_profile_id, kind, local_date); quiet hours (also across midnight) and paused_until hold sending.
- **Deadlines (pull)** — polling tasks REST: tasks due today/tomorrow + today's pending occurrences with a past start_time; suppression by occurrence.skipped from the inbox.
- **Inbox + dispatcher** — consumer of tasks.events / pomodoro.events / phone.events → inbox_events (idempotent by UNIQUE(source, event_id)) → one dispatcher runs the event through the activation matcher (data-model §4 rules) in one transaction.
- **Phone events** — `phone.activity.events` batches are stored directly in device_events (insert-or-ignore by (device_id, occurred_at, kind, package, title)); `logic.BuildPhoneTimeline` turns them into app, screen and media intervals.
- **Day report** — at `day_report_min` (default 22:00) builds the day from tasks, pomodoro sessions and plan, the laptop activity report and the phone timeline, scores it 0–10 and sends it as a `day_report` intervention; see the root README for the formula.
- **Workers** — closing expired windows (~5 min, pending → ignored with empty evidence), resending unsent interventions, retention (dialog 30 days / last 200, inbox 90 days, device events `BOT_DEVICE_EVENTS_RETENTION_DAYS`), outbox relay → `bot.events`.
- **Intervention texts** — a request to the agent via `bot.agent-requests` {correlation_id, kind, context}; the answer `bot.agent-responses` {text, tone} → sent to `bot.tg-outgoing`; the `bot.tg-sent` confirmation stores telegram_message_id and emits intervention.sent.

## REST API

Public (`/api/v1`):
- `GET /healthz`
- `GET /api/v1/profiles/{chat_id}` — profile
- `PATCH /api/v1/profiles/{chat_id}` — partial update (timezone, morning_plan_min, evening_review_min, day_report_min (null — global default), quiet_start_min+quiet_end_min as a pair, free_ping_daily_budget, default_tone, persona, paused_until)
- `GET /api/v1/interventions?chat_id=&limit=` — list of interventions

Ingest (`/ingest/v1`, bearer `BOT_PHONE_INGEST_TOKEN`):
- `POST /phone-usage` — CloudEvent `phone.usage.snapshot` (202, goes to `phone.events`) or `phone.activity.events` (200 {status: stored, received, stored, duplicates, skipped}; 503 when the database write fails)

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
- `GET /day-report/{chat_id}?date=YYYY-MM-DD` — day report preview {report, text, message} without sending anything

Errors: `{"error":{"code":"...","message":"..."}}`.

## Run

```
go run ./cmd/core-service
```

Configuration is env with the BOT_ prefix (see the root README). Matcher, timeline and report tests — `go test ./internal/core/...`.
