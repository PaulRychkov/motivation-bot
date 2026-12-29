$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot

$tools = "$env:USERPROFILE\android-tools"
$env:JAVA_HOME = (Get-ChildItem "$tools\jdk-extract" -Directory | Sort-Object Name -Descending | Select-Object -First 1).FullName
$env:ANDROID_HOME = "$tools\sdk"
$gradle = (Get-ChildItem "$tools\gradle-*\bin\gradle.bat" | Sort-Object FullName -Descending | Select-Object -First 1).FullName
foreach ($p in @($env:JAVA_HOME, $env:ANDROID_HOME, $gradle)) {
    if (-not $p -or -not (Test-Path $p)) { throw "the Android tools are missing in $tools" }
}
if (-not (Test-Path "$repo\android\sync.properties")) { throw 'android\sync.properties (url, token, ingest_token, chat_id) is missing' }
foreach ($key in 'url', 'token', 'ingest_token', 'chat_id') {
    if (-not (Select-String -Path "$repo\android\sync.properties" -Pattern "^$key=\S" -Quiet)) { throw "android\sync.properties has no $key" }
}
$phoneFocus = Join-Path (Split-Path -Parent $repo) 'phone-focus'
if (-not (Test-Path "$phoneFocus\android\app\libs\focus.aar")) { throw "build focus.aar in $phoneFocus first" }

$versionFile = "$repo\android\version.properties"
$buildNumber = [int](Select-String -Path $versionFile -Pattern '^build=(\d+)').Matches.Groups[1].Value + 1
Set-Content -Path $versionFile -Value "build=$buildNumber" -Encoding ascii
Write-Host "== version 1.0.$buildNumber =="

& $gradle -p "$repo\android" assembleRelease
if ($LASTEXITCODE -ne 0) { throw 'gradle failed' }
Write-Host "APK: $repo\android\app\build\outputs\apk\release\app-release.apk"
