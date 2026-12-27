param(
    [string]$ComposeFile = (Join-Path $PSScriptRoot "../../../deploy/docker-compose.yml")
)

$ErrorActionPreference = "Stop"
$variables = @("POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB", "EMBED_BASE_URL", "EMBED_API_KEY", "EMBED_MODEL", "EMBED_DIMS", "EMBED_MODE")
$previous = @{}
foreach ($name in $variables) { $previous[$name] = [Environment]::GetEnvironmentVariable($name, "Process") }
$envFile = [System.IO.Path]::GetTempFileName()
try {
    $env:POSTGRES_USER = "ingest_verify"
    $env:POSTGRES_DB = "ingest_verify_db"
    $env:POSTGRES_PASSWORD = "test pass'word:@/?\value"
    $env:EMBED_BASE_URL = "https://embedding.invalid/v1"
    $env:EMBED_API_KEY = "test-key"
    $env:EMBED_MODEL = "test-model"
    $env:EMBED_DIMS = "1536"
    $env:EMBED_MODE = "openai"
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
        foreach ($setting in @("EMBED_BASE_URL", "EMBED_API_KEY", "EMBED_MODEL", "EMBED_DIMS", "EMBED_MODE")) {
            if ($service.$setting -ne [Environment]::GetEnvironmentVariable($setting, "Process")) {
                throw "$name does not use the shared $setting configuration"
            }
        }
    }
    $healthcheck = $config.services.postgres.healthcheck.test -join " "
    if ($healthcheck -notmatch 'POSTGRES_USER' -or $healthcheck -notmatch 'POSTGRES_DB') {
        throw "PostgreSQL healthcheck ignores configured identity"
    }
    Remove-Item Env:EMBED_MODE
    $raw = & docker compose --env-file $envFile -f $ComposeFile config --format json
    if ($LASTEXITCODE -ne 0) { throw "Compose inferred embedding configuration failed" }
    $config = ($raw | Out-String) | ConvertFrom-Json
    foreach ($name in @("ingest", "engine-a", "engine-b")) {
        if ($config.services.$name.environment.EMBED_MODE -ne "") { throw "$name overrides embedding mode inference" }
    }
    Write-Output "PASS Compose PostgreSQL identity, special-character password and shared embeddings"
} finally {
    foreach ($name in $variables) { [Environment]::SetEnvironmentVariable($name, $previous[$name], "Process") }
    Remove-Item -LiteralPath $envFile
}
