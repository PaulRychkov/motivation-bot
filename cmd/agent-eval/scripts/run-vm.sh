set -eu
ulimit -v 2000000
R="$HOME/agent-eval"
NAME="$1"
shift
box=agent-eval

docker_() { sudo -n docker "$@" </dev/null; }
settings() { docker_ inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$1"; }

mkdir -p "$R/runs/$NAME"
state=$(docker_ inspect -f '{{.State.Running}} {{index .Config.Labels "eval.run"}}' "$box" 2>/dev/null || true)
case "$state" in
"true $NAME")
    echo "прогон $NAME уже идёт, жду его"
    ;;
true*)
    echo "идёт другой прогон (${state#true }), дождитесь его или остановите: sudo docker stop $box"
    exit 3
    ;;
*)
    docker_ rm -f "$box" >/dev/null 2>&1 || true
    umask 077
    env=$(mktemp "$R/env.XXXXXX")
    trap 'rm -f "$env"' EXIT
    settings bot-agent-service | grep -E '^(OPENROUTER_API_KEY|HTTPS_PROXY|NO_PROXY|BOT_LLM_[A-Z_]+|BOT_HELPER_[A-Z_]+|BOT_REACT_[A-Z_]+)=' >"$env" || true
    settings bot-core-service | grep -E '^(BOT_DAY_REPORT_[A-Z_]+|BOT_MEETING_[A-Z_]+|BOT_DEFAULT_TIMEZONE)=' >>"$env" || true
    for pair in ${EVAL_SET:-}; do
        sed -i "/^${pair%%=*}=/d" "$env"
        echo "$pair" >>"$env"
    done
    image=$(docker_ inspect -f '{{.Config.Image}}' bot-agent-service)
    chmod -R a+rX "$R/world" "$R/bin" "$R/cases" "$R/photos"
    chmod u+rwx "$R/runs/$NAME"
    docker_ run -d --name "$box" --label eval.run="$NAME" --memory 1500m --memory-swap 1500m --cpus 2.5 \
        --add-host host.docker.internal:host-gateway --env-file "$env" --user "$(id -u):$(id -g)" \
        -v "$R/world:/eval/world:ro" -v "$R/bin:/eval/bin:ro" -v "$R/cases:/eval/cases:ro" \
        -v "$R/photos:/eval/photos:ro" -v "$R/runs/$NAME:/eval/out" \
        --entrypoint /eval/bin/agent-eval "$image" \
        run -world /eval/world -cases /eval/cases -photos /eval/photos -out /eval/out \
        -tasks-bin /eval/bin/tasks -pomodoro-bin /eval/bin/evalserver "$@" >/dev/null
    rm -f "$env"
    ;;
esac

docker_ logs -f "$box" 2>&1 || true
code=$(docker_ inspect -f '{{.State.ExitCode}} {{.State.OOMKilled}} {{.State.Running}}' "$box" 2>/dev/null || echo "? ? ?")
read -r exit_code oom running <<<"$code"
if [ "$running" = true ]; then
    echo "контейнер ещё работает, повторный запуск той же команды дождётся его"
    exit 4
fi
docker_ rm "$box" >/dev/null 2>&1 || true
if [ "$oom" = true ]; then
    echo "контейнеру не хватило памяти: уменьшите -parallel"
fi
[ "$exit_code" = 0 ]
