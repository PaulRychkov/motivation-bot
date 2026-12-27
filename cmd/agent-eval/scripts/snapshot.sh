#!/usr/bin/env bash
set -euo pipefail

if [ $# -lt 1 ] || [ -z "${EVAL_BASE:-}" ] || [ -z "${EVAL_VM:-}" ]; then
    echo 'usage: EVAL_BASE=dir EVAL_VM=host snapshot.sh "YYYY-MM-DD HH:MM" [--raw DIR]' >&2
    exit 2
fi
here=$(cd "$(dirname "$0")" && pwd)
base=$EVAL_BASE
cutoff=$1
shift
raw=''
[ "${1:-}" = --raw ] && raw=$2
read -r -a vm_opts <<<"${EVAL_SSH_OPTS:-}"
ssh_bin=/c/Windows/System32/OpenSSH/ssh.exe
[ -x "$ssh_bin" ] || ssh_bin=ssh
on_vm() { "$ssh_bin" -C -o ConnectTimeout=25 -o ServerAliveInterval=15 "${vm_opts[@]}" "$EVAL_VM" "$@"; }

if [ -z "$raw" ]; then
    raw=$base/world/raw
    mkdir -p "$raw"
    python "$here/copy-local.py" "$(cygpath -w "$raw" 2>/dev/null || echo "$raw")"
    tr -d '\r' <"$here/export-pg.sh" | on_vm 'timeout 900 bash -s' >"$raw/pg.tgz"
    rm -rf "$raw/pg"
    mkdir -p "$raw/pg"
    tar -xzf "$raw/pg.tgz" -C "$raw/pg"
fi

bash "$here/eval.sh" --build-only
tar -czf - -C "$raw" pg tasks.db pomodoro.db |
    on_vm 'umask 077; rm -rf agent-eval/raw agent-eval/world.new && mkdir -p agent-eval/raw agent-eval/world.new && tar -xzf - -C agent-eval/raw'
on_vm "image=\$(sudo -n docker inspect -f '{{.Config.Image}}' bot-agent-service </dev/null) && \
timeout 600 sudo -n docker run --rm --name agent-eval-snapshot --network none --memory 1500m --memory-swap 1500m \
--user \$(id -u):\$(id -g) -e HOME=/tmp -v \"\$HOME/agent-eval:/eval\" --entrypoint /eval/bin/agent-eval \$image \
snapshot -pg /eval/raw/pg -tasks /eval/raw/tasks.db -pomodoro /eval/raw/pomodoro.db -cutoff '$cutoff' -out /eval/world.new </dev/null \
&& rm -rf agent-eval/world && mv agent-eval/world.new agent-eval/world; code=\$?; rm -rf agent-eval/raw; exit \$code" </dev/null
mkdir -p "$base/world"
on_vm 'tar -czf - -C agent-eval/world bot.db tasks.db pomodoro.db meta.json' </dev/null | tar -xzf - -C "$base/world"
cat "$base/world/meta.json"
