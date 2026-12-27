# Builds the bot for the VM, uploads it to ~/bot-release there and runs the read-only diagnostic.
# Then, on the VM: bash ~/bot-release/release.sh (roll out).
param(
    [string]$Target = 'tt-k3s',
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
    foreach ($s in 'core-service', 'agent-service', 'telegram-service', 'chat-service') {
        go build -o (Join-Path $out $s) ".\cmd\$s"
        if ($LASTEXITCODE) { throw "build $s failed" }
    }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
}
Copy-Item -Recurse prompts, migrations (Join-Path $out '.')
Copy-Item deploy\vm\*.sh, docker-compose.yml $out
Set-Content -NoNewline -Encoding ascii (Join-Path $out 'VERSION') $ver

ssh @sshArgs $Target 'rm -rf ~/bot-release'
scp @sshArgs -q -r $out "${Target}:bot-release"
if ($LASTEXITCODE) { throw 'upload failed' }
ssh @sshArgs $Target 'cd ~/bot-release && sed -i ''s/\r$//'' *.sh && chmod +x *.sh core-service agent-service telegram-service chat-service; bash diagnose.sh'
Write-Host "uploaded $ver to ${Target}:bot-release"
