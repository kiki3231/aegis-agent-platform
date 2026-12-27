function Invoke-DrillCommand {
    param(
        [Parameter(Mandatory = $true)][string]$FilePath,
        [Parameter(Mandatory = $true)][string[]]$Arguments
    )
    $output = & $FilePath @Arguments 2>&1
    $exitCode = $LASTEXITCODE
    if ($exitCode -ne 0) {
        $detail = ($output | Out-String).Trim()
        throw "Required command $FilePath failed with exit code $exitCode. $detail"
    }
    $output
}

function Test-DrillReadyResponse([string]$Response) {
    try {
        return (($Response | ConvertFrom-Json).status -ceq "ready")
    } catch {
        return $false
    }
}
