# motivation-bot — Telegram motivation bot with a ReAct agent

A Telegram bot that helps finish tasks: a morning plan, deadline reminders, praise for done work, free pings within a daily budget and a nightly day report that says what decided the day. It is part of the activization ecosystem (tasks + pomodoro + bot); services talk over Kafka with CloudEvents 1.0.

The "hybrid" concept: core-service creates the guaranteed touch points (schedule, deadlines, day report facts), while a ReAct agent writes the content and tone of every message (LLM through an OpenAI-compatible gateway, Vercel AI Gateway by default; the model is set by `BOT_LLM_MODEL`, default and production — zai/glm-5.3; zai/glm-5.3-flash reads the photos and takes the reading subtasks the main model hands to it; both are covered by the Vercel Token Pass).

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
- **cmd/agent-service** — the ReAct agent: dialog with the user behind an order gate (see [Order gate](#order-gate)), intervention texts and the review of its own messages; tools are internal (core REST, sport, nutrition, body, goals, knowledge) plus MCP clients for tasks/pomodoro.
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
│   └── agent-eval/        dialog stand: cases played through the real bot on a copy of its data
├── internal/
│   ├── agent/             openrouter, prompts, skills, react, gate, appraise, brand, helper, pace, verify, talk, transcript, worklog, trace, tools (core+MCP), coreclient, run
│   ├── core/              models, logic (pure business logic), forms, app, handler, tasksclient, pomoclient
│   ├── chat/              HTTP API, live events and pages of the chat
│   ├── bootstrap/         retrying connections to Kafka/PG
│   ├── cloudevents/       CloudEvents 1.0 envelope
│   ├── config/            viper + .env, prefix BOT_
│   ├── contracts/         internal topic messages
│   ├── kafkax/            producer/consumer (IBM/sarama) + topic names
│   ├── logger/            zap
│   ├── portion/           words about amounts, food tables, photo readings, the state of an estimate
│   └── texts/             shared fallback texts for core and agent
├── migrations/            SQL migrations of the bot database (golang-migrate)
├── migrations_sqlite/     the same schema on SQLite for tests and the dialog stand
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

`cmd/agent-eval` plays conversations through the real bot on a copy of its data and writes down everything it said
and did. It assembles core and the agent the way the two services do, joined by an in-memory bus, on a SQLite copy of
the bot database, next to a real tasks backend and a pomodoro stand server. Every case starts from a clean copy, so
the live databases, Kafka and containers are never written to. All processes of a case see the same shifted "now":
they are built with a `go build -overlay` patch of `time.Now`, monotonic clocks stay untouched.

A case file is a JSON list:

```json
[{"id": "food-1", "category": "food_log", "at": "2026-01-15 19:40",
  "turns": [{"say": "half a can of tuna and pasta", "photos": ["label.jpg"]}, {"say": "how much protein was that"}],
  "want": ["reads the label on the photo"], "never": ["records the whole can"]}]
```

`at` sets "now" of the case and defaults to the moment of the snapshot; an earlier one trims the copy to that moment.
`want` and `never` are printed for the reviewer, the stand does not judge.

The launcher runs on the laptop: it builds on the build machine, delivers to the run machine, plays the cases there in
a container of the agent's image with the model and key of the live agent, and fetches the results.

```
export EVAL_BASE=<directory with world/, cases/, photos/> EVAL_VM=<ssh host of the run machine>
cmd/agent-eval/scripts/eval.sh -category food_log,talk           # all cases of these categories or files
cmd/agent-eval/scripts/eval.sh -id food-1,dates* --name mine -budget 0.05
cmd/agent-eval/scripts/eval.sh -dry                              # no model: checks the stand itself
```

`EVAL_PC` is the build machine (`pc`), `EVAL_SSH_OPTS` adds ssh options for the run machine, `EVAL_TASKS_SRC` and
`EVAL_POMODORO_SRC` default to `../task-planner/backend` and `../pomodoro`. `scripts/snapshot.sh "YYYY-MM-DD HH:MM"`
makes `world/` from the live databases, which it only reads, and `scripts/facts.py <world> <facts.md>` lists what is
in it, to check answers against. The snapshot, the cases and the results are personal data and stay outside the
repository.

A run writes `runs/<name>/results.jsonl` with one line per case (messages with cards, edits and deletions, tool calls
with arguments and answers, drafts the check held back, orders, changed rows, time, tokens, cost), the same as text in
`text/<id>.txt` and `read-<case file>.txt`, and `summary.json`. Running the same name again plays only what has not
finished, `--fresh` starts over. A run stops at `-budget` of the Token Pass and keeps `-reserve` and a part of the
5 hour window for the live bot.

Not covered: proactive messages and the day report (core schedulers are not started), events of tasks and pomodoro
back to core, button presses and the Telegram channel (turns arrive from the app). A case with an earlier `at` cuts
the snapshot by time, later edits of records, notes and settings stay. Web search goes to the live internet.

## Release to the VM

`deploy\vm-release.ps1` (on the laptop) builds linux binaries of core, agent, telegram and chat, uploads them with
prompts and migrations to `~/bot-release` on the VM and runs the read-only `diagnose.sh` there. `bash
~/bot-release/release.sh` then rolls the four containers to it, keeping the running images as `:pre-<version>` and
restoring them if a container does not come up. Every image is one shared runtime layer plus the binary, and the
last five previous images are kept. The running version is written to `.released` next to the compose file.
`-SshConfig <file>` reaches the VM without an entry in `~/.ssh/config`. Before a release the dialog stand plays the
cases with the real model, see [Dialog scenarios](#dialog-scenarios).

## Configuration (env, prefix BOT_, on top of .env)

| Variable | Default | Meaning |
|---|---|---|
| TELEGRAM_BOT_TOKEN | — | BotFather token (no BOT_ prefix) |
| OPENROUTER_API_KEY | — | key of the LLM gateway, a Vercel AI Gateway key by default (no BOT_ prefix; the name is historical) |
| BOT_OPENROUTER_BASE_URL | https://ai-gateway.vercel.sh/v1 | OpenAI-compatible chat API (Vercel AI Gateway, OpenRouter or another gateway) |
| BOT_LLM_MODEL | zai/glm-5.3 | agent model, in the id format of the gateway |
| BOT_HTTP_PORT | 8083 | core REST port |
| BOT_DB_HOST/PORT/USER/PASSWORD/NAME | localhost/5435/bot/bot/bot | PostgreSQL |
| BOT_KAFKA_BROKERS | localhost:9094 | comma-separated brokers |
| BOT_CORE_URL | http://localhost:8083 | core URL for the agent |
| BOT_TASKS_URL / BOT_POMODORO_URL | :8081 / :8082 | REST of the sibling projects |
| BOT_TASKS_MCP_URL / BOT_POMODORO_MCP_URL | …/mcp | MCP endpoints |
| BOT_DEFAULT_TIMEZONE | Europe/Moscow | timezone of new profiles |
| BOT_LLM_TIMEOUT_SECONDS | 90 | timeout of one LLM call |
| BOT_LLM_VISION_MODEL | zai/glm-5.3-flash | model that reads photos |
| BOT_LLM_FALLBACK_MODEL | (empty) | optional; when set, takes turns with `BOT_LLM_MODEL` in the dialog: either one answers while the other is over the rate limit or closed for the region |
| BOT_LLM_CHECK_MODEL | = BOT_LLM_MODEL | model that judges whether the answer fulfils the user's request before it is sent |
| BOT_LLM_MAX_TOKENS | 8192 | answer cap per LLM call; without it a gateway may reserve the model maximum against the key limit and answer 402 |
| BOT_LLM_REASONING_EFFORT | low | sent as the gateway's `reasoning.effort`. An answer returned only as `reasoning` with an empty `content` is still used, but thoughts cut off by the token limit never are: the request is repeated with less thinking |
| BOT_REACT_MAX_ITERATIONS | 8 | ReAct loop iteration limit |
| BOT_LLM_HELPER_MODEL | zai/glm-5.3-flash | model of the helper (`delegate` tool); empty turns the helper off |
| BOT_HELPER_MAX_STEPS | 4 | tool steps of one delegated subtask |
| BOT_HELPER_TIMEOUT_SECONDS | 75 | time of one delegated subtask; shorter when the turn is running out |
| BOT_HELPER_MAX_TOKENS | 4096 | answer cap of one helper call |
| BOT_HELPER_TOKEN_BUDGET | 40000 | tokens of one subtask after which the helper has to answer with what it has |
| BOT_HELPER_CALLS | 3 | subtasks per attempt to answer a message |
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
| BOT_STUDY_URL | — | base URL of the study server of the learning repo (`/api/v1/brief`); empty — no study line in the day report and no `study_overview` tool |
| BOT_STUDY_TOKEN | — | bearer token of the study server |
| BOT_SELF_REVIEW_MINUTES | 60 | how often the bot checks its own new messages against the facts; it corrects or deletes the wrong ones |
| BOT_CHAT_PORT | 8084 | chat-service port |
| BOT_CHAT_CHAT_ID | 0 | chat_id of the profile shown in the chat (required by chat-service) |
| BOT_CHAT_TOKEN | — | access key of the chat (required by chat-service) |

## Chat app

`cmd/chat-service` shows the bot from the inside. The dialog is shared with Telegram: a message written here goes the same way through Kafka and its answer stays in the chat without a Telegram notification, while everything the bot writes on its own comes to both.

- **Threads.** "Chat" is the dialog. "Day plan", "Observation", "Sport and nutrition" and "Data" show the background pipelines, one thread per pipeline, read-only.
- **Runs.** Every run of the agent is a card with its duration, calls, tokens and cost. It unfolds into steps: the opened skill, the model call, the tool with its arguments, the ruling of the order gate. A run whose answer was not let through says why and when the next attempt is. Each step unfolds into its input, thinking, output and error. Steps appear live.
- **Forms** are the same as in Telegram: checkboxes and buttons, tables for meals.
- **Photos.** The camera button opens the camera inside the app. It stays open: every shot joins the strip under the viewfinder with its number, a tap removes one, "Done" puts all of them into the message. Pictures can also be pasted, dropped or picked.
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

The Windows app reads `CHAT_API_URL` and `CHAT_TOKEN` from `.env` next to `motivator-chat.exe` or from the environment. The Android app takes `url`, `token`, `ingest_token` (the phone ingest token of core-service) and `chat_id` from `android/sync.properties` (not in git) at build time, and `ingest_url` when the ingest host differs from the chat host; `deploy\build-android.ps1` builds the APK.

The Android app also sends the phone data every time it is opened: screen time and app events (needs "usage access"), sleep, workouts with pulse and calories, and body figures from Health Connect. It shares the reading code with [phone-focus](https://github.com/PaulRychkov/phone-focus) (`android/collect`) and its Go library (`android/app/libs/focus.aar`), so that repository must lie next to this one and have the library built. The device id and record ids match the ones of Focus, so nothing is stored twice. UI tests: `cd chat-desktop/uitest && npx playwright test` against `server.mjs`, a stand-in for chat-service.

## Forms, sport, nutrition and goals

The data lives in [task-planner](https://github.com/PaulRychkov/task-planner) (sections Sport, Nutrition and Goals); the bot reads and fills it.

- **After a workout measured by the band** the bot sends one form: which muscle groups were done and in what order, then exercises, sets and working weights, all with buttons in a single message. The same form can be opened from the chat, and a workout told in words is recorded at once and shown filled.
- **Meals** are told in words, sent as a photo or picked from frequent dishes. The composition of an item comes from a base of canteen and cafe dishes and from a table of USDA foods (RU and EN names), the answer is a table with calories, protein, fat, carbohydrates and fiber per item and for the day; vitamins, minerals, salt, flavonoids and the rest are counted too. A list of everything eaten in a day, also of a past day, is one record on that day, and the same list told again corrects it, but only when it fits: the same kind of meal (or none named), the whole day against the whole day, a single meal within two hours of the recorded one; otherwise it is a new record. The title that the bot made from the items is made again after a correction, a title the user typed stays. A time told after midnight that is still ahead of the clock ("had supper at 23:00" at half past midnight) belongs to the previous day. "Today" and "yesterday" follow the lived day, not the calendar: until the user has slept, the day that was going on goes on after midnight too, and core tells the agent when it began (`started_at` of the day snapshot).
- **A nutritionist weighs the meal, the code checks the figures** (`internal/agent/appraise`, `prompts/appraise.md`). The dialog model only splits the words of the user into rows. The appraiser then gets the whole meal at once: the messages of the last 40 hours, the rows with the words about their amount, the pages of named brands, earlier estimates of the same dish and the weights read from a photo. For every row it gives the weight with a range, energy, protein, fat, carbohydrates and fiber per 100 g and one phrase why. Three opinions are asked in parallel and the middle one is taken row by row, because single answers of a model differ up to five times on a vague row; two are enough when the third is late. The code checks every opinion and sends the faults back once: grams, millilitres, calories or grams of protein that the user named are kept exactly, energy must fit protein, fat and carbohydrates, nothing holds more than 100 g of nutrients per 100 g, a photo keeps its limits. What the model does not correct, the code settles itself. The same dish told in the same words is not appraised again: the code repeats the last appraised or corrected figures, and when only the weight he names differs, their composition; other words about the amount, other notes or a new page of the product call for a new appraisal. Vitamins, minerals and the rest come from the food tables, scaled to the appraised composition.
- **The words are read by code** (`internal/portion`). What the model left out of an amount is read from the message, from the fragment around the item only: the fragment stops at "with", at a comma, at "and" and at the name of another item, so an amount or "without sugar" never moves to the neighbour, and clock times and dates ("at 13:00", "16.12", "12 December") are never taken for quantities. A number that is not in the message is refused. Half-words ("half a jar", "half a litre"), "half of 300 g", number words above ten and "1 1/2" are read as numbers; a teaspoon is not a tablespoon; a bare "0.5" is litres for drinks, soups and kefir, and a millilitre of anything about as heavy as water is written down as a gram, the way labels count it. The tables of usual portions in `internal/portion/data` weigh a meal only when no appraisal was received, and the reply says so.
- **Food on a photo is measured twice.** The vision model names the items and gives its own guess in grams together with the shape and the sizes against known objects (a plate, a fork, a hand); the code turns the shape into a volume and the volume into grams with a density table, then joins both by their uncertainty and widens the range when they differ more than twofold. A weight printed on a pack beats both; a table weight of one piece is used only when at least one of the two agrees with it, so three bits of a tomato are not three tomatoes. On 30 dishes with a known weight the mean error of the mass was 36 % (43 % for the model alone).
- **Named brands are looked up on the web** (`internal/agent/brand`), ordinary food never is: the gate in the code lets a product through only when the user named a brand with a word that is not an ordinary food word. One request of the search tool of the gateway asks about up to three products, several requests go in parallel, and an unreadable answer is asked again; a product is taken when its numbers are printed on the page next to each other or two different sites agree, with the weight of the pack when the page prints it. When the user counted pieces and no page gives the weight of one, a second search asks for it, and a number counts only when the fetched page prints it next to the word for a piece. When he named no weight and the page gives none at all, the same second search asks for the weight of a piece or a pack, and it counts only when a fetched page prints it in grams. The time zone of the profile tells the search whose country to look in first, because one product has another composition abroad, and it is a part of the cache key. A dispute about a record looks its brands up again, and a new page is taken even when the figures move only a little. The product is the one the user named: the cache key and the name in the record follow the user's own spelling, while the brand guessed by the model is only a hint for the search. Only a page that was really fetched counts as a source; a timeout, a 429 or a 5xx on a page is not an answer and is never cached as "not found". The source is kept in the record, findings are cached for 180 days and definite misses for a day. A single page whose numbers grossly contradict the other sites does not win. The lookup has its own deadline in the tool (90 seconds) and is asked once a turn. A brand that was not found is appraised as its ordinary product and the reply says so. One more opinion of the appraiser searches the web by itself, only for rows of a cafe or of a brand without a page and without an earlier record, and its row counts only when it names the page.
- **The list is checked before it is recorded.** Core reads a draft (`POST /internal/v1/meals/:chat_id/draft`) with the other records of the day and the earlier estimates of the same dishes, and refuses what cannot be eaten: nutrients above 100 g per 100 g, a heap of dry powder, more than 300 g of protein or 7000 kcal a day. His words are read a second time by a call that never sees the list (`prompts/meal_words.md`): a phone keyboard turns names into other words, and a model that sees the finished list explains such a word away instead of noticing it. The reading starts as soon as the food skill is opened, marks that the dialog model forgot are filled in from it, and then another call (`prompts/meal_list.md`), in parallel with the appraisal, gives every food he named the number of its row. The code finds the rest: a food without a row is added and appraised at once, a row recorded under the name of another food is replaced, both without another round of the dialog model. A row that he did not name, a merged or a repeated one goes back to the model twice together with the reading, after that the meal is recorded with the doubts named in the reply.
- **A complaint is appraised anew.** `revise_meal` takes what the user said about the record or about its rows: less, more, wrong without a direction, right, a new amount, a weight, a brand, "it was not there". The appraiser reads his words together with the recorded figures and gives the named rows again; the code makes sure that "less" really becomes less. One message does not move a record down and then up: a call that would turn back what the same message already changed passes only when a separate reading of his words (`prompts/meal_ways.md`) finds that direction in them. When he says only that the figures are wrong, a row changes if the new figure differs by more than 30 %: closer figures are the spread of one estimate, not a mistake, and such a row keeps its reason. Figures that came from the tables and were never appraised get a new appraisal without that threshold. The reply lists every row as it was when he wrote the message, as it became and why, also when the change took several calls. A comparison ("as big as four bars") is an amount like any other, and when only the amount is corrected, the recorded composition stays. `log_meal` refuses to overwrite a record when rows would be lost.
- **The day is one list.** A day may hold several food records. Every check of a new or corrected record sees the other records of the same day, and the answer of the tool carries the rows of the whole day with its total, so "add this and write the full list" records only the new food. `meals_of_day` reads the food of any day. A record left without rows is deleted, with a button to bring it back. The room left until the calorie goal is counted by the code and given in grams of carbohydrate and fat, so that advice to eat something more fits into it.
- **Only the user judges.** The code refuses a verdict on a record that he has not seen yet and more than two appraisals of a row for the same message. Nothing is multiplied behind his back: an estimate that he corrected or confirmed is shown to the appraiser as a fact about the same dish, with his words then. The buttons "less", "more" and "right" in the [task planner](https://github.com/PaulRychkov/task-planner) arrive as the event `meal.verdict`.
- **Goals** are kept with their history, like a memory file: the agent writes down what was decided and changed, the user sees it in the app.
- **Advice** is based on `knowledge/` (summaries of position stands and meta-analyses with links) and, when that is not enough, on a PubMed search; nothing else on the web is used.
- **Questions with buttons** (`ask_choice`, several answers possible) are asked only when the data holds no answer.

Before an answer goes out it is checked once: whether the task is done, every time and number is backed by data and the question is really needed. `internal/agent/verify` makes the list of doubts deterministically.

Three more things are decided by code, not by the model:

- **What has been said is not said again** (`internal/agent/talk`). Sentences the bot already wrote in the last two hours, in any word forms and with the same numbers, are cut unless the user asked a question. After "stop asking questions" the questions are cut for a day and the button questions are not offered. Words about tools and inner failures are cut always. When a meal was recorded or corrected, the answer is its one line of figures.
- **Skills are chosen by the model.** The prompt lists each skill with the situation it is for; the model reads the message and opens the one it needs with `open_skill`, its rules and tools appear only then. No code matches words to skills.
- **A failed call may be repeated** up to three times with the same arguments; a successful one is never run twice.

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
- Errors: `400 bad_event` (no chat_id, bad JSON, batch too large), `401`, `413 too_large`, `503 unavailable` for any failure on the bot side, such as a database write or the event queue (the phone keeps the packet and retries).
- `to` tells how far the log is complete. Core remembers it per chat (agent note `phone_coverage:<chat_id>`), so an app that is still in the foreground at the end of a batch extends to `to` instead of being cut or stretched forever.
- Raw events are deleted after `BOT_DEVICE_EVENTS_RETENTION_DAYS`.

**`phone.app.heartbeat`** — the phone app's own health, sent after every collection run: app version, trigger, whether collection is on, every permission check (`id`, `title`, `state` = ok, missing, warn or unknown, `detail`, `required`), the last collection and the last delivery per data type, queue size and last error. Core keeps the latest one in the agent note `phone_app:<chat_id>` (no Kafka) and answers `200 {"status":"stored"}`. `GET /internal/v1/phone/app/{chat_id}` returns it with the time it arrived (404 before the first one). On every proactive tick core warns the user in Telegram, through the pure function `logic.PhoneAppNotices`:

- once, when no heartbeat came for `BOT_PHONE_APP_SILENT_MINUTES` (default 60), and once more when the app is back;
- once per newly lost required permission (Health Connect sleep or exercise, usage access, notification listener and so on), again only if it is granted and then lost again;
- an app too old to send heartbeats is judged by its data: the last phone event or covered moment stands in for the heartbeat;
- nothing before the first contact or after the user turned collection off in the app.

The messages are written by core itself, without the agent. Quiet hours and the profile pause hold them back; what was already said is kept in `phone_app_alerts:<chat_id>` only after a message went out. The day report names the phone app as the reason when the phone or the night sleep is missing from the day.

## Phone timeline

`GET /internal/v1/activity/{chat_id}/phone?date=YYYY-MM-DD` (date defaults to today in the profile timezone) returns the phone day built by the pure function `logic.BuildPhoneTimeline`:

- foreground app intervals: `app_resumed` until the next app, `app_paused`/`app_stopped`, `screen_off`, `locked` or `shutdown`; neighbouring intervals of the same app closer than 5 s are merged;
- screen-on intervals and total, unlock count (`pickups` falls back to screen-ons when the phone sends no unlocks);
- media playback intervals with title and artist;
- totals per app, per category and per media title, distracting seconds.

An interval without a closing event ends at the last event + `BOT_PHONE_OPEN_INTERVAL_MINUTES`, or at the batch coverage when that is later. Events are read with a 3-hour margin around the day, so intervals crossing midnight are clipped correctly.

## Day report

At `day_report_min` of the profile (default `BOT_DAY_REPORT_MINUTES` = 22:00) the bot sends one report of the day: what decided it, the facts, what went well and badly, one step for tomorrow and what the bot could not see. With the report enabled the separate evening review is not sent.

**Trigger.** The core scheduler ticks every `BOT_SCHEDULER_SECONDS`. When the local time of a profile is past the report minute and there is no `day_report` intervention for that local date yet, core builds the report and creates the intervention. A pre-check plus the partial unique index `(chat_profile_id, kind, local_date)` keep it to one report per day. Once the next night arrives from the band, the day has a real end: the report is rebuilt and the sent message is edited.

**Window.** The day starts when the user woke up (`logic.WakeTime`): the end of the night sleep recorded by the band, or the first sign of activity after the longest quiet stretch of the night, or the planned wake-up time when nothing is known. It ends with the start of the next sleep or at the current moment.

**Sources.** Each one is optional; a failing source is named in the "not seen" block and the report is built from the rest.

- tasks: the day's occurrences. Effort tasks count the larger of their own progress and the laptop time of the activity with the same name;
- pomodoro: focus sessions and today's plan credit;
- laptop: `GET {BOT_POMODORO_REPORT_URL}/api/v1/activity/report?date=YYYY-MM-DD&tz=<profile timezone>&source=laptop` with `Authorization: Bearer <BOT_POMODORO_REPORT_TOKEN>`: activity totals, the `timeline` and the optional `browser` section;
- band: night sleep and workouts, read from the `sleep` and `workout` phone events;
- phone: the timeline above, or the last `phone.usage.snapshot` of the day when the timeline covers less than half of its app time;
- nutrition: the day total and targets of the planner;
- study: `GET {BOT_STUDY_URL}/api/v1/brief?date=YYYY-MM-DD` with `Authorization: Bearer <BOT_STUDY_TOKEN>`: minutes, answers, lessons and the study week. It gives one line of facts ("Учёба 25 мин: урок «…», 34 ответа, на этой неделе 3 дня из 5"); a day without study is mentioned only while the week goal is not reached. The time of the phone app `dev.rychkov.study` in the phone timeline is useful time;
- the six previous days, rebuilt by the same code, for comparisons and "N days in a row".

**Events need evidence.** A planned event is never shown as time spent just because it was planned. It happened when its start was confirmed (`event_runs`), the band recorded the workout or it was ticked off. It was missed when the user slept through it, worked at the laptop during it, answered "no", or the band brought no workout although the phone has synced past it. Otherwise its outcome stays unknown and the report does not mention it.

**Minute classification.** Every minute of the window gets one class, by priority: distraction, useful, sport, other, away, no data. The laptop timeline is the minute-accurate record; pomodoro sessions fill only the time it does not cover. "Away" means that both the phone and the laptop are known to have been idle. An idle laptop while the phone is not seen is "no data", never "away" or "neutral". Totals without times (a phone snapshot, a laptop report without a timeline) are moved into the remaining minutes, so the classes always add up to the window.

**Score from 0 to 10.** It is computed from what is known. A part that has no data is left out: the score is `10 × earned / maximum of the counted parts`, so a silent source counts neither for nor against the day. The report names the parts left out (`score_gaps`), says how many of the 10 points were counted (`score_basis`) and for what share of the day there is data.

- volume, up to 4.5: `4.5 × min((useful + unplanned / 2) / BOT_DAY_REPORT_TARGET_MINUTES, 1)`, where unplanned is useful time outside the plan (mail, calls, popular science) that the laptop recorded;
- focus, up to 1.5: `1.5 × min(longest focus / 90 min, 1)`;
- balance, up to 2: `useful / (useful + distraction)`, one point for the laptop and one for the phone; a phone seen for a part of the day weighs that part, a screen that was not seen is left out;
- sport, up to 1: `min(sport / 60 min, 1)`; zero when a workout was missed, or when the band has reported and there was none; left out when nobody can tell;
- plan, up to 1: the average of pomodoro credit / planned pomodoros and the completion of effort tasks; left out when there is no plan;
- phone penalty, down to −0.5 off the result: `−0.5 × min((pickups − 50) / 100, 1)` above 50 pickups.

There is no score only when the work of the day cannot be measured: no pomodoro session and less than an hour of laptop records.

**Conclusions.** `logic.reviewDay` looks for findings: a late rise and the workout it cost, short sleep, distractions and their longest stretch, a long break in the middle of work, stopping early, a slow start, tasks without movement and for how many days, a missed workout, food against the targets, the day against the usual one, a long focus, a finished goal. Each finding is weighed roughly by the minutes it cost or gave. The heaviest becomes the headline, the next ones fill "good" and "bad", and the step for tomorrow comes from the heaviest problem. Everything is computed from the data, no model is involved, so the report cannot contain an invented figure.

**Preview.** `GET /internal/v1/day-report/{chat_id}?date=YYYY-MM-DD` builds the same report without creating an intervention and returns `{"report": {...metrics..., "review": {...}, "blind": [...]}, "message": "..."}`.

## Helper

The main model can hand a reading subtask to a smaller one with the `delegate` tool: condense a long stretch of the journal or the chat, find a record of an earlier day, pick and count lines of a big answer, look at a photo of the current message. `internal/agent/helper` runs it as its own short loop (`prompts/helper.md`) with a fixed list of tools that only read; it does not see the dialog, changes nothing and returns JSON `{status, answer, facts, missing}`. The decision, the reply and every write stay with the main model. A helper that fails or runs out of time answers `status: failed`, and the main model carries on by itself. Its model calls and tool calls are steps of the same run ("Помощник"), so tokens and cost are counted there and per model in the usage summary. The helper is not offered when the turn is already answered by the helper model itself (a fallback attempt).

## Order gate

An answer that does not do what the user asked cannot be sent. This is enforced by code in two services, not by a line in the prompt.

1. **Order.** Every message of the user is saved in `dialog_orders` before any model call; the order is the user's own words since the last answer, nothing is rewritten or interpreted in advance.
2. **Ruling.** Every draft goes to `gate.Keeper`, which asks one question only: does this answer fulfil what the user asked? The judge model sees the conversation, the new words of the user, what the tools changed and read after them, the tools that failed, the card on the screen and the draft. A question needs an answer, a task needs its change in the tool results, an instruction about the form of the answer ("one number", "no table") has to be followed, a complaint has to be fixed or honestly answered why not. Nothing else is judged: no style rules, no guessed checks. An empty or unreadable verdict, or an error of the judge, is a refusal.
3. **Permit.** A passed draft gets a permit: the order id, the digest of the exact text and the proofs. `core-service` rejects a dialog message without a permit that matches an open order and this text, so there is no way around the gate for a fallback, a cut-off answer or a new code path.
4. **Refused drafts** go back to the agent with the reasons, and it works on: up to 14 steps per attempt. If that is not enough, the order stays open and is tried again after 1, 3, 10 and 30 minutes, every second time with `BOT_LLM_FALLBACK_MODEL` when it is set. An outage of the gateway is waited out for up to a day. Orders survive a restart.
5. **Questions** (a form, buttons or plain text) pass only when the gate confirms that the order cannot be done without the user's answer; the order then stays open and the next message continues it.
6. **A new message during the work** stops the current attempt, and both messages are answered together.

While an answer is held back, Telegram shows ✍ on the message (🤷 after the last attempt), and the chat app shows the reasons and the time of the next attempt.

**One dialog in both channels.** Telegram and the chat app talk to the same agent through the same order gate. Every answer and every card of the bot goes to both; a message typed in the app is repeated in Telegram as "Из приложения: …"; a card corrected later is updated in place instead of being sent again; the buttons of a question ("Да, начал" / "Ещё нет") are kept with the message and can be pressed in either place, and pressing them in one removes them in the other.

## Key rules (docs/data-model.md §4)

- Activation matching is strictly by payload (task_id/date for tasks, task{source,external_id} for pomodoro); all 9 rules are covered by table-driven tests in `internal/core/logic`.
- `plan.committed` activates morning_plan when `committed_by=app` or when the commit follows an explicit user reply: a Telegram reply to the intervention message links the reply to it (`dialog_messages.intervention_id`).
- The inbox is at-least-once: on a processing error the event stays open and goes to a delayed retry (attempts / last_error / next_attempt_at); the external event consumer does not commit the offset when the insert fails.
- Scheduler anti-duplication — partial UNIQUE (chat_profile_id, kind, local_date) for morning_plan, evening_review and day_report plus a pre-check.
- The free_ping budget is a count() of interventions over the profile's local day; praise and question are outside the budget; POST /internal/v1/interventions creates a free_ping or a question.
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

**Daily phone limit.** `phone_limit_min` of the profile is a limit of distractions on the phone (games, social networks, video) the user sets for himself in the dialog ("не больше часа в телефоне"); without it nothing changes. When a `phone.usage.snapshot` shows the limit reached, core sends one `question` with reason `phone_limit`; a higher limit set later the same day is watched again.

**Rest at the laptop.** Every proactive tick core asks for `GET /api/v1/activity/status`: first the live laptop pomodoro (`BOT_POMODORO_URL`), and when it is unreachable or not tracking, the pomodoro sync server (`BOT_POMODORO_REPORT_URL` with the day report token), which derives the same status from the activity segments the laptop writes every minute. When the tracker reports `kind=rest` for at least `BOT_LAPTOP_REST_NUDGE_MINUTES` (90) since `rest_since`, between the morning plan and the evening review of the profile, outside the phone rest window and outside events without pomodoros, and the pomodoro is not in a break, core sends a `question` with reason `laptop_rest` ("25 min of rest at the laptop (entertainment video: «…»). Planned: «…». Time to work — start a pomodoro."). The next one comes no earlier than `BOT_LAPTOP_REST_COOLDOWN_MINUTES` (240) later, and it also delays the other work nudges.

The prompts forbid suggesting to move tasks with `reschedulable=false`: a daily task comes back tomorrow by itself, only repeats and one-off tasks can be moved. The tasks backend keeps the same rule: `reschedule-missed` does nothing for a non-reschedulable task.
