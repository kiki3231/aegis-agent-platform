$ErrorActionPreference = "Stop"
$source = Split-Path $PSScriptRoot -Parent
$workspace = Join-Path ([System.IO.Path]::GetTempPath()) ("aegis-drill-tests-" + [guid]::NewGuid().ToString("N"))
$originalLocation = Get-Location
$previousTemp = [Environment]::GetEnvironmentVariable("TEMP", "Process")
$failed = [System.Collections.Generic.List[string]]::new()

function Invoke-FakeDocker {
    $global:LASTEXITCODE = 0
    $arguments = @($args)
    if ($arguments[0] -eq "cp") {
        [System.IO.File]::WriteAllText($arguments[2], "isolated mock backup")
    } elseif (($arguments -contains "pg_restore") -and $global:AegisDrillFailRestore) {
        $global:LASTEXITCODE = 9
        Write-Output "simulated restore failure"
    } elseif ($arguments[0] -eq "start") {
        $global:AegisDrillStartCalls++
        Write-Output "mock container restarted"
    } elseif ($arguments[0] -eq "stop" -and $global:AegisDrillFailStop) {
        $global:LASTEXITCODE = 8
        Write-Output "simulated container stop failure"
    } elseif (($arguments -contains "-tAc") -and $arguments[-1] -like "*FROM agent_runs*") {
        if ($arguments[-1] -like "SELECT id*") { Write-Output "seed-run" } else {
            $global:AegisDrillRunStatusCalls++
            if ($global:AegisDrillRunStatusCalls -eq 1) { Write-Output "RUNNING" } else {
                if ($global:AegisDrillSlowRecovery) { [System.Threading.Thread]::Sleep(20) }
                Write-Output "SUCCEEDED"
            }
        }
    } elseif ($arguments[0] -eq "stats") {
        Write-Output "0.01%|20MiB / 1GiB"
    } elseif ($arguments -contains "wget") {
        if ($arguments[-1] -like "*/readyz") {
            if ($global:AegisDrillNotReady) { Write-Output '{"status":"not_ready"}' } else { Write-Output '{"status":"ready"}' }
        } elseif ($global:AegisDrillMissingMetrics) { Write-Output "metrics unavailable" } else { Write-Output "go_goroutines 4`ngo_memstats_alloc_bytes 100" }
    } elseif ($arguments -contains "-tAc") {
        $global:AegisDrillSelectCalls++
        if ($global:AegisDrillSelectCalls -eq 2) { Write-Output "0" } else { Write-Output "1" }
    } else {
        Write-Output "mock command succeeded"
    }
}

function Invoke-FakeGo {
    $global:LASTEXITCODE = 0
    if ($global:AegisDrillFailLoad) { Write-Output "ok=0 fail=1 overloaded=0 rate_limited=0 error_rate=1.0000" } else { Write-Output "ok=1 fail=0 overloaded=0 rate_limited=0 error_rate=0.0000" }
}

function Invoke-FakeDrillSleep {}

function Invoke-FakeDrillWebRequest { [pscustomobject]@{ StatusCode = 200; Content = "mock process metrics" } }

function Invoke-FakeKubectl {
    $global:LASTEXITCODE = 0
    if (($args -contains "undo") -and $global:AegisDrillFailUndo) {
        $global:LASTEXITCODE = 7
        Write-Output "simulated rollout undo failure"
    } elseif ($args -contains "kustomize") {
        Write-Output "kind: Deployment"
    } else {
        Write-Output "mock command succeeded"
    }
}

function Assert-DrillOutcome([string]$Name, [hashtable]$Parameters, [bool]$ShouldFail, [bool]$RequireRestore = $false) {
    $global:LASTEXITCODE = 0
    $global:AegisDrillSelectCalls = 0
    $global:AegisDrillRunStatusCalls = 0
    $global:AegisDrillStartCalls = 0
    $rejected = $false
    try {
        & (Join-Path $workspace "scripts/drills/$Name") @Parameters | Out-Null
        $rejected = $LASTEXITCODE -ne 0
    } catch {
        $rejected = $true
    }
    if ($ShouldFail -and -not $rejected) { $failed.Add("$Name accepted a failed required command") }
    if (-not $ShouldFail -and $rejected) { $failed.Add("$Name rejected successful commands") }
    if ($RequireRestore -and $global:AegisDrillStartCalls -eq 0) { $failed.Add("$Name did not restore the originally running instance after a stop attempt") }
    if (-not $ShouldFail) {
        $prefix = [System.IO.Path]::GetFileNameWithoutExtension($Name)
        $records = @(Get-ChildItem -LiteralPath (Join-Path $workspace "docs/drills/records") -Filter "$prefix-*.md")
        if ($records.Count -eq 0) { $failed.Add("$Name produced no successful evidence") }
    }
}

try {
    # TEMP is absent on Linux runners. Every drill must still find a safe temp directory.
    [Environment]::SetEnvironmentVariable("TEMP", $null, "Process")
    $directory = Join-Path $workspace "scripts/drills"
    New-Item -ItemType Directory -Path $directory -Force | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $workspace "agent-engine") -Force | Out-Null
    Copy-Item -Path (Join-Path $source "*.ps1") -Destination $directory
    Set-Alias -Name docker -Value Invoke-FakeDocker -Scope Script
    Set-Alias -Name kubectl -Value Invoke-FakeKubectl -Scope Script
    Set-Alias -Name go -Value Invoke-FakeGo -Scope Script
    $global:AegisDrillFailRestore = $true
    $global:AegisDrillFailUndo = $true
    Assert-DrillOutcome "postgres-backup-restore.ps1" @{} $true
    Assert-DrillOutcome "k8s-rollout.ps1" @{ Apply = $true } $true
    $global:AegisDrillFailRestore = $false
    $global:AegisDrillFailUndo = $false
    Assert-DrillOutcome "postgres-backup-restore.ps1" @{} $false
    Assert-DrillOutcome "k8s-rollout.ps1" @{ Apply = $true } $false
    Set-Alias -Name Start-Sleep -Value Invoke-FakeDrillSleep -Scope Script
    $global:AegisDrillNotReady = $true
    Assert-DrillOutcome "engine-failover.ps1" @{ SkipLoadProbe = $true } $true
    $global:AegisDrillNotReady = $false
    Assert-DrillOutcome "engine-failover.ps1" @{ SkipLoadProbe = $true } $false
    $global:AegisDrillFailStop = $true
    Assert-DrillOutcome "engine-failover.ps1" @{ SkipLoadProbe = $true } $true $true
    Assert-DrillOutcome "kill-owner-rto.ps1" @{} $true $true
    Set-Alias -Name Invoke-WebRequest -Value Invoke-FakeDrillWebRequest -Scope Script
    $redisRejected = $false
    try { & (Join-Path $workspace "scripts/drills/redis-interrupt.ps1") | Out-Null } catch { $redisRejected = $true }
    if (-not $redisRejected) { $failed.Add("redis-interrupt.ps1 continued after failed fault injection") }
    Remove-Item Alias:Invoke-WebRequest
    $global:AegisDrillFailStop = $false
    Assert-DrillOutcome "kill-owner-rto.ps1" @{} $false $true
    $global:AegisDrillSlowRecovery = $true
    Assert-DrillOutcome "kill-owner-rto.ps1" @{ ThresholdSec = 0.01 } $true $true
    $global:AegisDrillSlowRecovery = $false
    Remove-Item Alias:Start-Sleep
    $global:AegisDrillMissingMetrics = $true
    $global:AegisDrillFailLoad = $false
    Assert-DrillOutcome "resource-leak-observe.ps1" @{ DurationSec = 1; IntervalSec = 1; RequestsPerWave = 1 } $true
    $global:AegisDrillMissingMetrics = $false
    $global:AegisDrillFailLoad = $true
    Assert-DrillOutcome "resource-leak-observe.ps1" @{ DurationSec = 1; IntervalSec = 1; RequestsPerWave = 1 } $true
    $global:AegisDrillFailLoad = $false
    Assert-DrillOutcome "resource-leak-observe.ps1" @{ DurationSec = 1; IntervalSec = 1; RequestsPerWave = 1 } $false
    if ($failed.Count -gt 0) { throw ($failed -join "`n") }
    Write-Output "PASS Required command failures cannot produce successful drill evidence"
} finally {
    [Environment]::SetEnvironmentVariable("TEMP", $previousTemp, "Process")
    Set-Location $originalLocation
    $resolved = [System.IO.Path]::GetFullPath($workspace)
    $temporaryRoot = [System.IO.Path]::GetFullPath([System.IO.Path]::GetTempPath())
    if (-not $resolved.StartsWith($temporaryRoot, [StringComparison]::OrdinalIgnoreCase) -or (Split-Path $resolved -Leaf) -notlike "aegis-drill-tests-*") {
        throw "Unsafe test cleanup path"
    }
    if (Test-Path -LiteralPath $resolved) { Remove-Item -LiteralPath $resolved -Recurse -Force }
    Remove-Variable -Name AegisDrillSelectCalls -Scope Global -ErrorAction SilentlyContinue
    Remove-Variable -Name AegisDrillFailRestore, AegisDrillFailUndo -Scope Global -ErrorAction SilentlyContinue
    Remove-Variable -Name AegisDrillMissingMetrics, AegisDrillFailLoad -Scope Global -ErrorAction SilentlyContinue
    Remove-Variable -Name AegisDrillNotReady, AegisDrillFailStop, AegisDrillRunStatusCalls -Scope Global -ErrorAction SilentlyContinue
    Remove-Variable -Name AegisDrillStartCalls -Scope Global -ErrorAction SilentlyContinue
    Remove-Variable -Name AegisDrillSlowRecovery -Scope Global -ErrorAction SilentlyContinue
}
