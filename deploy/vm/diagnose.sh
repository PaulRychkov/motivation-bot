#!/usr/bin/env bash
# Read-only look at the bot on the VM: containers, where core reaches pomodoro and the activity
# report, whether they answer, when phone and band data last arrived, the last day reports and
# recent warnings. Changes nothing. Tokens stay inside the containers.
set -u
D="sudo -n docker"
sec() { printf '\n== %s\n' "$1"; }

sec "containers"
$D ps -a --format '{{.Names}}\t{{.Status}}\t{{.Image}}'

sec "core: service addresses"
$D inspect -f '{{range .Config.Env}}{{println .}}{{end}}' bot-core-service |
  grep -E '^BOT_(POMODORO_URL|POMODORO_REPORT_URL|TASKS_URL|DEFAULT_TIMEZONE|DAY_REPORT_MINUTES)=' || true

sec "pomodoro app (GET rpc/state) from core"
$D exec bot-core-service sh -c 'wget -qO- -T 8 "$BOT_POMODORO_URL/api/v1/rpc/state" 2>&1 | head -c 300'; echo
sec "activity report server (GET activity/status) from core"
$D exec bot-core-service sh -c 'wget -qO- -T 8 --header "Authorization: Bearer $BOT_POMODORO_REPORT_TOKEN" "${BOT_POMODORO_REPORT_URL:-$BOT_POMODORO_URL}/api/v1/activity/status" 2>&1 | head -c 400'; echo
sec "tasks (GET tasks) from core"
$D exec bot-core-service sh -c 'wget -qO- -T 8 "$BOT_TASKS_URL/api/v1/topics" 2>&1 | head -c 200'; echo

sec "listening ports on the VM"
ss -ltn 2>/dev/null | awk 'NR>1{print $4}' | sort -u | tr '\n' ' '; echo

PSQL="$D exec bot-postgres psql -U bot -d bot -At -F | -c"
sec "phone and band data: last received (UTC)"
$PSQL "select 'all kinds', max(created_at), max(occurred_at), count(*) from device_events;"
$PSQL "select kind, max(created_at), max(occurred_at), count(*) from device_events where created_at > now() - interval '3 days' group by kind order by 2 desc;"
sec "inbox events last 3 days"
$PSQL "select source, type, max(created_at), count(*) from inbox_events where created_at > now() - interval '3 days' group by 1, 2 order by 3 desc;"
sec "last day reports"
$PSQL "select local_date, sent_at, left(replace(body, E'\n', ' / '), 700) from interventions where kind = 'day_report' order by created_at desc limit 2;"

sec "core warnings and errors, last 8 h"
$D logs --since 8h bot-core-service 2>&1 | grep -E '"level":"(warn|error)"|отчёт о дне|ingest' | tail -n 40
sec "agent, last 2 h"
$D logs --since 2h bot-agent-service 2>&1 | tail -n 15
