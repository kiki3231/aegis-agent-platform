param(
    [string]$ComposeFile = (Join-Path $PSScriptRoot "../../../deploy/docker-compose.yml")
)

$ErrorActionPreference = "Stop"
$variables = @("POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB")
$previous = @{}
foreach ($name in $variables) { $previous[$name] = [Environment]::GetEnvironmentVariable($name, "Process") }
$envFile = [System.IO.Path]::GetTempFileName()
try {
    $env:POSTGRES_USER = "ingest_verify"
    $env:POSTGRES_DB = "ingest_verify_db"
    $env:POSTGRES_PASSWORD = "test pass'word:@/?\value"
    $raw = & docker compose --env-file $envFile -f $ComposeFile config --format json
    if ($LASTEXITCODE -ne 0) { throw "Compose configuration failed" }
    $config = ($raw | Out-String) | ConvertFrom-Json
    foreach ($name in @("ingest", "engine-a", "engine-b")) {
        $service = $config.services.$name.environment
        if ($service.PGUSER -ne $env:POSTGRES_USER -or $service.PGDATABASE -ne $env:POSTGRES_DB -or $service.PGPASSWORD -ne $env:POSTGRES_PASSWORD) {
            throw "$name does not use the configured PostgreSQL identity"
        }
        if ($service.POSTGRES_DSN -ne "host=postgres port=5432 sslmode=disable") {
            throw "$name must keep credentials in separate environment variables"
        }
    }
    $healthcheck = $config.services.postgres.healthcheck.test -join " "
    if ($healthcheck -notmatch 'POSTGRES_USER' -or $healthcheck -notmatch 'POSTGRES_DB') {
        throw "PostgreSQL healthcheck ignores configured identity"
    }
    Write-Output "PASS Compose PostgreSQL identity and special-character password"
} finally {
    foreach ($name in $variables) { [Environment]::SetEnvironmentVariable($name, $previous[$name], "Process") }
    Remove-Item -LiteralPath $envFile
}
