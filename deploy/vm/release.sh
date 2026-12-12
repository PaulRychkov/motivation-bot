#!/usr/bin/env bash
# Rolls the bot's core, agent and telegram containers to the binaries next to this script.
# The running images are kept as <image>:pre-<version> and come back if a container fails to start.
set -euo pipefail
DIR=$(cd "$(dirname "$0")" && pwd)
VER=$(cat "$DIR/VERSION")
D="sudo -n docker"
SVCS=(core-service agent-service telegram-service)

wd=$($D inspect -f '{{index .Config.Labels "com.docker.compose.project.working_dir"}}' bot-core-service)
proj=$($D inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' bot-core-service)
files=$($D inspect -f '{{index .Config.Labels "com.docker.compose.project.config_files"}}' bot-core-service)
if [ -z "$wd" ] || [ -z "$proj" ]; then
  echo "bot-core-service was not started by docker compose; nothing changed"; exit 1
fi
if $D compose version >/dev/null 2>&1; then COMPOSE="$D compose"; else COMPOSE="sudo -n docker-compose"; fi

declare -A IMG
for s in "${SVCS[@]}"; do
  img=$($D inspect -f '{{.Config.Image}}' "bot-$s")
  case "$img" in *:*) ;; *) img="$img:latest" ;; esac
  IMG[$s]=$img
  base=${img%:*}
  $D tag "$img" "$base:pre-$VER"
  ctx=$(mktemp -d)
  cp "$DIR/$s" "$ctx/$s"
  printf 'FROM %s:pre-%s\nCOPY %s /app/%s\n' "$base" "$VER" "$s" "$s" > "$ctx/Dockerfile"
  if [ "$s" = core-service ]; then cp -r "$DIR/migrations" "$ctx/"; echo 'COPY migrations /app/migrations' >> "$ctx/Dockerfile"; fi
  if [ "$s" = agent-service ]; then cp -r "$DIR/prompts" "$ctx/"; echo 'COPY prompts /app/prompts' >> "$ctx/Dockerfile"; fi
  $D build -q -t "$img" "$ctx" >/dev/null
  rm -rf "$ctx"
  echo "built $img (previous kept as $base:pre-$VER)"
done

FARGS=()
IFS=',' read -ra FL <<< "$files"
for f in "${FL[@]}"; do [ -n "$f" ] && FARGS+=(-f "$f"); done
up() { (cd "$wd" && $COMPOSE -p "$proj" "${FARGS[@]}" up -d --no-deps --no-build --force-recreate "${SVCS[@]}"); }
up
sleep 12
bad=""
for s in "${SVCS[@]}"; do
  st=$($D inspect -f '{{.State.Status}} restarts={{.RestartCount}}' "bot-$s")
  echo "bot-$s: $st"
  case "$st" in "running restarts=0") ;; *) bad="$bad $s" ;; esac
done
if [ -n "$bad" ]; then
  echo "not healthy:$bad, rolling back"
  for s in "${SVCS[@]}"; do img=${IMG[$s]}; $D tag "${img%:*}:pre-$VER" "$img"; done
  up
  $D logs --tail 30 bot-core-service 2>&1 | tail -n 30
  exit 1
fi
$D logs --since 1m bot-core-service 2>&1 | grep -E '"level":"(warn|error)"|migrat' | tail -n 10 || true
echo "released $VER"
