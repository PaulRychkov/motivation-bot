#!/usr/bin/env bash
set -euo pipefail

if [ $# -lt 1 ] || [ -z "${EVAL_VM:-}" ]; then
    echo 'usage: EVAL_VM=host [EVAL_SSH_OPTS=..] [JUDGE_PROMPT=file.md] judge.sh labelled.jsonl [-parallel N] [-times N] [-effort LEVEL]' >&2
    exit 2
fi
file=$1
shift
read -r -a vm_opts <<<"${EVAL_SSH_OPTS:-}"
ssh_bin=${EVAL_SSH:-/c/Windows/System32/OpenSSH/ssh.exe}
[ -x "$ssh_bin" ] || ssh_bin=ssh
on_vm() { "$ssh_bin" -C -o ConnectTimeout=25 -o ServerAliveInterval=15 "${vm_opts[@]}" "$EVAL_VM" "$@"; }

on_vm 'umask 077; mkdir -p agent-eval/judge && cat > agent-eval/judge/labelled.jsonl' <"$file"
if [ -n "${JUDGE_PROMPT:-}" ]; then
    on_vm 'cat > agent-eval/judge/prompt.md' <"$JUDGE_PROMPT"
    set -- -prompt /eval/judge/prompt.md "$@"
fi
{
    printf 'set -- %s\n' "$(printf '%q ' "$@")"
    cat <<'EOF'
set -eu
ulimit -v 2000000
R="$HOME/agent-eval"
umask 077
env=$(mktemp "$R/env.XXXXXX")
trap 'rm -f "$env"' EXIT
sudo -n docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' bot-agent-service </dev/null | grep -E '^(OPENROUTER_API_KEY|HTTPS_PROXY|NO_PROXY|BOT_LLM_[A-Z_]+)=' >"$env"
image=$(sudo -n docker inspect -f '{{.Config.Image}}' bot-agent-service </dev/null)
timeout 900 sudo -n docker run --rm --name agent-eval-judge --memory 500m --memory-swap 500m --cpus 1 \
    --add-host host.docker.internal:host-gateway --env-file "$env" --user "$(id -u):$(id -g)" \
    -v "$R/bin:/eval/bin:ro" -v "$R/judge:/eval/judge:ro" --entrypoint /eval/bin/agent-eval "$image" \
    judge -in /eval/judge/labelled.jsonl "$@" </dev/null
EOF
} | tr -d '\r' | on_vm 'timeout 920 bash -s'
