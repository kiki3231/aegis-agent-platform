# D2b 合成孤儿 run 恢复观测，停一个实例后轮询 agent_runs 至终态。
# 合成 run 没有绑定 victim 的真实租约，结果不能证明实际 owner 丢失 RTO。
# 依赖 R0-3 后台续跑，无客户端重连也应到达终态。
# Usage:
#   .\scripts\drills\kill-owner-rto.ps1
#   .\scripts\drills\kill-owner-rto.ps1 -ThresholdSec 30
# 判定阈值写在脚本参数中，测出多少写多少，不口头宣称。

param(
    [string]$Victim = $(if ($env:AEGIS_DRILL_ENGINE) { $env:AEGIS_DRILL_ENGINE } else { "ap-engine-a" }),
    [string]$Survivor = $(if ($env:AEGIS_DRILL_SURVIVOR) { $env:AEGIS_DRILL_SURVIVOR } else { "ap-engine-b" }),
    [string]$Postgres = $(if ($env:AEGIS_DRILL_POSTGRES) { $env:AEGIS_DRILL_POSTGRES } else { "ap-postgres" }),
    [string]$PgUser = $(if ($env:POSTGRES_USER) { $env:POSTGRES_USER } else { "agent" }),
    [string]$PgDb = $(if ($env:POSTGRES_DB) { $env:POSTGRES_DB } else { "agent_platform" }),
    [string]$LbAddr = $(if ($env:AEGIS_ENGINE_LB_GRPC) { $env:AEGIS_ENGINE_LB_GRPC } else { "127.0.0.1:50050" }),
    [ValidateRange(0.001, 86400)]
    [double]$ThresholdSec = 30,
    [ValidateRange(1, 86400)]
    [int]$PollTimeoutSec = 180,
    [ValidateRange(1, 60000)]
    [int]$PollIntervalMs = 500
)

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")
$Root = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Set-Location $Root

$DrillTs = Get-Date -Format "yyyyMMdd-HHmmss"
$RecordDir = Join-Path $Root "docs/drills/records"
New-Item -ItemType Directory -Force -Path $RecordDir | Out-Null

Write-Host "== Synthetic orphan recovery observation (R0-5) =="
Write-Host "Victim=$Victim Survivor=$Survivor Postgres=$Postgres ThresholdSec=$ThresholdSec"

function Get-RunStatus([string]$RunId) {
    $q = "SELECT status FROM agent_runs WHERE id='$RunId';"
    $out = Invoke-DrillCommand docker @("exec", $Postgres, "psql", "-U", $PgUser, "-d", $PgDb, "-tAc", $q)
    return ($out | Out-String).Trim()
}

function Start-LongRun() {
    Push-Location (Join-Path $Root "agent-engine")
    try {
        $output = Invoke-DrillCommand go @("run", "./cmd/loadtest", "-addr", $LbAddr, "-concurrency", "1", "-requests", "1", "-timeout", "45s")
        $output | Out-Host
        if (($output | Out-String) -notmatch '\bok=1 fail=0\b') { throw "Seed load did not succeed" }
        $id = Invoke-DrillCommand docker @("exec", $Postgres, "psql", "-U", $PgUser, "-d", $PgDb, "-tAc", "SELECT id FROM agent_runs ORDER BY created_at DESC LIMIT 1;")
        return ($id | Out-String).Trim()
    } finally {
        Pop-Location
    }
}

# 基线：双实例 ready
$victimReady = (Invoke-DrillCommand docker @("exec", $Victim, "wget", "-qO-", "http://127.0.0.1:9091/readyz") | Out-String).Trim()
$survivorReady = (Invoke-DrillCommand docker @("exec", $Survivor, "wget", "-qO-", "http://127.0.0.1:9091/readyz") | Out-String).Trim()
Write-Host "baseline victim_readyz=$victimReady"
Write-Host "baseline survivor_readyz=$survivorReady"
if (-not (Test-DrillReadyResponse $victimReady) -or -not (Test-DrillReadyResponse $survivorReady)) {
    throw "Both engines must be ready before measuring recovery"
}

# 制造一笔可观察的 run（终态亦可：随后人工/脚本可扩展为卡住的 HITL；本批测「杀后扫描续跑或新请求可达」）
Write-Host "Seeding a Chat via LB to ensure DB has runs..."
$seedId = Start-LongRun
Write-Host "seed_run_id=$seedId"

# 插入一笔人工陈旧非终态 run（带可恢复检查点），专测无客户端续跑。
# JSON 走 PostgreSQL dollar-quote + stdin，避免 PowerShell/docker -c 吃掉双引号。
$syntheticId = "rto-$DrillTs"
if ([string]::IsNullOrWhiteSpace($syntheticId) -or $syntheticId -eq "rto-") {
    throw "synthetic run id empty; abort"
}
$insert = @"
INSERT INTO agent_runs (id, request_id, session_id, agent_id, agent_version, status, definition_snapshot, definition_hash, user_message, last_event_seq, created_at, updated_at)
VALUES ('$syntheticId', 'req-$DrillTs', 'sess-rto', 'rto', 1, 'RUNNING',
  `$snap`$ {"systemPrompt":"rto","model":"mock","temperature":0,"mode":"single","maxIterations":2} `$snap`$::jsonb,
  'rto', 'rto ping', 0, NOW() - INTERVAL '2 minutes', NOW() - INTERVAL '2 minutes')
ON CONFLICT (id) DO NOTHING;
INSERT INTO run_checkpoints (run_id, checkpoint_seq, kind, payload, created_at)
VALUES ('$syntheticId', 1, 'post_llm',
  `$cp`$ {"messages":[{"role":"assistant","content":"rto recovered"}],"iteration":1} `$cp`$::jsonb,
  NOW() - INTERVAL '2 minutes')
ON CONFLICT (run_id, checkpoint_seq) DO NOTHING;
"@
$sqlPath = Join-Path ([System.IO.Path]::GetTempPath()) ("kill-owner-rto-" + [guid]::NewGuid().ToString("N") + ".sql")
[System.IO.File]::WriteAllText($sqlPath, $insert)
try {
        Get-Content -LiteralPath $sqlPath -Raw -Encoding UTF8 | docker exec -i $Postgres psql -U $PgUser -d $PgDb -v ON_ERROR_STOP=1 | Out-Host
        if ($LASTEXITCODE -ne 0) { throw "Synthetic run setup failed with exit code $LASTEXITCODE" }
} finally {
    Remove-Item -LiteralPath $sqlPath -ErrorAction SilentlyContinue
}
$synStatus = Get-RunStatus $syntheticId
Write-Host "synthetic_run_id=$syntheticId status=$synStatus"
if ($synStatus -notmatch '^(RUNNING|RECOVERING)$') {
    throw "synthetic run insert failed (status='$synStatus'); abort before kill"
}

$killAt = Get-Date
Write-Host "kill_at=$($killAt.ToString('o'))"
try {
    Invoke-DrillCommand docker @("stop", $Victim) | Out-Null
    Write-Host "Stopped $Victim"

    $terminal = $false
    $finalStatus = ""
    $deadline = $killAt.AddSeconds($PollTimeoutSec)
    while ((Get-Date) -lt $deadline) {
        $finalStatus = Get-RunStatus $syntheticId
        if ($finalStatus -match '^(SUCCEEDED|FAILED|CANCELLED)$') {
            $terminal = $true
            break
        }
        Start-Sleep -Milliseconds $PollIntervalMs
    }
    $doneAt = Get-Date
    $elapsedSec = [math]::Round(($doneAt - $killAt).TotalSeconds, 3)
} finally {
    Invoke-DrillCommand docker @("start", $Victim) | Out-Null
}

$pass = $false
$verdict = "FAIL"
$reason = ""
if (-not $terminal) {
    $reason = "timeout after ${PollTimeoutSec}s; last_status=$finalStatus"
} elseif ($elapsedSec -le $ThresholdSec) {
    $pass = $true
    $verdict = "PASS_ORPHAN_RECOVERY"
    $reason = "terminal=$finalStatus within threshold ${ThresholdSec}s (measured ${elapsedSec}s)"
} else {
    $verdict = "FAIL_THRESHOLD"
    $reason = "terminal=$finalStatus but observed interval ${elapsedSec}s exceeds threshold ${ThresholdSec}s"
}

$recordPath = Join-Path $RecordDir "kill-owner-rto-$DrillTs.md"
$md = @"
# Synthetic orphan recovery observation (R0-5)

**Date:** $DrillTs  
**Victim:** ``$Victim``  
**Survivor:** ``$Survivor``  
**Synthetic run:** ``$syntheticId``  
**Threshold (script):** ${ThresholdSec}s  
**Measured wall clock (kill → terminal):** **${elapsedSec}s**  
**Final status:** ``$finalStatus``  
**Verdict:** **$verdict**

## Timeline

| Instant | Value |
| --- | --- |
| kill_at | $($killAt.ToString('o')) |
| done_at | $($doneAt.ToString('o')) |
| elapsed_sec | $elapsedSec |
| poll_timeout_sec | $PollTimeoutSec |

## Baseline

- victim_readyz: ``$victimReady``
- survivor_readyz: ``$survivorReady``
- seed_run_id: ``$seedId``

## Judgment

$reason

- The synthetic run has no verified lease association with ``$Victim``.
- This observation covers orphan scanning and terminal progress during an instance outage.
- A terminal result can be SUCCEEDED, FAILED or CANCELLED and does not establish business success.
- The script enforces the configured threshold of ``$ThresholdSec`` seconds.
- Actual owner-loss RTO requires an in-flight run with a verified victim lease and independent timing.

## Environment

- Compose dual Engine + Envoy LB ``$LbAddr``
- Recovery scanner + Resumer must be enabled (R0-3)
"@

Set-Content -Path $recordPath -Value $md -Encoding UTF8
Write-Host "wrote $recordPath"
Write-Host "verdict=$verdict elapsed_sec=$elapsedSec final_status=$finalStatus"
if (-not $pass) { exit 1 }
