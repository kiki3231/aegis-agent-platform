# Sustained resource observation during load (stage 8).
# Samples docker stats + Engine Prometheus go_* metrics while repeating loadtest.
# Writes a record; does NOT auto-claim "no sustained leak" — human reviews trend.
#
# Usage (Compose dual Engine + Envoy up; RATE_LIMIT_ENABLED=false recommended):
#   .\scripts\drills\resource-leak-observe.ps1
#   .\scripts\drills\resource-leak-observe.ps1 -DurationSec 300 -IntervalSec 20 -Concurrency 50

param(
    [ValidateRange(1, 2147483647)][int]$DurationSec = 300,
    [ValidateRange(1, 2147483647)][int]$IntervalSec = 20,
    [ValidateRange(1, 2147483647)][int]$Concurrency = 50,
    [ValidateRange(1, 2147483647)][int]$RequestsPerWave = 100,
    [string]$LbAddr = $(if ($env:AEGIS_ENGINE_LB_GRPC) { $env:AEGIS_ENGINE_LB_GRPC } else { "127.0.0.1:50050" }),
    [string]$MetricsA = $(if ($env:AEGIS_ENGINE_A_METRICS) { $env:AEGIS_ENGINE_A_METRICS } else { "" }),
    [string]$MetricsB = $(if ($env:AEGIS_ENGINE_B_METRICS) { $env:AEGIS_ENGINE_B_METRICS } else { "" })
)

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")
$Root = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Set-Location $Root

$Stamp = Get-Date -Format "yyyyMMdd-HHmmss"
$RecordDir = Join-Path $Root "docs/drills/records"
$ArtDir = Join-Path $Root "artifacts/leak-observe/$Stamp"
New-Item -ItemType Directory -Force -Path $RecordDir, $ArtDir | Out-Null

Write-Host "== resource leak observe =="
Write-Host "duration=${DurationSec}s interval=${IntervalSec}s concurrency=$Concurrency wavesize=$RequestsPerWave lb=$LbAddr"

function Get-PromValue([string]$Text, [string]$Metric) {
    # Match bare metric line (no labels) first, else first labeled sample.
    $reBare = "(?m)^" + [regex]::Escape($Metric) + "\s+([0-9.eE+-]+)\s*$"
    $m = [regex]::Match($Text, $reBare)
    if ($m.Success) { return [double]$m.Groups[1].Value }
    $reLabeled = "(?m)^" + [regex]::Escape($Metric) + "\{[^}]*\}\s+([0-9.eE+-]+)"
    $m2 = [regex]::Match($Text, $reLabeled)
    if ($m2.Success) { return [double]$m2.Groups[1].Value }
    return $null
}

function Sample-Engine([string]$Name, [string]$MetricsUrl) {
    $cpu = ""; $mem = ""
    $sampleErrors = [System.Collections.Generic.List[string]]::new()
    try {
        $line = Invoke-DrillCommand docker @("stats", $Name, "--no-stream", "--format", "{{.CPUPerc}}|{{.MemUsage}}")
        if ($line) {
            $parts = ($line | Out-String).Trim() -split "\|"
            if ($parts.Length -ge 2) { $cpu = $parts[0]; $mem = $parts[1] }
        }
    } catch { $sampleErrors.Add($_.Exception.Message) }
    $goroutines = $null
    $alloc = $null
    # Prefer docker exec metrics (engines do not publish 9091 to host by default).
    try {
        $body = if ($MetricsUrl) {
            (Invoke-WebRequest -Uri $MetricsUrl -UseBasicParsing -TimeoutSec 5).Content
        } else {
            Invoke-DrillCommand docker @("exec", $Name, "wget", "-qO-", "http://127.0.0.1:9091/metrics") | Out-String
        }
        if ($body) {
            $goroutines = Get-PromValue $body "go_goroutines"
            $alloc = Get-PromValue $body "go_memstats_alloc_bytes"
        }
    } catch { $sampleErrors.Add($_.Exception.Message) }
    return [pscustomobject]@{
        ts         = (Get-Date).ToString("o")
        name       = $Name
        cpu        = $cpu
        mem        = $mem
        goroutines = $goroutines
        alloc_bytes = $alloc
        errors     = $sampleErrors -join " | "
    }
}

$samples = New-Object System.Collections.Generic.List[object]
$loadOut = New-Object System.Collections.Generic.List[string]
$started = Get-Date
$deadline = $started.AddSeconds($DurationSec)
$wave = 0
$loadFailures = 0

while ((Get-Date) -lt $deadline) {
    $wave++
    Write-Host "-- wave $wave sample+load --"
    $samples.Add((Sample-Engine "ap-engine-a" $MetricsA)) | Out-Null
    $samples.Add((Sample-Engine "ap-engine-b" $MetricsB)) | Out-Null

    Push-Location (Join-Path $Root "agent-engine")
    try {
        $out = Invoke-DrillCommand go @("run", "./cmd/loadtest", "-addr", $LbAddr, "-concurrency", "$Concurrency", "-requests", "$RequestsPerWave", "-timeout", "60s") | Out-String
        if ($out -notmatch "\bok=$RequestsPerWave\b" -or $out -notmatch '\bfail=0\b') { $loadFailures++ }
        $loadOut.Add(("wave={0}`n{1}" -f $wave, $out.Trim())) | Out-Null
        Write-Host ($out.Trim())
    } catch {
        $loadFailures++
        $loadOut.Add(("wave={0}`n{1}" -f $wave, $_.Exception.Message)) | Out-Null
    } finally {
        Pop-Location
    }

    $remain = ($deadline - (Get-Date)).TotalSeconds
    if ($remain -le 0) { break }
    $sleep = [Math]::Min($IntervalSec, [Math]::Max(1, [int]$remain))
    Start-Sleep -Seconds $sleep
}

# Final sample after last wave
$samples.Add((Sample-Engine "ap-engine-a" $MetricsA)) | Out-Null
$samples.Add((Sample-Engine "ap-engine-b" $MetricsB)) | Out-Null

$csvPath = Join-Path $ArtDir "samples.csv"
$samples | Export-Csv -Path $csvPath -NoTypeInformation -Encoding UTF8
$loadPath = Join-Path $ArtDir "load-waves.txt"
($loadOut -join "`n`n") | Set-Content -Path $loadPath -Encoding UTF8

function Summarize([string]$Engine) {
    $xs = $samples | Where-Object { $_.name -eq $Engine }
    $g0 = ($xs | Select-Object -First 1).goroutines
    $g1 = ($xs | Select-Object -Last 1).goroutines
    $a0 = ($xs | Select-Object -First 1).alloc_bytes
    $a1 = ($xs | Select-Object -Last 1).alloc_bytes
    $mem0 = ($xs | Select-Object -First 1).mem
    $mem1 = ($xs | Select-Object -Last 1).mem
    return [pscustomobject]@{
        engine = $Engine
        samples = $xs.Count
        goroutines_first = $g0
        goroutines_last = $g1
        alloc_first = $a0
        alloc_last = $a1
        mem_first = $mem0
        mem_last = $mem1
    }
}

$sumA = Summarize "ap-engine-a"
$sumB = Summarize "ap-engine-b"
$ended = Get-Date
$elapsed = [math]::Round(($ended - $started).TotalSeconds, 1)

# Heuristic only: flag if goroutines grow >50% and abs delta > 100 across window.
function TrendNote($sum) {
    if ($null -eq $sum.goroutines_first -or $null -eq $sum.goroutines_last) {
        return "insufficient_metrics"
    }
    $delta = $sum.goroutines_last - $sum.goroutines_first
    $ratio = if ($sum.goroutines_first -gt 0) { $sum.goroutines_last / $sum.goroutines_first } else { 0 }
    if ($delta -gt 100 -and $ratio -gt 1.5) { return "GROWTH_SUSPECT" }
    return "STABLE_OR_MILD"
}

$noteA = TrendNote $sumA
$noteB = TrendNote $sumB
# Pass = observation completed with metrics; "no sustained leak" only if both STABLE_OR_MILD
$invalidSamples = @($samples | Where-Object { $null -eq $_.goroutines -or $null -eq $_.alloc_bytes -or -not $_.cpu -or -not $_.mem -or $_.errors }).Count
$result = if ($samples.Count -ge 4 -and $wave -gt 0 -and $invalidSamples -eq 0 -and $loadFailures -eq 0) { "PASS_OBSERVED" } else { "FAIL" }
$claimNoLeak = ($result -eq "PASS_OBSERVED" -and $noteA -eq "STABLE_OR_MILD" -and $noteB -eq "STABLE_OR_MILD")

$recordPath = Join-Path $RecordDir "resource-leak-observe-$Stamp.md"
$md = @"
# Resource observation record

**Date:** $($started.ToString('yyyy-MM-dd'))
**Result:** $result
**Window:** ${elapsed}s (requested ${DurationSec}s); interval ${IntervalSec}s
**Load:** concurrency=$Concurrency requests/wave=$RequestsPerWave lb=``$LbAddr``
**Failed load waves:** $loadFailures
**Invalid samples:** $invalidSamples
**Claim no sustained leak:** $(if ($claimNoLeak) { "SUPPORTED_BY_THIS_WINDOW" } else { "NOT_SUPPORTED" })

## Engine A

- samples=$($sumA.samples) trend=$noteA
- goroutines: $($sumA.goroutines_first) -> $($sumA.goroutines_last)
- alloc_bytes: $($sumA.alloc_first) -> $($sumA.alloc_last)
- docker mem: $($sumA.mem_first) -> $($sumA.mem_last)

## Engine B

- samples=$($sumB.samples) trend=$noteB
- goroutines: $($sumB.goroutines_first) -> $($sumB.goroutines_last)
- alloc_bytes: $($sumB.alloc_first) -> $($sumB.alloc_last)
- docker mem: $($sumB.mem_first) -> $($sumB.mem_last)

## Artifacts

- ``$csvPath``
- ``$loadPath``

## Notes

- This is a **bounded window** observation (not multi-hour soak).
- ``GROWTH_SUSPECT`` requires follow-up; do not write resume "no leak" if either engine suspects growth.
- Do not claim 30s RTO / retrieval p95 / production Recall@5 from this drill.
"@
[System.IO.File]::WriteAllText($recordPath, $md, [System.Text.UTF8Encoding]::new($false))

Write-Host "result=$result claim_no_leak=$claimNoLeak record=$recordPath"
Write-Host "A=$noteA B=$noteB"
if ($result -eq "FAIL") { exit 1 }
