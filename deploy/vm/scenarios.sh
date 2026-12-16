#!/usr/bin/env bash
# Plays the dialog scenarios with the real model, under the same conditions as the live bot: a throwaway
# container from the agent's own image, in the agent container's network, with the agent container's
# environment (key, model, gateway address, any proxy settings). The key never leaves docker and this shell.
# Throwaway tasks and pomodoro services, no real data.
#
#   bash scenarios.sh            start in the background, log in ~/bot-release/scenarios.log
#   bash scenarios.sh --wait     run in the foreground
#   extra arguments go to agent-scenarios, e.g. -only приветствие
set -euo pipefail
DIR=$(cd "$(dirname "$0")" && pwd)
D="sudo -n docker"
LOG="$DIR/scenarios.log"
wait=0
args=()
for a in "$@"; do
  if [ "$a" = "--wait" ]; then wait=1; else args+=("$a"); fi
done

cd "$DIR"
for b in agent-scenarios tasks pomo; do
  [ -x "./$b" ] || { echo "нет $DIR/$b: перезапусти deploy/vm-release.ps1 на ноутбуке" >&2; exit 2; }
done
image=$($D inspect -f '{{.Config.Image}}' bot-agent-service)
envs=$($D inspect -f '{{range .Config.Env}}{{println .}}{{end}}' bot-agent-service)
grep -q '^OPENROUTER_API_KEY=.' <<<"$envs" || { echo "в bot-agent-service нет OPENROUTER_API_KEY" >&2; exit 2; }
model=$(sed -n 's/^BOT_LLM_MODEL=//p' <<<"$envs" | head -n 1)
# Names only, so the log shows which network settings the scenarios inherit.
proxies=$(grep -iE '^[a-z_]*proxy=' <<<"$envs" | cut -d= -f1 | tr '\n' ' ' || true)

run() {
  local envf
  envf=$(umask 077; mktemp)
  trap 'rm -f "$envf"' RETURN
  printf '%s\n' "$envs" | grep -v '^$' >"$envf"
  echo "образ $image, сеть bot-agent-service, прокси: ${proxies:-нет}"
  $D run --rm --name bot-scenarios-run --network container:bot-agent-service --env-file "$envf" -e BOT_PROMPT_DIR=/r/prompts \
    -v "$DIR":/r:ro --entrypoint /r/agent-scenarios "$image" \
    -tasks-bin /r/tasks -pomodoro-bin /r/pomo ${model:+-model "$model"} ${args[@]+"${args[@]}"}
}

$D rm -f bot-scenarios-run >/dev/null 2>&1 || true
if [ "$wait" = 1 ]; then
  run 2>&1 | tee "$LOG"
  exit "${PIPESTATUS[0]}"
fi
# The same script in the foreground, in its own session, so it outlives the ssh connection.
setsid bash "$0" --wait ${args[@]+"${args[@]}"} >/dev/null 2>&1 </dev/null &
echo "сценарии запущены в фоне, лог: $LOG"
echo "смотреть: tail -n 60 $LOG"
