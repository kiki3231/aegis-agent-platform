# D2 Engine failover drill (semi-auto): stop one engine; verify survivor readyz + LB Chat.
# Prerequisite: dual Engine + Envoy via deploy/docker-compose.yml
# Usage: .\scripts\drills\engine-failover.ps1
# Do NOT claim resume "30s RTO" unless a separate end-to-end kill-owner timing exists.

param(
    [string]$Victim = $(if ($env:AEGIS_DRILL_ENGINE) { $env:AEGIS_DRILL_ENGINE } else { "ap-engine-a" }),
    [string]$Survivor = $(if ($env:AEGIS_DRILL_SURVIVOR) { $env:AEGIS_DRILL_SURVIVOR } else { "ap-engine-b" }),
    [string]$LbAddr = $(if ($env:AEGIS_ENGINE_LB_GRPC) { $env:AEGIS_ENGINE_LB_GRPC } else { "127.0.0.1:50050" }),
    [switch]$SkipLoadProbe
)

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")
$Root = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Set-Location $Root

$Stamp = Get-Date -Format "yyyyMMdd-HHmmss"
$RecordDir = Join-Path $Root "docs/drills/records"
New-Item -ItemType Directory -Force -Path $RecordDir | Out-Null

Write-Host "== D2 Engine failover drill =="
Write-Host "Victim=$Victim Survivor=$Survivor LB=$LbAddr"
$started = Get-Date
Write-Host "start=$($started.ToString('o'))"

function Test-Readyz([string]$Container) {
    $out = Invoke-DrillCommand docker @("exec", $Container, "wget", "-qO-", "http://127.0.0.1:9091/readyz")
    return ($out | Out-String).Trim()
}

$victimReady0 = Test-Readyz $Victim
$survivorReady0 = Test-Readyz $Survivor
Write-Host "baseline victim_readyz=$victimReady0"
Write-Host "baseline survivor_readyz=$survivorReady0"
if (-not (Test-DrillReadyResponse $victimReady0) -or -not (Test-DrillReadyResponse $survivorReady0)) {
    throw "Both engines must be ready before the failover drill"
}

try {
    Invoke-DrillCommand docker @("stop", $Victim) | Out-Null
    Write-Host "Stopped $Victim"
    # Give Envoy STRICT_DNS / outlier ejection a moment to drop the dead endpoint.
    Start-Sleep -Seconds 8

    $survivorReady1 = Test-Readyz $Survivor
    Write-Host "after_stop survivor_readyz=$survivorReady1"

    $chatOk = "skipped"
    $chatDetail = ""
    if (-not $SkipLoadProbe) {
        Write-Host "Probing new Chat via LB gRPC ($LbAddr) with concurrency=1 requests=5 ..."
        Push-Location (Join-Path $Root "agent-engine")
        try {
            $probeOut = Invoke-DrillCommand go @("run", "./cmd/loadtest", "-addr", $LbAddr, "-concurrency", "1", "-requests", "5", "-timeout", "45s")
            $chatDetail = ($probeOut | Out-String).Trim()
            Write-Host $chatDetail
            # Require exact zero failures (avoid substring match on error_rate=0.3333).
            if ($chatDetail -match "ok=5\b" -and $chatDetail -match "fail=0\b") {
                $chatOk = "PASS"
            } else {
                $chatOk = "FAIL"
            }
        } catch {
            $chatOk = "FAIL"
            $chatDetail = $_.Exception.Message
            Write-Host "Chat probe error: $chatDetail"
        } finally {
            Pop-Location
        }
    }
} finally {
    Invoke-DrillCommand docker @("start", $Victim) | Out-Null
}

$ended = Get-Date
$elapsed = [math]::Round(($ended - $started).TotalSeconds, 2)
$readyPass = Test-DrillReadyResponse $survivorReady1
$pass = $readyPass -and ($chatOk -eq "PASS" -or $chatOk -eq "skipped")
$result = if (-not $pass) { "FAIL" } elseif ($SkipLoadProbe) { "PASS_READINESS_ONLY" } else { "PASS" }

$readyLabel = if ($readyPass) { "yes" } else { "no" }
$chatLabel = if ($chatOk -eq "PASS") { "yes" } elseif ($chatOk -eq "skipped") { "skipped" } else { "no" }

$recordPath = Join-Path $RecordDir "engine-failover-$Stamp.md"
$md = @"
# Engine failover drill record (D2)

**Date:** $($started.ToString('yyyy-MM-dd'))
**Scenario ID:** D2
**Environment:** Compose dual Engine + Envoy
**Result:** $result

## Steps

1. Baseline readyz: victim=``$victimReady0``; survivor=``$survivorReady0``
2. ``docker stop $Victim``
3. Survivor readyz=``$survivorReady1``
4. LB Chat probe ($LbAddr): $chatOk

## Observations

- Start: ``$($started.ToString('o'))``
- End: ``$($ended.ToString('o'))``
- Script wall-clock: ${elapsed}s (**not** an end-to-end 30s RTO claim)
- Chat summary:
``````
$chatDetail
``````

## Conclusion

- Survivor Engine readiness: $readyLabel
- New requests via LB succeeded: $chatLabel
- **Do not** write resume "30s RTO" unless a separate kill-owner E2E timing exists

## Restore

The script restarted ``$Victim`` after the probe.
"@
[System.IO.File]::WriteAllText($recordPath, $md, [System.Text.UTF8Encoding]::new($false))

Write-Host ""
Write-Host "result=$result record=$recordPath elapsed_sec=$elapsed"
Write-Host "Restored $Victim"
if (-not $pass) { exit 1 }
