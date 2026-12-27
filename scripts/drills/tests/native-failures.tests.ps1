$ErrorActionPreference = "Stop"
$source = Split-Path $PSScriptRoot -Parent
$workspace = Join-Path ([System.IO.Path]::GetTempPath()) ("aegis-drill-tests-" + [guid]::NewGuid().ToString("N"))
$originalLocation = Get-Location
$failed = [System.Collections.Generic.List[string]]::new()

function Invoke-FakeDocker {
    $global:LASTEXITCODE = 0
    $arguments = @($args)
    if ($arguments[0] -eq "cp") {
        [System.IO.File]::WriteAllText($arguments[2], "isolated mock backup")
    } elseif ($arguments -contains "pg_restore") {
        $global:LASTEXITCODE = 9
        Write-Output "simulated restore failure"
    } elseif ($arguments -contains "-tAc") {
        $global:AegisDrillSelectCalls++
        if ($global:AegisDrillSelectCalls -eq 2) { Write-Output "0" } else { Write-Output "1" }
    } else {
        Write-Output "mock command succeeded"
    }
}

function Invoke-FakeKubectl {
    $global:LASTEXITCODE = 0
    if ($args -contains "undo") {
        $global:LASTEXITCODE = 7
        Write-Output "simulated rollout undo failure"
    } elseif ($args -contains "kustomize") {
        Write-Output "kind: Deployment"
    } else {
        Write-Output "mock command succeeded"
    }
}

function Assert-DrillRejectsFailedCommand([string]$Name, [hashtable]$Parameters) {
    $global:LASTEXITCODE = 0
    $global:AegisDrillSelectCalls = 0
    $rejected = $false
    try {
        & (Join-Path $workspace "scripts/drills/$Name") @Parameters | Out-Null
        $rejected = $LASTEXITCODE -ne 0
    } catch {
        $rejected = $true
    }
    if (-not $rejected) { $failed.Add("$Name accepted a failed required command") }
}

try {
    $directory = Join-Path $workspace "scripts/drills"
    New-Item -ItemType Directory -Path $directory -Force | Out-Null
    Copy-Item -Path (Join-Path $source "*.ps1") -Destination $directory
    Set-Alias -Name docker -Value Invoke-FakeDocker -Scope Script
    Set-Alias -Name kubectl -Value Invoke-FakeKubectl -Scope Script
    Assert-DrillRejectsFailedCommand "postgres-backup-restore.ps1" @{}
    Assert-DrillRejectsFailedCommand "k8s-rollout.ps1" @{ Apply = $true }
    if ($failed.Count -gt 0) { throw ($failed -join "`n") }
    Write-Output "PASS Required command failures cannot produce successful drill evidence"
} finally {
    Set-Location $originalLocation
    $resolved = [System.IO.Path]::GetFullPath($workspace)
    $temporaryRoot = [System.IO.Path]::GetFullPath([System.IO.Path]::GetTempPath())
    if (-not $resolved.StartsWith($temporaryRoot, [StringComparison]::OrdinalIgnoreCase) -or (Split-Path $resolved -Leaf) -notlike "aegis-drill-tests-*") {
        throw "Unsafe test cleanup path"
    }
    if (Test-Path -LiteralPath $resolved) { Remove-Item -LiteralPath $resolved -Recurse -Force }
    Remove-Variable -Name AegisDrillSelectCalls -Scope Global -ErrorAction SilentlyContinue
}
