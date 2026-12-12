# Builds the bot for the VM, uploads it to ~/bot-release there and runs the read-only diagnostic.
# Then, on the VM: bash ~/bot-release/release.sh (roll out) and bash ~/bot-release/scenarios.sh
# (dialog scenarios with the real model).
param(
    [string]$Target = 'tt-k3s',
    [string]$TasksSrc = '..\task-planner',
    [string]$PomodoroSrc = '..\pomodoro'
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$ver = (git rev-parse --short HEAD).Trim()
$out = Join-Path $env:TEMP 'bot-release'
if (Test-Path $out) { Remove-Item -Recurse -Force $out }
New-Item -ItemType Directory $out | Out-Null

$env:CGO_ENABLED = '0'; $env:GOOS = 'linux'; $env:GOARCH = 'amd64'
try {
    foreach ($s in 'core-service', 'agent-service', 'telegram-service', 'agent-scenarios') {
        go build -o (Join-Path $out $s) ".\cmd\$s"
        if ($LASTEXITCODE) { throw "build $s failed" }
    }
    if ((Test-Path (Join-Path $TasksSrc 'backend\go.mod')) -and (Test-Path (Join-Path $PomodoroSrc 'go.mod'))) {
        go -C (Join-Path $TasksSrc 'backend') build -o (Join-Path $out 'tasks') ./cmd/tasks
        if ($LASTEXITCODE) { throw 'build tasks failed' }
        go -C $PomodoroSrc build -o (Join-Path $out 'pomo') ./cmd/uitest-server
        if ($LASTEXITCODE) { throw 'build pomodoro uitest-server failed' }
    } else {
        Write-Warning "no $TasksSrc\backend or $PomodoroSrc checkout: scenarios.sh will not run"
    }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
}
Copy-Item -Recurse prompts, migrations (Join-Path $out '.')
Copy-Item deploy\vm\*.sh $out
Set-Content -NoNewline -Encoding ascii (Join-Path $out 'VERSION') $ver

ssh $Target 'rm -rf ~/bot-release'
scp -q -r $out "${Target}:bot-release"
if ($LASTEXITCODE) { throw 'upload failed' }
ssh $Target 'cd ~/bot-release && sed -i ''s/\r$//'' *.sh && chmod +x *.sh core-service agent-service telegram-service agent-scenarios; chmod +x tasks pomo 2>/dev/null; bash diagnose.sh'
Write-Host "uploaded $ver to ${Target}:bot-release"
