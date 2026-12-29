#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat >&2 <<'EOF'
eval.sh [--name RUN] [--fresh] [--rebuild] [--cases DIR|FILES] [--build-only] [agent-eval run flags]
  run flags: -category a,b  -id x1,food_*  -limit N  -dry  -parallel N  -budget N  -reserve N  -window-reserve N  -retries N
  environment: EVAL_BASE (world/, cases/, photos/, runs/), EVAL_VM (ssh host of the run machine),
  EVAL_SSH_OPTS (extra ssh options for it), EVAL_PC (ssh host of the build machine, default pc),
  EVAL_TASKS_SRC, EVAL_POMODORO_SRC (default: ../task-planner/backend and ../pomodoro)
EOF
    exit 2
}

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../../.." && pwd)
tasks_src=${EVAL_TASKS_SRC:-$repo/../task-planner/backend}
pomodoro_src=${EVAL_POMODORO_SRC:-$repo/../pomodoro}
base=${EVAL_BASE:-}
vm=${EVAL_VM:-}
pc=${EVAL_PC:-pc}
read -r -a vm_opts <<<"${EVAL_SSH_OPTS:-}"

name='' fresh='' rebuild='' build_only='' dry='' cases=''
args=()
while [ $# -gt 0 ]; do
    case "$1" in
    --name) name=$2; shift 2 ;;
    --cases) cases=$2; shift 2 ;;
    --fresh) fresh=1; shift ;;
    --rebuild) rebuild=1; shift ;;
    --build-only) build_only=1; shift ;;
    -h | --help) usage ;;
    -dry | --dry) dry=1; args+=(-dry); shift ;;
    *) args+=("$1"); shift ;;
    esac
done
[ -n "$base" ] && [ -n "$vm" ] || usage
cases=${cases:-$base/cases}

ssh_bin=${EVAL_SSH:-/c/Windows/System32/OpenSSH/ssh.exe}
scp_bin=${EVAL_SCP:-/c/Windows/System32/OpenSSH/scp.exe}
[ -x "$ssh_bin" ] || { ssh_bin=ssh; scp_bin=scp; }
on_vm() { "$ssh_bin" -C -o ConnectTimeout=25 -o ServerAliveInterval=15 "${vm_opts[@]}" "$vm" "$@"; }
on_pc() { "$ssh_bin" -C -o ConnectTimeout=25 -o ServerAliveInterval=15 "$pc" "$@"; }

sync_dir() {
    local sum there
    sum=$(cd "$2" && find . -type f -print0 | sort -z | xargs -0 -r sha256sum | sha256sum | cut -c1-16)
    there=$(told "$1")
    [ "$sum" = "$there" ] && return 0
    echo "== доставка $1 на $vm"
    tar -czf - -C "$2" . | on_vm "rm -rf agent-eval/$1 agent-eval/$1.key && mkdir -p agent-eval/$1 && tar -xzf - -C agent-eval/$1 && echo $sum > agent-eval/$1.key"
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

(cd "$repo" && tar -cf "$tmp/bot.tar" --exclude=cmd/agent-eval/scripts --exclude=node_modules --exclude=dist --exclude=__pycache__ go.mod go.sum cmd internal prompts knowledge migrations migrations_sqlite embed.go)
(cd "$tasks_src" && tar -cf "$tmp/tasks.tar" --exclude=node_modules --exclude='*.exe' --exclude='*.exe~' .)
(cd "$pomodoro_src" && tar -cf "$tmp/pomodoro.tar" --exclude=node_modules --exclude=dist go.mod go.sum internal cmd third_party)
key=$(cat "$tmp/bot.tar" "$tmp/tasks.tar" "$tmp/pomodoro.tar" "$here/build.ps1" | sha256sum | cut -c1-12)

vm_state=$(on_vm 'echo "running=$(sudo -n docker inspect -f "{{.State.Running}}" agent-eval </dev/null 2>/dev/null)"
cd agent-eval 2>/dev/null || exit 0
echo "key=$(cat bin/key 2>/dev/null | tr -d "\r\n")"
echo "meta=$(sha256sum world/meta.json 2>/dev/null | cut -c1-64)"
echo "cases=$(cat cases.key 2>/dev/null)"
echo "photos=$(cat photos.key 2>/dev/null)"' </dev/null | tr -d '\r')
[ -n "$vm_state" ] || { echo "нет связи с $vm" >&2; exit 1; }
told() { sed -n "s/^$1=//p" <<<"$vm_state"; }
running=$(told running)
if [ "$running" != true ]; then
    delivered=$(told key) built=''
    [ "$delivered" = "$key" ] || built=$(on_pc 'type pomotest\evals\out\key' </dev/null 2>/dev/null | tr -d '\r\n' || true)
    if [ -n "$rebuild" ] || { [ "$built" != "$key" ] && [ "$delivered" != "$key" ]; }; then
        echo "== сборка на $pc ($key)"
        gzip -1 "$tmp/bot.tar" "$tmp/tasks.tar" "$tmp/pomodoro.tar"
        for n in bot tasks pomodoro; do mv "$tmp/$n.tar.gz" "$tmp/$n.tgz"; done
        { printf '\xEF\xBB\xBF'; cat "$here/build.ps1"; } >"$tmp/build.ps1"
        tar -cf - -C "$tmp" bot.tgz tasks.tgz pomodoro.tgz build.ps1 | timeout 1500 "$ssh_bin" -C -o ConnectTimeout=60 -o ServerAliveInterval=15 "$pc" \
            "(if not exist pomotest\\evals\\in mkdir pomotest\\evals\\in) & cd pomotest\\evals && tar -xf - -C in && move /y in\\build.ps1 build.ps1 >nul && cd ..\\.. && powershell -NoProfile -ExecutionPolicy Bypass -File pomotest\\evals\\build.ps1 -Key $key > pomotest\\evals\\build.log 2>&1 <nul & type pomotest\\evals\\build.log" | tee "$tmp/build.log" || true
        grep -q '^BUILD OK' "$tmp/build.log" || { echo "сборка не удалась" >&2; exit 1; }
        delivered=''
    fi
    if [ "$delivered" != "$key" ]; then
        echo "== доставка программ на $vm"
        on_pc "ssh -o BatchMode=yes ${EVAL_SSH_OPTS:-} $vm \"rm -rf agent-eval/bin && mkdir -p agent-eval/bin\" <nul && scp -q -o BatchMode=yes ${EVAL_SSH_OPTS:-} pomotest\\evals\\out\\agent-eval pomotest\\evals\\out\\tasks pomotest\\evals\\out\\evalserver pomotest\\evals\\out\\key $vm:agent-eval/bin/ && ssh -o BatchMode=yes ${EVAL_SSH_OPTS:-} $vm \"chmod +x agent-eval/bin/agent-eval agent-eval/bin/tasks agent-eval/bin/evalserver\" <nul" </dev/null
    fi
    [ -n "$build_only" ] && exit 0

    meta=$(sha256sum "$base/world/meta.json" | cut -c1-64)
    if [ "$meta" != "$(told meta)" ]; then
        echo "== доставка снимка на $vm"
        tar -czf - -C "$base/world" bot.db tasks.db pomodoro.db meta.json |
            on_vm 'rm -rf agent-eval/world.new && mkdir -p agent-eval/world.new && tar -xzf - -C agent-eval/world.new && rm -rf agent-eval/world && mv agent-eval/world.new agent-eval/world'
    fi

    sync_dir cases "$cases"
    mkdir -p "$base/photos"
    sync_dir photos "$base/photos"
fi
[ -n "$build_only" ] && exit 0

[ -n "$name" ] || name="${dry:+dry-}$key"
clean=:
if [ -n "$fresh" ]; then
    clean="rm -rf agent-eval/runs/$name"
    rm -rf "$base/runs/$name"
fi

echo "== прогон $name на $vm"
status=0
remote="EVAL_SET=$(printf '%q' "${EVAL_SET:-}") bash agent-eval/run-vm.sh $(printf '%q ' "$name" "${args[@]}" -build "$key")"
tr -d '\r' <"$here/run-vm.sh" | on_vm "cat > agent-eval/run-vm.sh; $clean; $remote </dev/null" || status=$?

mkdir -p "$base/runs"
on_vm "tar -czf - --exclude=work -C agent-eval/runs $name" </dev/null | tar -xzf - -C "$base/runs"
echo "== результаты: $base/runs/$name"
exit $status
