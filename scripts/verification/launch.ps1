#requires -Version 7.0
[CmdletBinding()]
param([Parameter(Mandatory = $true)][string]$EvidenceDirectory)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$repository = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../..'))
$evidence = [System.IO.Path]::GetFullPath($EvidenceDirectory)
$binaries = Join-Path $evidence 'bin'
New-Item -ItemType Directory -Force -Path $binaries | Out-Null
$checks = [System.Collections.Generic.List[object]]::new()
$shell = (Get-Process -Id $PID).Path
if (Test-Path -LiteralPath (Join-Path $evidence 'state.json')) { throw 'Evidence directory already contains a stack state. Use stack.py for lifecycle operations or select a new directory.' }

function Invoke-StackBuildCheck {
    param([string]$Name, [string]$Directory, [string]$Command, [string[]]$Arguments, [int]$TimeoutSeconds = 900)
    $log = Join-Path $evidence "$Name.log"
    $quotedCommand = "'" + $Command.Replace("'", "''") + "'"
    $quotedArguments = @($Arguments | ForEach-Object { "'" + $_.Replace("'", "''") + "'" })
    $expression = "& $quotedCommand " + ($quotedArguments -join ' ') + '; exit $LASTEXITCODE'
    $start = [System.Diagnostics.ProcessStartInfo]::new()
    $start.FileName = $shell
    $start.WorkingDirectory = Join-Path $repository $Directory
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.StandardOutputEncoding = [System.Text.UTF8Encoding]::new($false)
    $start.StandardErrorEncoding = [System.Text.UTF8Encoding]::new($false)
    foreach ($argument in @('-NoProfile','-NonInteractive','-Command',$expression)) { $start.ArgumentList.Add($argument) }
    $process = [System.Diagnostics.Process]::new()
    $process.StartInfo = $start
    $timer = [System.Diagnostics.Stopwatch]::StartNew()
    Write-Host "Running $Name"
    [void]$process.Start()
    $stdout = $process.StandardOutput.ReadToEndAsync()
    $stderr = $process.StandardError.ReadToEndAsync()
    $passed = $false
    try {
        if (-not $process.WaitForExit($TimeoutSeconds * 1000)) {
            $process.Kill($true)
            $process.WaitForExit()
            throw "$Name timed out after ${TimeoutSeconds}s"
        }
        if ($process.ExitCode -ne 0) { throw "$Name failed with exit code $($process.ExitCode)" }
        $passed = $true
    } finally {
        [System.IO.File]::WriteAllText($log, $stdout.GetAwaiter().GetResult() + "`n" + $stderr.GetAwaiter().GetResult())
        $checks.Add([pscustomobject]@{ name=$Name; passed=$passed; seconds=$timer.Elapsed.TotalSeconds; log=$log })
        $process.Dispose()
    }
}

$previousEnvironment = @{}
try {
    Invoke-StackBuildCheck 'source-commit' '.' 'git' @('rev-parse','HEAD') 30
    $sha = (Get-Content -LiteralPath (Join-Path $evidence 'source-commit.log') -Raw).Trim()
    if ($sha -notmatch '^[0-9a-f]{40}$') { throw 'Could not determine the verified commit' }
    Invoke-StackBuildCheck 'source-status-before' '.' 'git' @('status','--porcelain=v1','--untracked-files=normal') 30
    Invoke-StackBuildCheck 'console-ci' 'agent-console' 'npm' @('ci')
    Invoke-StackBuildCheck 'console-test' 'agent-console' 'npm' @('test')
    Invoke-StackBuildCheck 'console-build' 'agent-console' 'npm' @('run','build')
    Invoke-StackBuildCheck 'admin-verify' 'agent-admin' 'mvn' @('--batch-mode','--no-transfer-progress','verify')
    $jars = @(Get-ChildItem (Join-Path $repository 'agent-admin/target') -Filter 'agent-admin-*.jar' -File)
    if ($jars.Count -ne 1) { throw 'Expected exactly one verified executable Admin jar' }
    Copy-Item -LiteralPath $jars[0].FullName -Destination (Join-Path $binaries 'admin.jar')
    foreach ($name in @('GOOS','GOARCH','CGO_ENABLED')) { $previousEnvironment[$name] = [Environment]::GetEnvironmentVariable($name) }
    $env:GOOS = 'linux'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    Invoke-StackBuildCheck 'engine-build' 'agent-engine' 'go' @('build','-trimpath','-o',(Join-Path $binaries 'engine'),'./cmd')
    Invoke-StackBuildCheck 'ingest-build' 'agent-ingest' 'go' @('build','-trimpath','-o',(Join-Path $binaries 'ingest'),'./cmd')
    Invoke-StackBuildCheck 'mcp-build' 'agent-engine' 'go' @('build','-trimpath','-o',(Join-Path $binaries 'mcp-demo'),'./cmd/mcp-demo-server')
    foreach ($name in $previousEnvironment.Keys) { [Environment]::SetEnvironmentVariable($name,$previousEnvironment[$name]) }
    Invoke-StackBuildCheck 'source-commit-after' '.' 'git' @('rev-parse','HEAD') 30
    $endingSha = (Get-Content -LiteralPath (Join-Path $evidence 'source-commit-after.log') -Raw).Trim()
    if ($endingSha -ne $sha) { throw 'Source commit changed during the build. Use a stable checkout and rebuild.' }
    Invoke-StackBuildCheck 'source-status-after' '.' 'git' @('status','--porcelain=v1','--untracked-files=normal') 30
    $sourceBefore = (Get-Content -LiteralPath (Join-Path $evidence 'source-status-before.log') -Raw).Trim()
    $sourceAfter = (Get-Content -LiteralPath (Join-Path $evidence 'source-status-after.log') -Raw).Trim()
    [pscustomobject]@{ commit=$sha; created_at=(Get-Date).ToUniversalTime().ToString('o'); source=[pscustomobject]@{ status_before=$sourceBefore; status_after=$sourceAfter; clean_before=[string]::IsNullOrWhiteSpace($sourceBefore); clean_after=[string]::IsNullOrWhiteSpace($sourceAfter) }; checks=$checks.ToArray(); binaries=@(Get-ChildItem $binaries -File | Where-Object Name -ne 'manifest.json' | ForEach-Object { [pscustomobject]@{ name=$_.Name; sha256=(Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash } }) } |
        ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $binaries 'manifest.json') -Encoding utf8
    # Leave room for every bounded capture and cleanup command after a startup
    # timeout. Terminating Python during recovery could orphan owned resources.
    Invoke-StackBuildCheck 'stack-launch' '.' 'python' @((Join-Path $PSScriptRoot 'stack.py'),'launch','--state',(Join-Path $evidence 'state.json'),'--binaries',$binaries) 3600
    Get-Content -LiteralPath (Join-Path $evidence 'state.json') -Raw | Write-Output
} finally {
    foreach ($name in $previousEnvironment.Keys) { [Environment]::SetEnvironmentVariable($name,$previousEnvironment[$name]) }
    [pscustomobject]@{ checks=$checks.ToArray(); completed_at=(Get-Date).ToUniversalTime().ToString('o') } |
        ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $evidence 'build-checks.json') -Encoding utf8
}
