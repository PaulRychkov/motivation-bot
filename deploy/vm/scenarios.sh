#!/usr/bin/env bash
# Plays the dialog scenarios with the real model. The key and model are read from the running
# agent container and stay in this shell. Throwaway tasks and pomodoro services, no real data.
set -euo pipefail
DIR=$(cd "$(dirname "$0")" && pwd)
D="sudo -n docker"
envof() { $D inspect -f '{{range .Config.Env}}{{println .}}{{end}}' bot-agent-service | sed -n "s/^$1=//p" | head -n 1; }
export OPENROUTER_API_KEY=$(envof OPENROUTER_API_KEY)
base=$(envof BOT_OPENROUTER_BASE_URL); [ -n "$base" ] && export BOT_OPENROUTER_BASE_URL=$base
model=$(envof BOT_LLM_MODEL)
cd "$DIR"
exec ./agent-scenarios -tasks-bin ./tasks -pomodoro-bin ./pomo ${model:+-model "$model"} "$@"
