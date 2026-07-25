# 单 Engine 宕机演练（半自动）：stop 一个 engine，探测另一路径是否仍可用。
# 前置：双 Engine + Envoy 已在 compose 中运行。
# 用法：.\scripts\drills\engine-failover.ps1
# 注意：本脚本不自动断言 30s RTO；计时需人工填写演练记录。

$ErrorActionPreference = "Stop"
$Root = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Set-Location $Root

$Victim = $env:AEGIS_DRILL_ENGINE
if (-not $Victim) { $Victim = "ap-engine-a" }

$Probe = $env:AEGIS_ENGINE_LB
if (-not $Probe) { $Probe = "http://127.0.0.1:8080" }  # 按本机 Envoy/Admin 入口调整

Write-Host "== D2 Engine failover drill =="
Write-Host "Victim container: $Victim"
Write-Host "Probe URL: $Probe"
Write-Host "Recording wall clock start (fill RTO manually if you measure end-to-end)..."
$started = Get-Date
Write-Host "start=$($started.ToString('o'))"

docker stop $Victim | Out-Null
Write-Host "Stopped $Victim"

Start-Sleep -Seconds 3

try {
    $resp = Invoke-WebRequest -Uri $Probe -UseBasicParsing -TimeoutSec 10
    Write-Host "Probe HTTP $($resp.StatusCode)"
} catch {
    Write-Host "Probe result: $($_.Exception.Message)"
    Write-Host "If Envoy/Admin still routes new chats to the surviving engine, record PASS with evidence."
}

$ended = Get-Date
Write-Host "end=$($ended.ToString('o')) elapsed_sec=$(($ended - $started).TotalSeconds)"
Write-Host ""
Write-Host "Restore: docker start $Victim"
Write-Host "Do NOT write resume '30s RTO' unless this run (or a documented follow-up) measured it end-to-end."
