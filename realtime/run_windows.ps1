$ErrorActionPreference = "Stop"
$erlBin = "C:\Program Files\Erlang OTP\bin"
$erlc = Join-Path $erlBin "erlc.exe"
$erl = Join-Path $erlBin "erl.exe"

Set-Location $PSScriptRoot
New-Item -ItemType Directory -Force -Path "ebin", "data" | Out-Null
& $erlc -o ebin (Get-ChildItem "src\*.erl" | ForEach-Object { $_.FullName })
Copy-Item -Force "src\billboard_realtime.app.src" "ebin\billboard_realtime.app"
Write-Host "Compiled billboard_realtime successfully."
if (-not $env:PORT) { $env:PORT = "8081" }
if (-not $env:INTERNAL_SECRET) { $env:INTERNAL_SECRET = "dev-internal-secret" }
if (-not $env:BELL_DETS_PATH) { $env:BELL_DETS_PATH = (Join-Path $PSScriptRoot "data\bells.dets") }
& $erl -noshell -pa ebin -eval "application:ensure_all_started(billboard_realtime), io:format(\"billboard-realtime ready on :~s~n\", [os:getenv(\"PORT\", \"8081\")]), receive stop -> ok end."
