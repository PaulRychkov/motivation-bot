#!/usr/bin/env bash
# Rolls the bot's core, agent, telegram and chat containers to the binaries next to this script.
# The running images are kept as <image>:pre-<version> and come back if a container fails to start.
# A service that has never run here gets its first image on the base of the telegram one.
set -euo pipefail
DIR=$(cd "$(dirname "$0")" && pwd)
VER=$(cat "$DIR/VERSION")
D="sudo -n docker"
SVCS=(core-service agent-service telegram-service chat-service)

wd=$($D inspect -f '{{index .Config.Labels "com.docker.compose.project.working_dir"}}' bot-core-service)
proj=$($D inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' bot-core-service)
files=$($D inspect -f '{{index .Config.Labels "com.docker.compose.project.config_files"}}' bot-core-service)
if [ -z "$wd" ] || [ -z "$proj" ]; then
  echo "bot-core-service was not started by docker compose; nothing changed"; exit 1
fi
if $D compose version >/dev/null 2>&1; then COMPOSE="$D compose"; else COMPOSE="sudo -n docker-compose"; fi

if [ -f "$DIR/docker-compose.yml" ]; then
  cp "$wd/docker-compose.yml" "$wd/docker-compose.yml.pre-$VER"
  cp "$DIR/docker-compose.yml" "$wd/docker-compose.yml"
fi

declare -A IMG
declare -A FIRST
for s in "${SVCS[@]}"; do
  ctx=$(mktemp -d)
  cp "$DIR/$s" "$ctx/$s"
  if img=$($D inspect -f '{{.Config.Image}}' "bot-$s" 2>/dev/null); then
    case "$img" in *:*) ;; *) img="$img:latest" ;; esac
    base=${img%:*}
    $D tag "$img" "$base:pre-$VER"
    printf 'FROM %s:pre-%s\nCOPY %s /app/%s\n' "$base" "$VER" "$s" "$s" > "$ctx/Dockerfile"
  else
    FIRST[$s]=1
    img="$proj-$s:latest"
    base=${img%:*}
    printf 'FROM %s\nCOPY %s /app/%s\nENTRYPOINT ["/app/%s"]\n' "${IMG[telegram-service]}" "$s" "$s" "$s" > "$ctx/Dockerfile"
  fi
  IMG[$s]=$img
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
up || true
sleep 12
bad=""
for s in "${SVCS[@]}"; do
  st=$($D inspect -f '{{.State.Status}} restarts={{.RestartCount}}' "bot-$s" 2>/dev/null) || st=missing
  echo "bot-$s: $st"
  case "$st" in "running restarts=0") ;; *) bad="$bad $s" ;; esac
done
if [ -n "$bad" ]; then
  echo "not healthy:$bad, rolling back"
  $D logs --tail 30 "bot-${bad##* }" 2>&1 | tail -n 30 || true
  kept=()
  for s in "${SVCS[@]}"; do
    if [ -n "${FIRST[$s]:-}" ]; then $D rm -f "bot-$s" >/dev/null; continue; fi
    img=${IMG[$s]}; $D tag "${img%:*}:pre-$VER" "$img"; kept+=("$s")
  done
  if [ -f "$wd/docker-compose.yml.pre-$VER" ]; then cp "$wd/docker-compose.yml.pre-$VER" "$wd/docker-compose.yml"; fi
  SVCS=("${kept[@]}")
  up
  $D logs --tail 30 bot-core-service 2>&1 | tail -n 30
  exit 1
fi
$D logs --since 1m bot-core-service 2>&1 | grep -E '"level":"(warn|error)"|migrat' | tail -n 10 || true
echo "$VER" > "$wd/.released"
echo "released $VER"
