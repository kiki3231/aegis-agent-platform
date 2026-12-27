# PostgreSQL 备份恢复演练（半自动）
# 前置：ap-postgres 已运行（compose postgres 服务）。
# 用法：
#   .\scripts\drills\postgres-backup-restore.ps1
#   .\scripts\drills\postgres-backup-restore.ps1 -SkipRestore
# 注意：默认会写入/删除探针行并执行 --clean restore，仅用于本地演练库。

param(
    [switch]$SkipRestore,
    [string]$Container = $(if ($env:AEGIS_PG_CONTAINER) { $env:AEGIS_PG_CONTAINER } else { "ap-postgres" }),
    [string]$PgUser = $(if ($env:POSTGRES_USER) { $env:POSTGRES_USER } else { "agent" }),
    [string]$PgDb = $(if ($env:POSTGRES_DB) { $env:POSTGRES_DB } else { "agent_platform" })
)

$ErrorActionPreference = "Stop"
. (Join-Path $PSScriptRoot "common.ps1")
$Root = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Set-Location $Root

$Stamp = Get-Date -Format "yyyyMMdd-HHmmss"
$OutDir = Join-Path $Root "artifacts/pg-drills/$Stamp"
$RecordDir = Join-Path $Root "docs/drills/records"
New-Item -ItemType Directory -Force -Path $OutDir, $RecordDir | Out-Null

$DumpInContainer = "/tmp/agent_platform_$Stamp.dump"
$DumpHost = Join-Path $OutDir "agent_platform.dump"
$ProbeId = "drill-$Stamp"
$started = Get-Date

Write-Host "== D7 PostgreSQL backup/restore drill =="
Write-Host "container=$Container db=$PgDb stamp=$Stamp"
Write-Host "start=$($started.ToString('o'))"

function Invoke-Pg([string]$Sql) {
    Invoke-DrillCommand docker @("exec", $Container, "psql", "-U", $PgUser, "-d", $PgDb, "-v", "ON_ERROR_STOP=1", "-c", $Sql)
}

# 0) 确认容器可用
Invoke-DrillCommand docker @("exec", $Container, "pg_isready", "-U", $PgUser, "-d", $PgDb) | Out-Host

# 1) 探针表 + 行（恢复后应仍可见）
Invoke-Pg @"
CREATE TABLE IF NOT EXISTS aegis_backup_drill_probes (
  id text PRIMARY KEY,
  note text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO aegis_backup_drill_probes(id, note)
VALUES ('$ProbeId', 'stage-8 postgres backup drill')
ON CONFLICT (id) DO UPDATE SET note = EXCLUDED.note, created_at = now();
"@ | Out-Host

$before = Invoke-DrillCommand docker @("exec", $Container, "psql", "-U", $PgUser, "-d", $PgDb, "-tAc", "SELECT count(*) FROM aegis_backup_drill_probes WHERE id='$ProbeId';")
$before = ($before | Out-String).Trim()
if ($before -ne "1") { throw "Backup probe was not created" }
Write-Host "probe_before_count=$before"

# 2) 备份
$backupStart = Get-Date
Invoke-DrillCommand docker @("exec", $Container, "pg_dump", "-U", $PgUser, "-d", $PgDb, "-Fc", "-f", $DumpInContainer) | Out-Host
Invoke-DrillCommand docker @("cp", "${Container}:${DumpInContainer}", $DumpHost) | Out-Host
$backupSec = [math]::Round(((Get-Date) - $backupStart).TotalSeconds, 2)
$dumpSize = (Get-Item $DumpHost).Length
Write-Host "backup_ok path=$DumpHost size_bytes=$dumpSize elapsed_sec=$backupSec"

if ($SkipRestore) {
    Write-Host "SkipRestore set; leaving probe row in place."
    $pass = $true
    $restoreSec = 0
    $after = $before
    $probeMissingCheck = "skipped"
} else {
    # 3) 模拟丢失
    Invoke-Pg "DELETE FROM aegis_backup_drill_probes WHERE id='$ProbeId';" | Out-Host
    $missing = Invoke-DrillCommand docker @("exec", $Container, "psql", "-U", $PgUser, "-d", $PgDb, "-tAc", "SELECT count(*) FROM aegis_backup_drill_probes WHERE id='$ProbeId';")
    $probeMissingCheck = ($missing | Out-String).Trim()
    if ($probeMissingCheck -ne "0") { throw "Backup probe deletion failed" }
    Write-Host "probe_after_delete_count=$probeMissingCheck (expect 0)"

    # 4) 恢复（--clean：演练库可接受）
    $restoreStart = Get-Date
    Invoke-DrillCommand docker @("exec", $Container, "pg_restore", "-U", $PgUser, "-d", $PgDb, "--exit-on-error", "--clean", "--if-exists", $DumpInContainer) | Out-Host
    $restoreSec = [math]::Round(((Get-Date) - $restoreStart).TotalSeconds, 2)

    $after = Invoke-DrillCommand docker @("exec", $Container, "psql", "-U", $PgUser, "-d", $PgDb, "-tAc", "SELECT count(*) FROM aegis_backup_drill_probes WHERE id='$ProbeId';")
    $after = ($after | Out-String).Trim()
    Write-Host "probe_after_restore_count=$after elapsed_sec=$restoreSec"
    $pass = ($after -eq "1")
}

$ended = Get-Date
$totalSec = [math]::Round(($ended - $started).TotalSeconds, 2)
$result = if ($pass) { "PASS" } else { "FAIL" }

$recordPath = Join-Path $RecordDir "postgres-backup-restore-$Stamp.md"
$startedStr = $started.ToString('o')
$endedStr = $ended.ToString('o')
$dateStr = $started.ToString('yyyy-MM-dd')
$lines = @(
  '# PostgreSQL 备份恢复演练记录',
  '',
  "**日期：** $dateStr",
  '**场景 ID：** D7',
  "**环境：** Compose ``$Container`` / db=``$PgDb``",
  "**结果：** $result",
  '',
  '## 步骤摘要',
  '',
  "1. 写入探针 ``$ProbeId``",
  "2. ``pg_dump -Fc`` → ``$DumpHost``（$dumpSize bytes，备份 ${backupSec}s）",
  "3. SkipRestore=$SkipRestore；删除后计数=$probeMissingCheck",
  "4. 恢复后探针计数=$after（恢复 ${restoreSec}s）",
  '',
  '## 观测',
  '',
  "- 开始：``$startedStr``",
  "- 结束：``$endedStr``",
  "- 端到端：${totalSec}s",
  "- 是否符合期望：$result",
  '',
  '## 约束提醒',
  '',
  '- 实测数字仅本轮有效；勿推广为生产 RTO/RPO SLA',
  '- 逻辑备份窗口之后的写入不在恢复集内',
  '- 未宣称 30s RTO / 500 并发 / 检索 p95 / 生产 Recall@5',
  ''
)
[System.IO.File]::WriteAllLines($recordPath, $lines, [System.Text.UTF8Encoding]::new($false))

Write-Host ""
Write-Host "result=$result record=$recordPath total_sec=$totalSec"
if (-not $pass) { exit 1 }
