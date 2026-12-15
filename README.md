# motivation-bot — Telegram motivation bot with a ReAct agent

A Telegram bot that helps finish tasks: a morning plan, an evening review, deadline reminders, praise for done work, free pings within a daily budget and a nightly day report with an objective productivity score. It is part of the activization ecosystem (tasks + pomodoro + bot); services talk over Kafka with CloudEvents 1.0.

The "hybrid" concept: core-service creates the guaranteed touch points (schedule, deadlines, day report facts), while a ReAct agent writes the content and tone of every message (LLM through an OpenAI-compatible gateway, Vercel AI Gateway by default; the model is set by `BOT_LLM_MODEL`, default and production — thinkingmachines/inkling-2-small).

## Architecture

```
Telegram <—long polling—> telegram-service
                              |  bot.tg-updates / bot.tg-outgoing / bot.tg-sent
                            Kafka
                              |  bot.agent-requests / bot.agent-responses
core-service (8083, PG 5435) <—> agent-service (ReAct, LLM gateway, MCP)
        ^  tasks.events / pomodoro.events            |
        |                                            v
   tasks REST (8081)                    tasks MCP (8081/mcp), pomodoro MCP (8082/mcp)
```

- **cmd/telegram-service** — Telegram ⇄ Kafka bridge (long polling via github.com/go-telegram/bot).
- **cmd/core-service** — the only owner of the bot database (PostgreSQL 5435): profiles, interventions, event inbox, dialog, agent memory, outbox, phone device events; scheduler, activation matcher, workers, day report.
- **cmd/agent-service** — the ReAct agent: dialog with the user, intervention texts and the review of its own messages; tools are internal (core REST, sport, nutrition, body, goals, knowledge) plus MCP clients for tasks/pomodoro.
- **cmd/chat-service** (8084) — the bot's own chat next to Telegram: one dialog for both, plus read-only threads that show the background work live, with every model call, tool, skill, token and cost. Serves the web UI from `chat-desktop/frontend`.
- **chat-desktop/** — the same chat as a Windows app (Wails, separate go.mod); **android/** — the same chat as an Android app.

One go.mod (except chat-desktop), shared packages live in `internal/` (config, logger, kafkax, cloudevents, contracts, bootstrap).

## Structure

```
motivation-bot/
├── cmd/
│   ├── core-service/      main + Dockerfile + README
│   ├── agent-service/     main + Dockerfile + README
│   ├── telegram-service/  main + Dockerfile + README
│   ├── chat-service/      main + Dockerfile
│   └── agent-scenarios/   dialog scenarios with the real model
├── internal/
│   ├── agent/             openrouter, prompts, skills, react, verify, trace, tools (core+MCP), coreclient, run, scenario
│   ├── core/              models, logic (pure business logic), forms, app, handler, tasksclient, pomoclient
│   ├── chat/              HTTP API, live events and pages of the chat
│   ├── bootstrap/         retrying connections to Kafka/PG
│   ├── cloudevents/       CloudEvents 1.0 envelope
│   ├── config/            viper + .env, prefix BOT_
│   ├── contracts/         internal topic messages
│   ├── kafkax/            producer/consumer (IBM/sarama) + topic names
│   ├── logger/            zap
│   └── texts/             shared fallback texts for core and agent
├── migrations/            SQL migrations of the bot database (golang-migrate)
├── migrations_sqlite/     the same schema on SQLite for tests and dialog scenarios
├── knowledge/             study based notes on training, protein, deficit, food and supplements, with sources
├── chat-desktop/          chat UI (React), Windows app (Wails), Playwright tests (uitest)
├── android/               chat for Android
├── prompts/               agent prompts (*.md, hot reload without rebuild) and skills (prompts/skills)
├── embed.go               go:embed of prompts, skills and knowledge
├── docker-compose.yml     postgres 5435 + the services (chat-service in the profile `chat`)
└── .env                   secrets (not in git), template — .env.example
```

The bot is single-user by design: one database, one owner; chat profiles exist to keep the model clean, praise is sent to every profile.

## Getting started

Secrets: copy `.env.example` to `.env` and fill `TELEGRAM_BOT_TOKEN`, `OPENROUTER_API_KEY`.

Create the shared ecosystem docker network once (compose files declare it as external):

```
docker network create ecosystem
```

Start the shared ecosystem Kafka first (from the ecosystem root):

```
cd infra && docker compose up -d
```

Then the bot:

```
docker compose up -d --build
```

Locally without Docker (Kafka 9092 and PostgreSQL 5435 must be running):

```
go run ./cmd/core-service
go run ./cmd/agent-service
go run ./cmd/telegram-service
```

## Tests

```
go test ./...
go vet ./...
```

Pure logic (activation matcher, schedule, phone timeline, day report metrics and score) is covered by table-driven tests in `internal/core/logic`; `internal/core/app` and `internal/sqlitemigrate` run end-to-end checks on a temporary SQLite database; the agent pipeline is tested with a mock LLM in `internal/agent/...`.

### Dialog scenarios

`internal/agent/scenario` holds 46 Russian conversations (add, move, delete and mark tasks, what's on today,
pomodoro start, pause and settings, day report, a service being down) that drive the real agent loop against
throwaway copies of the tasks backend and the pomodoro uitest-server, then check the tool calls, the resulting
state and the reply. Nothing real is touched: both services get temporary SQLite databases.

With the real model (reads `OPENROUTER_API_KEY`, `OPENROUTER_BASE_URL`, `LLM_MODEL` from the environment):

```
go run ./cmd/agent-scenarios -tasks-src ../task-planner -pomodoro-src ../pomodoro
go run ./cmd/agent-scenarios -only "<part of a name>"   # a subset
go run ./cmd/agent-scenarios -model some/other-model
```

`-ideal` replays the scripted model instead, which checks the harness and the tools without a key; the same run
is `SCENARIO_TASKS_SRC=../task-planner SCENARIO_POMODORO_SRC=../pomodoro go test ./internal/agent/scenario`.

## Release to the VM

`deploy\vm-release.ps1` (on the laptop) builds linux binaries of core, agent, telegram and chat plus the scenario
runner, uploads them with prompts and migrations to `~/bot-release` on the VM and runs the read-only
`diagnose.sh` there. `bash ~/bot-release/release.sh` then rolls the four containers to it, keeping the running
images as `:pre-<version>` and restoring them if a container does not come up. `bash ~/bot-release/scenarios.sh`
plays the dialog scenarios in a throwaway container from the agent's image, in the agent's network and with its
environment, so the model is reached exactly as the live bot reaches it. It first asks the model one question and
stops with the real error if that fails, prints the reason of each failed scenario at once, stops after five
failures, and runs in the background with its log in `~/bot-release/scenarios.log` (`--wait` runs it in the
foreground).

## Configuration (env, prefix BOT_, on top of .env)

| Variable | Default | Meaning |
|---|---|---|
| TELEGRAM_BOT_TOKEN | — | BotFather token (no BOT_ prefix) |
| OPENROUTER_API_KEY | — | key of the LLM gateway, a Vercel AI Gateway key by default (no BOT_ prefix; the name is historical) |
| BOT_OPENROUTER_BASE_URL | https://ai-gateway.vercel.sh/v1 | OpenAI-compatible chat API (Vercel AI Gateway, OpenRouter or another gateway) |
| BOT_LLM_MODEL | thinkingmachines/inkling-2-small | agent model, in the id format of the gateway |
| BOT_HTTP_PORT | 8083 | core REST port |
| BOT_DB_HOST/PORT/USER/PASSWORD/NAME | localhost/5435/bot/bot/bot | PostgreSQL |
| BOT_KAFKA_BROKERS | localhost:9094 | comma-separated brokers |
| BOT_CORE_URL | http://localhost:8083 | core URL for the agent |
| BOT_TASKS_URL / BOT_POMODORO_URL | :8081 / :8082 | REST of the sibling projects |
| BOT_TASKS_MCP_URL / BOT_POMODORO_MCP_URL | …/mcp | MCP endpoints |
| BOT_DEFAULT_TIMEZONE | Europe/Moscow | timezone of new profiles |
| BOT_LLM_TIMEOUT_SECONDS | 90 | timeout of one LLM call |
| BOT_LLM_VISION_MODEL | meta/muse-ember | model that reads photos |
| BOT_LLM_FALLBACK_MODEL | meta/muse-ember | answers while `BOT_LLM_MODEL` is over the rate limit of the gateway |
| BOT_LLM_MAX_TOKENS | 8192 | answer cap per LLM call; without it a gateway may reserve the model maximum against the key limit and answer 402 |
| BOT_LLM_REASONING_EFFORT | low | sent as the gateway's `reasoning.effort`. An answer returned only as `reasoning` with an empty `content` is still used, but thoughts cut off by the token limit never are: the request is repeated with less thinking |
| BOT_REACT_MAX_ITERATIONS | 8 | ReAct loop iteration limit |
| BOT_SCHEDULER_SECONDS | 60 | scheduler tick |
| BOT_DEADLINE_POLL_SECONDS | 900 | tasks deadline polling |
| BOT_WINDOW_WORKER_SECONDS | 300 | closing expired answer windows |
| BOT_OUTBOX_RELAY_SECONDS | 5 | outbox → bot.events relay |
| BOT_PROMPT_DIR | prompts | agent prompt directory |
| BOT_MIGRATIONS_DIR | migrations | migration directory |
| BOT_PHONE_INGEST_TOKEN | — | bearer token for phone ingest; empty — no check |
| BOT_DISTRACTION_MINUTES | 15 | minutes in a distracting app before a nudge |
| BOT_DISTRACTION_COOLDOWN_MINUTES | 60 | pause between distraction nudges |
| BOT_PHONE_OPEN_INTERVAL_MINUTES | 15 | cap for a phone interval without a closing event (app or screen left "open") |
| BOT_PHONE_APP_SILENT_MINUTES | 60 | the phone app counts as silent after this long without a `phone.app.heartbeat`; the user is warned once, and again when it is back; 0 turns the warning off |
| BOT_DEVICE_EVENTS_RETENTION_DAYS | 90 | how long raw phone events are kept |
| BOT_DAY_REPORT_ENABLED | true | nightly day report on/off |
| BOT_DAY_REPORT_MINUTES | 1320 | day report time in minutes from local midnight (22:00); a profile can override it with `day_report_min` |
| BOT_DAY_REPORT_TARGET_MINUTES | 360 | productive minutes that give the full "volume" part of the score |
| BOT_POMODORO_REPORT_URL | = BOT_POMODORO_URL | base URL of the laptop activity report (`/api/v1/activity/report`), e.g. the pomodoro sync server |
| BOT_POMODORO_REPORT_TOKEN | — | bearer token for that report (the sync server token); empty — no header and no offline activity sent to the pomodoro |
| BOT_SELF_REVIEW_MINUTES | 60 | how often the bot checks its own new messages against the facts; it corrects or deletes the wrong ones |
| BOT_CHAT_PORT | 8084 | chat-service port |
| BOT_CHAT_CHAT_ID | 0 | chat_id of the profile shown in the chat (required by chat-service) |
| BOT_CHAT_TOKEN | — | access key of the chat (required by chat-service) |

## Chat app

`cmd/chat-service` shows the bot from the inside. The dialog is shared with Telegram: a message written here goes the same way through Kafka and its answer stays in the chat without a Telegram notification, while everything the bot writes on its own comes to both.

- **Threads.** "Chat" is the dialog. "Day plan", "Observation", "Sport and nutrition" and "Data" show the background pipelines, one thread per pipeline, read-only.
- **Runs.** Every run of the agent is a card with its duration, calls, tokens and cost. It unfolds into steps: the opened skill, the model call, the tool with its arguments, the check before sending. Each step unfolds into its input, thinking, output and error. Steps appear live.
- **Forms** are the same as in Telegram: checkboxes and buttons, tables for meals.
- **Photos.** The camera button opens the camera inside the app, the shutter puts the shot into the message; a cross removes it. Pictures can also be pasted, dropped or picked.
- **History of mistakes.** A message the bot corrected shows the original, a deleted one stays struck through.
- **Spending** for today and for the month, by model.

HTTP API under `/api` and `/chat/api`, with `Authorization: Bearer <BOT_CHAT_TOKEN>`:

| Route | Meaning |
|---|---|
| `GET /threads`, `GET /usage` | threads with their totals for 30 days; spending |
| `GET /threads/{id}?before&limit` | runs with steps and, for the dialog, messages |
| `GET /events` | server-sent events: `message`, `run`, `step`, `form` |
| `POST /messages` | `{text, attachments}` |
| `POST /attachments`, `GET /attachments/{id}` | a photo up to 16 MB |
| `POST /forms`, `GET /forms/{id}`, `POST /forms/{id}/press` | open a meal or workout form, read it, press a button |

Windows and web:

```powershell
deploy\build-chat.ps1            # frontend, pages of chat-service, Windows app
deploy\build-chat.ps1 -WebOnly   # without the Windows app
```

The Windows app reads `CHAT_API_URL` and `CHAT_TOKEN` from `.env` next to `motivator-chat.exe` or from the environment. The Android app takes `url` and `token` from `android/sync.properties` (not in git) at build time; `deploy\build-android.ps1` builds the APK. UI tests: `cd chat-desktop/uitest && npx playwright test` against `server.mjs`, a stand-in for chat-service.

## Forms, sport, nutrition and goals

The data lives in [task-planner](https://github.com/PaulRychkov/task-planner) (sections Sport, Nutrition and Goals); the bot reads and fills it.

- **After a workout measured by the band** the bot sends one form: which muscle groups were done and in what order, then exercises, sets and working weights, all with buttons in a single message. The same form can be opened from the chat, and a workout told in words is recorded at once and shown filled.
- **Meals** are told in words, sent as a photo or picked from frequent dishes. Every item is looked up in a table of USDA compositions (RU and EN names), the answer is a table with calories, protein, fat, carbohydrates and fiber per item and for the day; vitamins, minerals, salt, flavonoids and the rest are counted too.
- **Goals** are kept with their history, like a memory file: the agent writes down what was decided and changed, the user sees it in the app.
- **Advice** is based on `knowledge/` (summaries of position stands and meta-analyses with links) and, when that is not enough, on a PubMed search; nothing else on the web is used.
- **Questions with buttons** (`ask_choice`, several answers possible) are asked only when the data holds no answer.

Before an answer goes out it is checked once: whether the task is done, every time and number is backed by data and the question is really needed. `internal/agent/verify` makes the list of doubts deterministically.

## Kafka topics

`tasks.events`, `pomodoro.events`, `phone.events` (input, CloudEvents) · `bot.events` (output: intervention.sent, activation.detected) · internal: `bot.tg-updates`, `bot.tg-outgoing`, `bot.tg-sent`, `bot.agent-requests`, `bot.agent-responses`, `bot.chat-events` (live events of the chat). The core consumer group is `bot-core-group`.

## Phone ingest

`POST /ingest/v1/phone-usage` accepts CloudEvents with `source=phone` from the [phone-focus](https://github.com/PaulRychkov/phone-focus) app. Authorization: `Authorization: Bearer <BOT_PHONE_INGEST_TOKEN>`. The body is limited to 4 MB. Three event types share the endpoint.

**`phone.usage.snapshot`** — a periodic usage snapshot. It is published to `phone.events` and reaches the inbox the same way as tasks and pomodoro events; the answer is `202 {"status":"accepted"}`. `internal/core/app/phone.go` then checks the snapshot: when the screen is on, the foreground app is in a distracting category (social, video, games) and the user stays there longer than `BOT_DISTRACTION_MINUTES` in a row (or in total over the window), it creates a `question` intervention with trigger `schedule` and context `reason=distraction`. The agent writes the text with `prompts/intervention.md`. The usual `createIntervention` limits apply: quiet hours, profile pause and the nudge cooldown. The decision is the pure function `logic.EvaluateDistraction` with table-driven tests.

**`phone.activity.events`** — the raw device event log for a full timeline of the day. Core stores it directly in the `device_events` table without Kafka and answers when the rows are written, so the phone can drop the batch only after a 2xx. `subject` is the device id and is used when `data.device_id` is empty.

```json
{
  "device_id": "device-1", "chat_id": 123456789, "timezone": "UTC",
  "from": "2026-12-10T05:00:00Z", "to": "2026-12-10T10:00:00Z",
  "events": [
    {"t": "2026-12-10T06:01:02.345Z", "kind": "app_resumed", "package": "com.google.android.youtube", "label": "YouTube", "category": "video"},
    {"t": "2026-12-10T06:02:00Z", "kind": "media", "package": "com.google.android.youtube", "state": "playing", "title": "Video title", "artist": "Channel", "duration_ms": 600000},
    {"t": "2026-12-10T06:04:00Z", "kind": "unlocked"}
  ]
}
```

- Kinds: `app_resumed`, `app_paused`, `app_stopped`, `screen_on`, `screen_off`, `unlocked`, `locked`, `startup`, `shutdown`, `media` (`state` = playing, paused, stopped, buffering), `sleep`, `workout` and `body`. Fields other than `t, kind, package, label, category, state, title, artist` are kept in the `detail` JSON column.
- Band records: `sleep` and `workout` come from Health Connect (Mi Fitness writes the Mi Band data there) with `t` = start, `end`, `record_id`, `modified_ms`, sleep `stages` (`start`, `end`, `stage` = awake, light, deep, rem, sleeping) and the workout `exercise` type. A record that the band app edits later arrives again with the same `record_id`; ingest deletes the stored row of that kind and record id (within 72 hours before the batch) and stores the new one, so a corrected sleep is never counted twice. Band records do not take part in the phone timeline.
- Body figures: `body` carries the measure in `title` (`weight`, `height`, `fat`, `lean`, `water`, `bone`, `bmr`, `resting_hr`), its `value`, `record_id` and `modified_ms`. A background run groups the figures of one minute and one source into a `body` record of task-planner with that moment and source, so weight and body fat from Mi Fitness reach Sport, Nutrition and Goals.
- Idempotency: the unique key is `(device_id, occurred_at, kind, package, title)` and inserts ignore conflicts, so resending a batch or a backfill never duplicates rows.
- Answer `200 {"status":"stored","received":N,"stored":N,"duplicates":N,"skipped":N}`; events with an unparsable time or empty kind are skipped and counted. Up to 1000 events per batch.
- Errors: `400 bad_event` (no chat_id, bad JSON, batch too large), `401`, `413 too_large`, `503 unavailable` when the database write fails (the phone should retry).
- `to` tells how far the log is complete. Core remembers it per chat (agent note `phone_coverage:<chat_id>`), so an app that is still in the foreground at the end of a batch extends to `to` instead of being cut or stretched forever.
- Raw events are deleted after `BOT_DEVICE_EVENTS_RETENTION_DAYS`.

**`phone.app.heartbeat`** — the phone app's own health, sent after every collection run: app version, trigger, whether collection is on, every permission check (`id`, `title`, `state` = ok, missing, warn or unknown, `detail`, `required`), the last collection and the last delivery per data type, queue size and last error. Core keeps the latest one in the agent note `phone_app:<chat_id>` (no Kafka) and answers `200 {"status":"stored"}`. `GET /internal/v1/phone/app/{chat_id}` returns it with the time it arrived (404 before the first one). On every proactive tick core warns the user in Telegram, through the pure function `logic.PhoneAppNotices`:

- once, when no heartbeat came for `BOT_PHONE_APP_SILENT_MINUTES` (default 60), and once more when the app is back;
- once per newly lost required permission (Health Connect sleep or exercise, usage access, notification listener and so on), again only if it is granted and then lost again;
- an app too old to send heartbeats is judged by its data: the last phone event or covered moment stands in for the heartbeat;
- nothing before the first contact or after the user turned collection off in the app.

The messages are written by core itself, without the agent. Quiet hours and the profile pause hold them back; what was already said is kept in `phone_app_alerts:<chat_id>` only after a message went out. The day report adds a line about the phone app when the app was silent at the end of the window, collection was off or permissions are missing, and the missing phone or band source names the lost permission as the cause.

## Phone timeline

`GET /internal/v1/activity/{chat_id}/phone?date=YYYY-MM-DD` (date defaults to today in the profile timezone) returns the phone day built by the pure function `logic.BuildPhoneTimeline`:

- foreground app intervals: `app_resumed` until the next app, `app_paused`/`app_stopped`, `screen_off`, `locked` or `shutdown`; neighbouring intervals of the same app closer than 5 s are merged;
- screen-on intervals and total, unlock count (`pickups` falls back to screen-ons when the phone sends no unlocks);
- media playback intervals with title and artist;
- totals per app, per category and per media title, distracting seconds.

An interval without a closing event ends at the last event + `BOT_PHONE_OPEN_INTERVAL_MINUTES`, or at the batch coverage when that is later. Events are read with a 3-hour margin around the day, so intervals crossing midnight are clipped correctly.

## Day report

At `day_report_min` of the profile (default `BOT_DAY_REPORT_MINUTES` = 22:00) the bot sends a readable report of the day with an objective score. The 20:00 evening review stays as is.

**Trigger.** The core scheduler ticks every `BOT_SCHEDULER_SECONDS`. When the local time of a profile is past the report minute and there is no `day_report` intervention for that local date yet, core builds the report and creates the intervention. A pre-check plus the partial unique index `(chat_profile_id, kind, local_date)` keep it to one report per day; if core was down at 22:00 the report goes out on the first tick before midnight. Quiet hours and the profile pause apply as for every intervention, so a quiet window covering the report time suppresses it.

**Window and sources.** The day window runs from the profile `morning_plan_min` to the report minute (capped at the current time). Each source is optional; a failing source becomes one line in the missing-sources block and the report is built from the rest.

- tasks: the day's occurrences; fixed-time events (`requires_pomodoro=false`) count as neutral time, or as sport when the title names a workout (gym, training, run, yoga, swim…; commute and preparation titles are excluded) or the event is measured by a band workout. Events are placed by what actually happened: a chain of back-to-back events with a confirmed start (`event_runs`, from the "have you started getting ready?" buttons, a typed yes or the agent) or a matched band workout takes its realized times, so a late start moves the whole chain; an event whose start question got "no" and never "yes" is left out; the rest stay on the plan. When any event moved, the facts get an "actual events" line with each event's times and where they come from (confirmed start, band, shifted after the fact, plan), and the activities list such events at their actual time;
- pomodoro: focus sessions (productive time placed on the clock) and today's plan credit;
- laptop: `GET {BOT_POMODORO_REPORT_URL}/api/v1/activity/report?date=YYYY-MM-DD&tz=<profile timezone>&source=laptop` with `Authorization: Bearer <BOT_POMODORO_REPORT_TOKEN>`; activity totals, the optional `timeline` array (`start`, `end`, `kind` = useful, remote, rest, inactive_screen or unknown, `activity`, `app`, `title`, `session_id`) and the optional `browser` section (visits, cleaned YouTube titles, time by domain). Missing fields, errors and timeouts are tolerated;
- band: the night sleep (the longest sleep record ending on the report date before 15:00) and the workouts from local midnight to the end of the window, read from the `sleep` and `workout` phone events starting 24 hours before the window;
- phone: the timeline above; when it is missing for the day, or covers less than half of the app time of the last `phone.usage.snapshot` of that local day (taken before the end of the window), the snapshot's `today` totals fill the gap — app time beyond the timeline, unlocks and app time as screen time. Snapshot totals count from local midnight and carry no times, so the report says that phone time is not placed by hour.

**Minute classification.** The window is split into minutes and every source paints its spans: focus sessions as productive only outside the time the laptop `timeline` covers (inside it the timeline is the minute-accurate record, and a session drawn from its start would paint its pauses as work), phone apps of distracting categories as distraction and other apps as neutral, task events as neutral or sport, band sleep as neutral and band workouts as sport. Laptop `timeline` spans are painted too: useful and remote as productive, unplanned (useful work outside the plan) and inactive_screen as neutral, rest as distraction when its activity category is entertainment video, games, social, news or shopping and as neutral otherwise; unknown spans are skipped. A minute takes the highest-priority class that covers at least 30 s of it (distraction > productive > sport > neutral); if none does but the minute is covered for 30 s in total, it takes the dominant class; otherwise it stays "no data".

Totals without times are then moved into the remaining minutes, so the classes always add up to the window. Phone snapshot distraction (video, games, social) goes first and takes "no data" minutes, then neutral ones. Without a laptop timeline the laptop day totals follow: useful and remote work beyond the minutes already placed as productive becomes productive, rest activities in the distracting categories become distraction, the remaining rest becomes neutral. Neutral phone snapshot time comes last. Moved minutes are reported as an "of which … from the phone summary / on the laptop" note and do not appear in the hourly timeline. The longest focus is the longest run of productive minutes where gaps of up to 2 minutes are bridged and any distraction breaks the run.

**Score from 0 to 10.**

- volume, up to 4.5: `4.5 × min(productive / BOT_DAY_REPORT_TARGET_MINUTES, 1)`;
- focus, up to 1.5: `1.5 × min(longest focus / 90 min, 1)`;
- balance, up to 2: `2 × productive / (productive + distraction) × coverage`, where coverage is the share of the window with data; zero when both are zero, and zero when there is no phone data at all, because distraction is then not measured and the report says so instead of showing 0;
- sport, up to 1: `min(sport / 60 min, 1)`; a band workout before the window start still counts;
- plan, up to 1: the average of today's pomodoro credit / planned pomodoros and the completion of effort tasks;
- phone penalty, down to −0.5: `−0.5 × min((pickups − 50) / 100, 1)` when there are more than 50 pickups.

The sum is clamped to 0–10 and rounded to 0.1. Plan completion is worth at most one point, so a day that only ticks the plan without measured work scores below 2, while missing data counts as zero rather than as work and is shown as "no data" time. The report text lists every part in the score breakdown line.

**Preliminary score.** The score is marked "preliminary score: N% data" in the title when more than 25% of the window has no data, or when the phone or the laptop source is missing; N is the share of the window classified from measured data. Missing time is never counted as work or as rest.

**Text.** Core renders the facts deterministically: the title with the score, time by class, focus and phone lines, the band sleep (times, length, deep, REM and awake minutes) and workouts, the plan line, activities by time (descending, entries with the same normalized name and class merged; unclassified laptop time is shown as "laptop: unclassified"), an hour-by-hour timeline, YouTube, games and social titles, the score breakdown and missing sources, then deterministic "Good / Bad / Tomorrow" lines. That text is the intervention body. agent-service with `prompts/day_report.md` (model `BOT_LLM_MODEL`) writes only a one-line justification of the score and the "Good / Bad / Tomorrow" lines from the given numbers; the facts block is always inserted by code, never written by the LLM. If the LLM fails or answers nothing, the deterministic text goes out; if the agent does not answer at all, the resend worker delivers the stored body. The message is kept under Telegram's 4096-character limit by trimming the facts, never the conclusions.

**Preview.** `GET /internal/v1/day-report/{chat_id}?date=YYYY-MM-DD` builds the same report without creating an intervention and returns `{"report": {...metrics...}, "text": {"title","justification","facts_text","insights_text"}, "message": "..."}`.

## Key rules (docs/data-model.md §4)

- Activation matching is strictly by payload (task_id/date for tasks, task{source,external_id} for pomodoro); all 9 rules are covered by table-driven tests in `internal/core/logic`.
- `plan.committed` activates morning_plan when `committed_by=app` or when the commit follows an explicit user reply: a Telegram reply to the intervention message links the reply to it (`dialog_messages.intervention_id`).
- The inbox is at-least-once: on a processing error the event stays open and goes to a delayed retry (attempts / last_error / next_attempt_at); the external event consumer does not commit the offset when the insert fails.
- Scheduler anti-duplication — partial UNIQUE (chat_profile_id, kind, local_date) for morning_plan, evening_review and day_report plus a pre-check.
- The free_ping budget is a count() of interventions over the profile's local day; praise and question are outside the budget; free_ping/question are started by the agent with the send_ping tool (POST /internal/v1/interventions).
- Quiet hours support an interval across midnight; paused_until stops every touch.
- Windows: pending → ignored with empty evidence (worker every ~5 min); refused/rescheduled are set only by the agent.
- A message Telegram does not take because of the network, the proxy, a 5xx or a 429 is sent again for up to 15 minutes, and an interrupted one is picked up after a restart; a refusal (blocked bot, bad request) is logged and dropped.
- Retention: dialog 30 days (the last 200 messages always stay), inbox 90 days, phone device events `BOT_DEVICE_EVENTS_RETENTION_DAYS`.

## Day snapshot and task understanding

`GET /internal/v1/day/{chat_id}` returns a compact snapshot of the day in the profile timezone: the day's tasks from tasks and the pomodoro plan summary from pomodoro (total slots, done, credited with fractional early pomodoros, slots per task). Every task has a kind:

- `event` — fixed time, `requires_pomodoro=false` (preparation, gym, commute, lunch): just a schedule;
- `window` — fixed time with pomodoros ("Work"): part of the window's pomodoros belongs to it;
- `effort` — a volume task by `effort_minutes`, with progress in focus minutes.

Next to it are the `reschedulable` flag and the repeat kind. The snapshot is built by `logic.BuildDayTasks` and `logic.SummarizePomodoroPlan` and assembled by `app.DaySnapshot`.

The snapshot also says what really happened (`facts`: the night sleep, band workouts, real times of events), which data is missing and why (`data_status`: laptop, phone, sleep) and until when work reminders are muted, so the agent names the missing source instead of guessing.

Three places use it. The agent adds it to the system prompt of every dialog as the "Today" section, so "what is left for me" is answered from live data instead of guesses. The morning plan gets it in `context.day`. The evening review gets it without events, so the gym and lunch do not end up in the review.

Rules enforced by code, not only by the prompt:

- an event without pomodoros gets one "starting soon" reminder, without "starting now" and without "pomodoro not started"; if any other timed task is still running at that minute (preparation → gym → commute, or lunch inside the 10:00–19:00 work window), the reminder is not sent, so only the start of a block is announced;
- there is no "overdue occurrence" reminder for timed tasks: they are covered by the start reminders above, and an event that simply happens by the clock is never reported as overdue;
- the "no pomodoros for a while", "stuck in the phone" and "resting at the laptop" nudges stay silent while an event without pomodoros is running; being offline then (commute, gym, lunch) is normal, so the "no pomodoros for a while" gap counts from the end of the last such event, not from the morning plan;
- the "no pomodoros for a while" and "stuck in the phone" nudges also stay silent while the laptop tracker reports planned work, remote work or useful work outside the plan (`kind` `useful`, `remote` or `unplanned`: mail, chats, calls, popular science); only rest counts as rest;
- the "no pomodoros for a while" nudge is not sent when neither the laptop nor the phone reports anything: no data is not idleness;
- `muted_until` in the profile holds back the work nudges and "pomodoro not started"; questions about the start of an event and meeting reminders still come;
- every reminder and nudge has a deterministic text built from its facts (task title and time, minutes of rest or distraction, apps, the day's open tasks); it goes out when the LLM fails, so a message never says "a task" without naming it;
- `BOT_MEETING_MAX_DURATION_MINUTES` on the server is raised to 600, otherwise the 10:00–19:00 work window would fall out of reminders.

**Real times of events.** The plan is nominal: an event can happen at any time. `event_runs` keeps what the user said (the "started" button or his own words through the agent tool `report_event`: start, end, or that the event did not happen), and a time he names replaces the one recorded before. `logic.RealizeEvents` joins these facts with the band workouts and moves the neighbours of a chain (preparation → gym → commute) along; an event that did not happen is left out, and so is the rest of a chain whose start the user denied.

**Offline activity in the pomodoro.** Every five minutes core turns the realized offline events and the band workouts of the last seven days into segments (a phone that was silent for days brings its workouts late) (`logic.OfflineSegments`, never overlapping, the better known source wins) and sends them to the pomodoro sync server with `PUT /api/v1/activity/offline`, source `bot:<chat_id>`, only when the day changed since the last delivery (`offline_sync:<chat_id>` note). That is how the gym shows up there as useful activity and the road as activity outside the plan. The day report asks for the laptop's own segments only, so nothing is counted twice.

**Rest at the laptop.** Every proactive tick core asks for `GET /api/v1/activity/status`: first the live laptop pomodoro (`BOT_POMODORO_URL`), and when it is unreachable or not tracking, the pomodoro sync server (`BOT_POMODORO_REPORT_URL` with the day report token), which derives the same status from the activity segments the laptop writes every minute. When the tracker reports `kind=rest` for at least `BOT_LAPTOP_REST_NUDGE_MINUTES` (90) since `rest_since`, between the morning plan and the evening review of the profile, outside the phone rest window and outside events without pomodoros, and the pomodoro is not in a break, core sends a `question` with reason `laptop_rest` ("25 min of rest at the laptop (entertainment video: «…»). Planned: «…». Time to work — start a pomodoro."). The next one comes no earlier than `BOT_LAPTOP_REST_COOLDOWN_MINUTES` (240) later, and it also delays the other work nudges.

The prompts forbid suggesting to move tasks with `reschedulable=false`: a daily task comes back tomorrow by itself, only repeats and one-off tasks can be moved. The tasks backend keeps the same rule: `reschedule-missed` does nothing for a non-reschedulable task.
