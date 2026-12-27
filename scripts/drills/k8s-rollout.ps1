# K8s rollout dry-run / evidence helper (stage 8 batch 3+)
# - With a live cluster: applies nothing by default; use -Apply to run rollout+undo and write a record.
# - Without a cluster: records BLOCKED after static kustomize validation.
# Usage:
#   .\scripts\drills\k8s-rollout.ps1
#   .\scripts\drills\k8s-rollout.ps1 -Apply

param(
    [switch]$Apply,
    [string]$Namespace = "aegis",
    [string]$Deployment = "agent-engine"
)

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")
$Root = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Set-Location $Root

$Stamp = Get-Date -Format "yyyyMMdd-HHmmss"
$RecordDir = Join-Path $Root "docs/drills/records"
New-Item -ItemType Directory -Force -Path $RecordDir | Out-Null
$started = Get-Date

Write-Host "== K8s rollout drill =="

$kustomizeOut = ""
$kustomizeOk = $false
try {
    $kustomizeOut = & kubectl kustomize deploy/k8s 2>&1 | Out-String
    if ($LASTEXITCODE -eq 0 -and $kustomizeOut -match "kind: Deployment") {
        $kustomizeOk = $true
        Write-Host "kustomize: OK"
    } else {
        Write-Host "kustomize: FAIL exit=$LASTEXITCODE"
    }
} catch {
    $kustomizeOut = $_.Exception.Message
    Write-Host "kustomize error: $kustomizeOut"
}

$clusterOk = $false
$clusterMsg = ""
try {
    $clusterMsg = & kubectl cluster-info 2>&1 | Out-String
    if ($LASTEXITCODE -eq 0) { $clusterOk = $true }
} catch {
    $clusterMsg = $_.Exception.Message
}

$result = "BLOCKED"
$steps = @()
$steps += "kubectl kustomize deploy/k8s => $(if ($kustomizeOk) { 'OK' } else { 'FAIL' })"
$steps += "cluster-info => $(if ($clusterOk) { 'OK' } else { 'NO_CLUSTER' })"

if (-not $kustomizeOk) {
    $result = "FAIL"
} elseif (-not $clusterOk) {
    $result = "BLOCKED"
    $steps += "Skipped apply/rollout/undo (no reachable API server)."
} elseif (-not $Apply) {
    $result = "DRY_RUN"
    $steps += "Cluster reachable but -Apply not set; no mutations performed."
} else {
    Write-Host "Applying kustomize and exercising rollout undo..."
    Invoke-DrillCommand kubectl @("apply", "-k", "deploy/k8s") | Out-Host
    Invoke-DrillCommand kubectl @("-n", $Namespace, "rollout", "status", "deploy/$Deployment", "--timeout=180s") | Out-Host
    Invoke-DrillCommand kubectl @("-n", $Namespace, "rollout", "undo", "deploy/$Deployment") | Out-Host
    Invoke-DrillCommand kubectl @("-n", $Namespace, "rollout", "status", "deploy/$Deployment", "--timeout=180s") | Out-Host
    $result = "PASS"
    $steps += "apply -k + rollout status + rollout undo => PASS"
}

$ended = Get-Date
$elapsed = [math]::Round(($ended - $started).TotalSeconds, 2)
$recordPath = Join-Path $RecordDir "k8s-rollout-$Stamp.md"
$md = @"
# K8s rollout drill record

**Date:** $($started.ToString('yyyy-MM-dd'))
**Result:** $result
**Elapsed:** ${elapsed}s

## Steps

$($steps | ForEach-Object { "- $_" } | Out-String)

## Cluster info (truncated)

``````
$(($clusterMsg -split "`n" | Select-Object -First 12) -join "`n")
``````

## Notes

- Manifests live under ``deploy/k8s/`` (Deployment/Service/PDB/readiness/RollingUpdate).
- ``BLOCKED`` / ``DRY_RUN`` are **not** evidence of a production rolling upgrade.
- Do not claim 30s RTO from this drill.
"@
[System.IO.File]::WriteAllText($recordPath, $md, [System.Text.UTF8Encoding]::new($false))
Write-Host "result=$result record=$recordPath"
if ($result -eq "FAIL") { exit 1 }
