#!/usr/bin/env bash
# Rolls the bot's core, agent, telegram and chat containers to the binaries next to this script; a service without one stays.
# The running images are kept as <image>:pre-<version> and come back if a container fails to start.
# Every image is the shared runtime plus the binary, so its depth stays the same however many releases there were.
set -euo pipefail
DIR=$(cd "$(dirname "$0")" && pwd)
VER=$(cat "$DIR/VERSION")
D="sudo -n docker"
SVCS=()
for s in core-service agent-service telegram-service chat-service; do
  if [ -f "$DIR/$s" ]; then SVCS+=("$s"); fi
done
if [ ${#SVCS[@]} -eq 0 ]; then echo "no binaries next to the script; nothing changed"; exit 1; fi
KEPT_IMAGES=5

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

RUNTIME="$proj-runtime:1"
if ! $D image inspect "$RUNTIME" >/dev/null 2>&1; then
  ctx=$(mktemp -d)
  printf 'FROM %s AS live\nRUN rm -rf /app/*\nFROM scratch\nCOPY --from=live / /\nWORKDIR /app\n' \
    "$($D inspect -f '{{.Image}}' bot-telegram-service)" > "$ctx/Dockerfile"
  $D build -q -t "$RUNTIME" "$ctx" >/dev/null
  rm -rf "$ctx"
  $D run --rm --network none "$RUNTIME" sh -c 'test -s /etc/ssl/certs/ca-certificates.crt && test -e /usr/share/zoneinfo/Asia/Qyzylorda && test -z "$(ls -A /app)"' \
    || { $D rmi "$RUNTIME" >/dev/null; echo "the runtime image is incomplete; nothing changed"; exit 1; }
  echo "built $RUNTIME"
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
  else
    FIRST[$s]=1
    img="$proj-$s:latest"
    base=${img%:*}
  fi
  printf 'FROM %s\nCOPY %s /app/%s\nENTRYPOINT ["/app/%s"]\n' "$RUNTIME" "$s" "$s" "$s" > "$ctx/Dockerfile"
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
replaced() {
  local s
  for s in "${SVCS[@]}"; do
    [ "$($D inspect -f '{{.Image}}' "bot-$s" 2>/dev/null)" = "$($D image inspect -f '{{.Id}}' "${IMG[$s]}")" ] || return 1
  done
}
up || true
if ! replaced; then
  echo "a container still runs the previous image, replacing once more"
  $D ps -a --filter status=created --format '{{.ID}} {{.Names}}' </dev/null | awk '$2 ~ /_bot-/ {print $1}' | xargs -r $D rm >/dev/null || true
  up || true
fi
sleep 12
bad=""
replaced || bad=" previous-image"
for s in "${SVCS[@]}"; do
  st=$($D inspect -f '{{.State.Status}} restarts={{.RestartCount}}' "bot-$s" 2>/dev/null) || st=missing
  echo "bot-$s: $st"
  case "$s $st" in
    *" running restarts=0") ;;
    "telegram-service running"*|"telegram-service restarting"*) echo "Telegram does not answer yet, the service keeps trying" ;;
    *) bad="$bad $s" ;;
  esac
done
if [ -n "$bad" ]; then
  echo "not healthy:$bad, rolling back"
  $D logs --tail 30 "bot-${bad##* }" 2>&1 | tail -n 30 || true
  kept=()
  for s in "${SVCS[@]}"; do
    if [ -n "${FIRST[$s]:-}" ]; then $D rm -f "bot-$s" >/dev/null; continue; fi
    img=${IMG[$s]}; $D tag "${img%:*}:pre-$VER" "$img"; kept+=("$s")
    if [ "$s" = core-service ]; then
      ctx=$(mktemp -d)
      cp -r "$DIR/migrations" "$ctx/"
      printf 'FROM %s\nCOPY migrations /app/migrations\n' "${img%:*}:pre-$VER" > "$ctx/Dockerfile"
      $D build -q -t "$img" "$ctx" >/dev/null
      rm -rf "$ctx"
    fi
  done
  if [ -f "$wd/docker-compose.yml.pre-$VER" ]; then cp "$wd/docker-compose.yml.pre-$VER" "$wd/docker-compose.yml"; fi
  SVCS=("${kept[@]}")
  up
  $D logs --tail 30 bot-core-service 2>&1 | tail -n 30
  exit 1
fi
$D logs --since 1m bot-core-service 2>&1 | grep -E '"level":"(warn|error)"|migrat' | tail -n 10 || true
for s in "${SVCS[@]}"; do
  base=${IMG[$s]%:*}
  $D image ls --format '{{.CreatedAt}}|{{.Repository}}:{{.Tag}}' "$base" | grep ":pre-" | sort -r | cut -d'|' -f2 | tail -n +$((KEPT_IMAGES + 1)) \
    | while read -r old; do $D rmi "$old" >/dev/null 2>&1 </dev/null || true; done
done
echo "$VER" > "$wd/.released"
echo "released $VER"
