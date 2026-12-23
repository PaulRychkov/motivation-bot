# Builds the bot for the VM, uploads it to ~/bot-release there and runs the read-only diagnostic.
# Then, on the VM: bash ~/bot-release/release.sh (roll out) and bash ~/bot-release/scenarios.sh
# (dialog scenarios with the real model).
param(
    [string]$Target = 'tt-k3s',
    [string]$TasksSrc = '..\task-planner',
    [string]$PomodoroSrc = '..\pomodoro',
    [string]$SshConfig
)
$ErrorActionPreference = 'Stop'
$sshArgs = @(if ($SshConfig) { '-F', (Resolve-Path -LiteralPath $SshConfig).ProviderPath })
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$ver = (git rev-parse --short HEAD).Trim()
$out = Join-Path $env:TEMP 'bot-release'
if (Test-Path $out) { Remove-Item -Recurse -Force $out }
New-Item -ItemType Directory $out | Out-Null

& "$PSScriptRoot\build-chat.ps1" -WebOnly
$env:CGO_ENABLED = '0'; $env:GOOS = 'linux'; $env:GOARCH = 'amd64'
try {
    foreach ($s in 'core-service', 'agent-service', 'telegram-service', 'chat-service', 'agent-scenarios') {
        go build -o (Join-Path $out $s) ".\cmd\$s"
        if ($LASTEXITCODE) { throw "build $s failed" }
    }
    # The scenarios need the tasks backend and the pomodoro test server. Without a local checkout
    # a fresh shallow clone is used, so tasks and pomo are always in the release.
    $src = Join-Path $env:TEMP 'bot-release-src'
    if (-not (Test-Path (Join-Path $TasksSrc 'backend\go.mod'))) {
        $TasksSrc = Join-Path $src 'task-planner'
        if (Test-Path $TasksSrc) { Remove-Item -Recurse -Force $TasksSrc }
        git clone --depth 1 https://github.com/PaulRychkov/task-planner $TasksSrc
        if ($LASTEXITCODE) { throw 'clone task-planner failed' }
    }
    if (-not (Test-Path (Join-Path $PomodoroSrc 'go.mod'))) {
        $PomodoroSrc = Join-Path $src 'pomodoro'
        if (Test-Path $PomodoroSrc) { Remove-Item -Recurse -Force $PomodoroSrc }
        git clone --depth 1 https://github.com/PaulRychkov/pomodoro $PomodoroSrc
        if ($LASTEXITCODE) { throw 'clone pomodoro failed' }
    }
    go -C (Join-Path $TasksSrc 'backend') build -o (Join-Path $out 'tasks') ./cmd/tasks
    if ($LASTEXITCODE) { throw 'build tasks failed' }
    go -C $PomodoroSrc build -o (Join-Path $out 'pomo') ./cmd/uitest-server
    if ($LASTEXITCODE) { throw 'build pomodoro uitest-server failed' }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
}
Copy-Item -Recurse prompts, migrations (Join-Path $out '.')
Copy-Item deploy\vm\*.sh, docker-compose.yml $out
Set-Content -NoNewline -Encoding ascii (Join-Path $out 'VERSION') $ver

ssh @sshArgs $Target 'rm -rf ~/bot-release'
scp @sshArgs -q -r $out "${Target}:bot-release"
if ($LASTEXITCODE) { throw 'upload failed' }
ssh @sshArgs $Target 'cd ~/bot-release && sed -i ''s/\r$//'' *.sh && chmod +x *.sh core-service agent-service telegram-service chat-service agent-scenarios tasks pomo; bash diagnose.sh'
Write-Host "uploaded $ver to ${Target}:bot-release"
