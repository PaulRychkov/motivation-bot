param([string]$Work = "$env:USERPROFILE\pomotest\evals", [string]$Key = '')
(Get-Process -Id $PID).PriorityClass = 'BelowNormal'
$in = "$Work\in"; $src = "$Work\src"; $out = "$Work\out"; $over = "$Work\overlay"
function Stop-Build($text) { "BUILD FAILED: $text"; exit 1 }
function Reset-Dir($path) {
    if (Test-Path $path) { Remove-Item $path -Recurse -Force -Confirm:$false }
    New-Item -ItemType Directory $path | Out-Null
}
for ($i = 0; $i -lt 40; $i++) {
    $free = [int]((Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory / 1024)
    if ($free -ge 3000) { break }
    "waiting for memory, free $free MB"; Start-Sleep 15
}
"free RAM $free MB, free disk $([math]::Round((Get-PSDrive C).Free / 1GB, 1)) GB"
foreach ($d in $src, $out, $over) { Reset-Dir $d }
foreach ($n in 'bot', 'tasks', 'pomodoro') {
    New-Item -ItemType Directory "$src\$n" | Out-Null
    tar -xzf "$in\$n.tgz" -C "$src\$n"
    if ($LASTEXITCODE) { Stop-Build "unpack $n" }
}
New-Item -ItemType Directory "$src\pomodoro\cmd\evalserver" -Force | Out-Null
Copy-Item "$src\bot\cmd\agent-eval\_pomodoro\main.go" "$src\pomodoro\cmd\evalserver\main.go"

$env:GOFLAGS = '-p=4'; $env:GOMAXPROCS = '4'
Set-Location "$src\bot"
$version = (go env GOVERSION)
$origin = (go env GOROOT)
if (-not $origin) { Stop-Build 'go env GOROOT' }
$goroot = "$Work\goroot-$version"
if (-not (Test-Path "$goroot\bin\go.exe")) {
    "copy toolchain $version from $origin"
    robocopy $origin $goroot /E /A-:R /NFL /NDL /NJH /NJS /NP | Out-Null
    if ($LASTEXITCODE -ge 8) { Stop-Build "copy toolchain: $LASTEXITCODE" }
}
$env:GOROOT = $goroot; $env:GOTOOLCHAIN = 'local'
$go = "$goroot\bin\go.exe"

function Edit-Source($path, $pattern, $replacement, $target) {
    $text = [IO.File]::ReadAllText($path)
    $count = [regex]::Matches($text, $pattern).Count
    if ($count -ne 1) { Stop-Build "clock patch: $count matches of $pattern in $path" }
    [IO.File]::WriteAllText($target, [regex]::Replace($text, $pattern, $replacement))
}
Edit-Source "$goroot\src\time\time.go" '(?m)^([ \t]*)(sec, nsec, mono := (?:runtimeNow|now)\(\))(\r?\n)' '${1}${2}${3}${1}sec += evalShift${3}' "$over\time.go"
Edit-Source "$goroot\src\crypto\tls\common.go" 't = time\.Now\b' 't = time.EvalRealNow' "$over\tls_common.go"
$replace = @{
    "$goroot\src\time\time.go"         = "$over\time.go"
    "$goroot\src\time\evalshift.go"    = "$src\bot\cmd\agent-eval\_clock\evalshift.go"
    "$goroot\src\crypto\tls\common.go" = "$over\tls_common.go"
}
[IO.File]::WriteAllText("$over\overlay.json", (@{ Replace = $replace } | ConvertTo-Json -Depth 4))

& "$goroot\bin\gofmt.exe" -l .\cmd\agent-eval
& $go vet ./cmd/agent-eval
if ($LASTEXITCODE) { Stop-Build 'vet bot' }

$env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
$targets = @(
    @{ dir = "$src\bot"; pkg = './cmd/agent-eval'; name = 'agent-eval' },
    @{ dir = "$src\tasks"; pkg = './cmd/tasks'; name = 'tasks' },
    @{ dir = "$src\pomodoro"; pkg = './cmd/evalserver'; name = 'evalserver' }
)
foreach ($t in $targets) {
    Set-Location $t.dir
    if ($t.name -eq 'evalserver') {
        & $go vet $t.pkg
        if ($LASTEXITCODE) { Stop-Build "vet $($t.name)" }
    }
    & $go build -overlay "$over\overlay.json" -tags timetzdata -trimpath -ldflags '-s -w' -o "$out\$($t.name)" $t.pkg
    if ($LASTEXITCODE) { Stop-Build "build $($t.name)" }
    "built $($t.name) $([math]::Round((Get-Item "$out\$($t.name)").Length / 1MB, 1)) MB"
}
Set-Location $Work
foreach ($d in $src, $over, $in) { Remove-Item $d -Recurse -Force -Confirm:$false }
[IO.File]::WriteAllText("$out\key", $Key)
"BUILD OK"
