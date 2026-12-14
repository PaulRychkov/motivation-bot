param([switch]$WebOnly)

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$frontend = Join-Path $repo 'chat-desktop\frontend'
$webdist = Join-Path $repo 'cmd\chat-service\webdist'

Push-Location $frontend
try {
    npm ci
    if ($LASTEXITCODE) { throw 'npm ci failed' }
    npm run build
    if ($LASTEXITCODE) { throw 'frontend build failed' }
} finally {
    Pop-Location
}
Remove-Item (Join-Path $webdist 'assets') -Recurse -Force -ErrorAction SilentlyContinue
Copy-Item (Join-Path $frontend 'dist\*') $webdist -Recurse -Force
if ($WebOnly) { return }

Push-Location (Join-Path $repo 'chat-desktop')
try {
    & "$env:USERPROFILE\go\bin\wails.exe" build -s
    if ($LASTEXITCODE) { throw 'desktop build failed' }
} finally {
    Pop-Location
}
Write-Host "built $repo\chat-desktop\build\bin\motivator-chat.exe"
