# Redis 中断演练（半自动）：stop Redis 后验证平台 fail-closed，不启动无锁执行。
# 前置：deploy/docker-compose.yml 已 up；Engine 依赖 REDIS。
# 用法：在仓库根目录执行 .\scripts\drills\redis-interrupt.ps1

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")
$Root = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Set-Location $Root

$ComposeFile = "deploy/docker-compose.yml"
$RedisContainer = "ap-redis"
$EngineHealth = $env:AEGIS_ENGINE_HEALTH
if (-not $EngineHealth) { $EngineHealth = "http://127.0.0.1:9091/metrics" }

Write-Host "== D1 Redis interrupt drill =="
Write-Host "Stopping $RedisContainer ..."
Invoke-DrillCommand docker @("stop", $RedisContainer) | Out-Null

Start-Sleep -Seconds 2

Write-Host "Probing engine metrics/health at $EngineHealth (expect process up, chat should fail-closed via gRPC) ..."
try {
    $resp = Invoke-WebRequest -Uri $EngineHealth -UseBasicParsing -TimeoutSec 5
    Write-Host "HTTP $($resp.StatusCode) from $EngineHealth (process still reachable)"
} catch {
    Write-Host "Probe note: $($_.Exception.Message)"
}

Write-Host ""
Write-Host "Manual check: send a Chat (Admin SSE or grpcurl) and confirm ERROR code=LEASE_UNAVAILABLE."
Write-Host "Do NOT claim success if Chat still executes tools/LLM without Redis."
Write-Host ""
Write-Host "Restore Redis:"
Write-Host "  docker start $RedisContainer"
Write-Host "  docker compose -f $ComposeFile ps"
