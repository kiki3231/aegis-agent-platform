[CmdletBinding()]
param(
    [switch]$Integration,
    [switch]$KafkaIntegration,
    [switch]$Security,
    [switch]$CheckGeneratedAssets,
    [string]$EvidenceDirectory = "artifacts/verification/$(Get-Date -Format 'yyyyMMdd-HHmmss')"
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$repository = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$evidence = [System.IO.Path]::GetFullPath((Join-Path $repository $EvidenceDirectory))
New-Item -ItemType Directory -Force -Path $evidence | Out-Null
$checks = [System.Collections.Generic.List[object]]::new()
$script:ordinal = 0

function Invoke-VerificationCheck {
    param([string]$Name, [string]$Directory, [scriptblock]$Action)
    $script:ordinal++
    $log = Join-Path $evidence ('{0:d2}-{1}.log' -f $script:ordinal, $Name)
    $timer = [System.Diagnostics.Stopwatch]::StartNew()
    Push-Location (Join-Path $repository $Directory)
    try {
        $global:LASTEXITCODE = 0
        & $Action 2>&1 | Tee-Object -FilePath $log
        if ($LASTEXITCODE -ne 0) { throw "$Name exited with $LASTEXITCODE" }
        $checks.Add([pscustomobject]@{ name=$Name; passed=$true; seconds=$timer.Elapsed.TotalSeconds; log=$log })
    } catch {
        $checks.Add([pscustomobject]@{ name=$Name; passed=$false; seconds=$timer.Elapsed.TotalSeconds; log=$log; error=$_.Exception.Message })
        throw
    } finally {
        Pop-Location
    }
}

try {
    if ($Integration) {
        foreach ($name in @('INGEST_TEST_POSTGRES_DSN','RAG_TEST_POSTGRES_DSN','AEGIS_TEST_JDBC_URL','AEGIS_TEST_DB_USER','AEGIS_TEST_DB_PASSWORD')) {
            if ([string]::IsNullOrWhiteSpace([Environment]::GetEnvironmentVariable($name))) {
                throw "Integration verification requires $name for a disposable database"
            }
        }
    }
    if ($KafkaIntegration -and [string]::IsNullOrWhiteSpace($env:KAFKA_TEST_BROKERS)) {
        throw 'Kafka verification requires KAFKA_TEST_BROKERS for a disposable broker'
    }
    Invoke-VerificationCheck 'verification-harness-contracts' '.' { & python -m unittest discover -s scripts/verification -p 'test_*.py' -v }
    Invoke-VerificationCheck 'verification-python-compile' '.' { & python -m compileall -q scripts/verification }
    Invoke-VerificationCheck 'admin-dependency-audit-contracts' '.' { & python -m unittest discover -s agent-admin/tools -p 'test_*.py' -v }
    foreach ($module in @('agent-engine','agent-ingest')) {
        Invoke-VerificationCheck "$module-format" $module {
            $unformatted = & gofmt -l .
            if ($LASTEXITCODE -ne 0) { throw 'gofmt failed' }
            if ($unformatted) { $unformatted | Write-Output; throw 'Go formatting differs' }
        }
        Invoke-VerificationCheck "$module-vet" $module { & go vet ./... }
        Invoke-VerificationCheck "$module-race" $module { & go test -race -count=1 ./... }
        if ($Security) {
            Invoke-VerificationCheck "$module-vulnerabilities" $module { & go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./... }
        }
    }
    Invoke-VerificationCheck 'console-install' 'agent-console' { & npm ci }
    if ($Security) {
        Invoke-VerificationCheck 'console-vulnerabilities' 'agent-console' { & npm audit --registry=https://registry.npmjs.org }
    }
    Invoke-VerificationCheck 'console-test' 'agent-console' { & npm test }
    Invoke-VerificationCheck 'console-build' 'agent-console' { & npm run build }
    if ($CheckGeneratedAssets) {
        Invoke-VerificationCheck 'console-generated-assets' '.' { & git diff --exit-code -- agent-admin/src/main/resources/static }
    }
    Invoke-VerificationCheck 'admin-verify' 'agent-admin' {
        if ($Integration) {
            & mvn --batch-mode --no-transfer-progress -Ppostgres-it `
                "-Daegis.test.jdbc-url=$env:AEGIS_TEST_JDBC_URL" `
                "-Daegis.test.db-user=$env:AEGIS_TEST_DB_USER" `
                "-Daegis.test.db-password=$env:AEGIS_TEST_DB_PASSWORD" verify
        } else {
            & mvn --batch-mode --no-transfer-progress verify
        }
    }
    if ($Security) {
        $runtimeList = Join-Path $evidence 'admin-runtime-dependencies.txt'
        Invoke-VerificationCheck 'admin-runtime-dependencies' 'agent-admin' {
            & mvn --batch-mode --no-transfer-progress org.apache.maven.plugins:maven-dependency-plugin:3.11.0:list `
                '-DincludeScope=runtime' '-DappendOutput=false' "-DoutputFile=$runtimeList"
        }
        Invoke-VerificationCheck 'admin-vulnerabilities' '.' {
            & python agent-admin/tools/audit_runtime_dependencies.py --runtime-list $runtimeList --report-dir (Join-Path $evidence 'admin-dependency-audit')
        }
    }
    Invoke-VerificationCheck 'compose-config' '.' { & docker compose -f deploy/docker-compose.yml config --quiet }
    foreach ($test in Get-ChildItem (Join-Path $PSScriptRoot 'drills/tests') -Filter '*.tests.ps1') {
        $testPath = $test.FullName
        Invoke-VerificationCheck $test.BaseName '.' { & pwsh -NoProfile -File $testPath }
    }
    if ($Integration) {
        Invoke-VerificationCheck 'engine-postgres' 'agent-engine' { & go test -race -tags=integration ./cmd/ ./internal/runstore/ ./internal/rag/ -count=1 -v }
        Invoke-VerificationCheck 'ingest-postgres' 'agent-ingest' { & go test -race -tags=integration ./cmd/ ./internal/store/ -count=1 -v }
    }
    if ($KafkaIntegration) {
        Invoke-VerificationCheck 'ingest-kafka' 'agent-ingest' { & go test -race -tags=kafkaintegration ./internal/consumer/ -count=1 -v }
    }
    Invoke-VerificationCheck 'diff-whitespace' '.' { & git diff --check }
} finally {
    $sha = & git -C $repository rev-parse HEAD
    [pscustomobject]@{ commit=$sha; integration=[bool]$Integration; kafkaIntegration=[bool]$KafkaIntegration; security=[bool]$Security; checks=$checks.ToArray() } |
        ConvertTo-Json -Depth 5 | Set-Content -Encoding utf8 (Join-Path $evidence 'verification.json')
    Write-Output "Verification evidence saved in $evidence"
}
