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

sec "pomodoro bridge: container, config, errors"
for b in $($D ps -a --format '{{.Names}}' | grep -i bridge); do
  echo "-- $b"
  $D inspect -f 'image={{.Config.Image}} status={{.State.Status}} started={{.State.StartedAt}} network={{.HostConfig.NetworkMode}} ports={{json .HostConfig.PortBindings}} mounts={{range .Mounts}}{{.Source}}->{{.Destination}} {{end}}' "$b"
  $D exec "$b" sh -c 'for f in /etc/nginx/nginx.conf /etc/nginx/conf.d/*.conf; do [ -f "$f" ] && { echo "# $f"; grep -vE "^[[:space:]]*(#|$)" "$f"; }; done' 2>&1 | head -n 60
  echo "-- $b log (nginx errors go here)"
  $D logs --tail 25 "$b" 2>&1
  for up in $($D exec "$b" sh -c 'grep -hoE "proxy_pass[[:space:]]+[^;]+" /etc/nginx/nginx.conf /etc/nginx/conf.d/*.conf 2>/dev/null' | awk '{print $2}' | sort -u); do
    echo "-- upstream $up from the bridge:"
    $D exec "$b" sh -c "wget -qO- -T 6 '${up%/}/api/v1/rpc/state' 2>&1 || curl -sS -m 6 '${up%/}/api/v1/rpc/state' 2>&1" | head -c 300; echo
  done
done

sec "tunnels and forwarders on the VM (ssh, socat)"
ps -eo pid,lstart,args | grep -E 'autossh|socat|ssh .*-[RLN]|sshd: [^ ]+@' | grep -v grep | head -n 20
ss -tn state established 2>/dev/null | awk 'NR>1{print $3" <- "$4}' | grep -E ':(22|18082|8082|8086|5434|8083) ' | head -n 20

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

sec "PC activity: pomodoro sync server and its database"
for c in $($D ps -a --format '{{.Names}}' | grep -iE 'pomodoro'); do
  $D inspect -f "$c image={{.Config.Image}} status={{.State.Status}} started={{.State.StartedAt}} ports={{json .HostConfig.PortBindings}}" "$c"
done
sync=$($D ps --format '{{.Names}}' | grep -iE 'pomodoro-sync' | head -n 1)
[ -n "$sync" ] && $D inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$sync" | grep -E '^POMO_(DB_HOST|DB_PORT|DB_NAME|HTTP_PORT)=' || true
[ -n "$sync" ] && { echo "-- $sync log"; $D logs --since 30h "$sync" 2>&1 | grep -vE '"(GET|POST|PUT) .* 200 ' | tail -n 20; echo "-- $sync requests by path, last 30 h"; $D logs --since 30h "$sync" 2>&1 | grep -oE '"(GET|POST|PUT) [^ ?"]+' | sort | uniq -c | sort -rn | head; }
pg=$($D ps --format '{{.Names}} {{.Image}}' | awk '$1 ~ /pomo/ && $2 ~ /postgres/ {print $1; exit}')
if [ -n "$pg" ]; then
  u=$($D inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$pg" | sed -n 's/^POSTGRES_USER=//p'); db=$($D inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$pg" | sed -n 's/^POSTGRES_DB=//p')
  P="$D exec $pg psql -U ${u:-pomodoro} -d ${db:-pomodoro} -At -F | -c"
  echo "-- $pg: activity segments by source and detector, last 3 days (UTC)"
  $P "select coalesce(nullif(source,''),'laptop'), detector, max(ended_at), max(updated_at), count(*) from activity_segments where ended_at > now() - interval '3 days' group by 1, 2 order by 3 desc;"
  $P "select 'all segments', max(ended_at), max(updated_at), count(*) from activity_segments;"
  echo "-- sessions and browser history"
  $P "select 'sessions', max(started_at), max(updated_at), count(*) from sessions;"
  $P "select 'browser '||device_id, max(visited_at), max(created_at), count(*) from browser_visits group by device_id order by 2 desc limit 5;"
  $P "select key, left(value, 60) from sync_state order by key;"
fi

sec "core warnings and errors, last 8 h"
$D logs --since 8h bot-core-service 2>&1 | grep -E '"level":"(warn|error)"|отчёт о дне|ingest' | tail -n 40
sec "agent, last 2 h"
$D logs --since 2h bot-agent-service 2>&1 | tail -n 15

sec "model from inside the agent container (one short question, key stays in the container)"
$D exec bot-agent-service sh -c 'env | grep -iE "^[a-z_]*proxy=" | cut -d= -f1; base=${BOT_OPENROUTER_BASE_URL:-https://ai-gateway.vercel.sh/v1}; model=${BOT_LLM_MODEL:-thinkingmachines/inkling-2-small}; echo "gateway ${base%%/v1*} model $model effort ${BOT_LLM_REASONING_EFFORT:-unset}"
for extra in "" ",\"reasoning\":{\"effort\":\"low\"}" ",\"reasoning\":{\"effort\":\"none\"}"; do
  t=$(date +%s); out=$(wget -qO- -T 90 --header "Authorization: Bearer $OPENROUTER_API_KEY" --header "Content-Type: application/json" --post-data "{\"model\":\"$model\",\"max_tokens\":1000,\"messages\":[{\"role\":\"user\",\"content\":\"Ответь одним словом: готов\"}]$extra}" "$base/chat/completions" 2>&1)
  echo "-- request extra: ${extra:-none} ($(( $(date +%s) - t ))s)"
  echo "$out" | grep -o "\"finish_reason\":\"[^\"]*\"" | head -1
  echo "$out" | grep -o "\"content\":\"[^\"]\{0,120\}" | head -1
  r=$(echo "$out" | grep -o "\"reasoning\":\"[^\"]*" | head -1); echo "reasoning ${#r} chars: $(echo "$r" | cut -c13-130)"
  echo "$out" | grep -o "\"error\":{[^}]\{0,300\}" | head -1
done'

sec "agent errors, last 24 h"
$D logs --since 24h bot-agent-service 2>&1 | grep -iE '"level":"(warn|error)"|openrouter|panic' | tail -n 15
