# 单 Engine 宕机演练（半自动）：stop 一个 engine，验证存活实例 readyz + LB/直连 Chat 仍可用。
# 前置：双 Engine + Envoy 已在 compose 中运行（engine-a / engine-b / engine-lb）。
# 用法：.\scripts\drills\engine-failover.ps1
# 注意：本脚本不自动断言 30s RTO；计时仅记录当次探测，勿写入简历「30s RTO」。

param(
    [string]$Victim = $(if ($env:AEGIS_DRILL_ENGINE) { $env:AEGIS_DRILL_ENGINE } else { "ap-engine-a" }),
    [string]$Survivor = $(if ($env:AEGIS_DRILL_SURVIVOR) { $env:AEGIS_DRILL_SURVIVOR } else { "ap-engine-b" }),
    [string]$LbAddr = $(if ($env:AEGIS_ENGINE_LB_GRPC) { $env:AEGIS_ENGINE_LB_GRPC } else { "127.0.0.1:50050" }),
    [switch]$SkipLoadProbe
)

$ErrorActionPreference = "Stop"
$Root = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Set-Location $Root

$Stamp = Get-Date -Format "yyyyMMdd-HHmmss"
$RecordDir = Join-Path $Root "docs/drills/records"
New-Item -ItemType Directory -Force -Path $RecordDir | Out-Null

Write-Host "== D2 Engine failover drill =="
Write-Host "Victim=$Victim Survivor=$Survivor LB=$LbAddr"
$started = Get-Date
Write-Host "start=$($started.ToString('o'))"

function Test-Readyz([string]$Container) {
    $out = docker exec $Container wget -qO- http://127.0.0.1:9091/readyz 2>&1
    return ($out | Out-String).Trim()
}

# 基线：两实例就绪
$victimReady0 = Test-Readyz $Victim
$survivorReady0 = Test-Readyz $Survivor
Write-Host "baseline victim_readyz=$victimReady0"
Write-Host "baseline survivor_readyz=$survivorReady0"

docker stop $Victim | Out-Null
Write-Host "Stopped $Victim"
Start-Sleep -Seconds 3

$survivorReady1 = Test-Readyz $Survivor
Write-Host "after_stop survivor_readyz=$survivorReady1"

$chatOk = "skipped"
$chatDetail = ""
if (-not $SkipLoadProbe) {
    Write-Host "Probing new Chat via LB gRPC ($LbAddr) with concurrency=1 requests=3 ..."
    Push-Location (Join-Path $Root "agent-engine")
    try {
        $probeOut = & go run ./cmd/loadtest -addr $LbAddr -concurrency 1 -requests 3 -timeout 45s 2>&1
        $chatDetail = ($probeOut | Out-String).Trim()
        Write-Host $chatDetail
        if ($chatDetail -match "ok=3" -and $chatDetail -match "fail=0") {
            $chatOk = "PASS"
        } elseif ($LASTEXITCODE -eq 0 -and $chatDetail -match "error_rate=0") {
            $chatOk = "PASS"
        } else {
            $chatOk = "FAIL"
        }
    } catch {
        $chatOk = "FAIL"
        $chatDetail = $_.Exception.Message
        Write-Host "Chat probe error: $chatDetail"
    } finally {
        Pop-Location
    }
}

$ended = Get-Date
$elapsed = [math]::Round(($ended - $started).TotalSeconds, 2)
$readyPass = ($survivorReady1 -match '"status"\s*:\s*"ready"' -or $survivorReady1 -match 'ready')
$pass = $readyPass -and ($chatOk -eq "PASS" -or $chatOk -eq "skipped")
$result = if ($pass) { "PASS" } else { "FAIL" }

$recordPath = Join-Path $RecordDir "engine-failover-$Stamp.md"
$startedStr = $started.ToString('o')
$endedStr = $ended.ToString('o')
$dateStr = $started.ToString('yyyy-MM-dd')
$readyLabel = if ($readyPass) { '是' } else { '否' }
$chatLabel = if ($chatOk -eq 'PASS') { '是' } elseif ($chatOk -eq 'skipped') { '跳过' } else { '否' }
$lines = @(
  '# Engine 宕机演练记录（D2）',
  '',
  "**日期：** $dateStr",
  '**场景 ID：** D2',
  '**环境：** Compose 双 Engine + Envoy',
  "**结果：** $result",
  '',
  '## 步骤摘要',
  '',
  "1. 基线 readyz：victim=``$victimReady0``；survivor=``$survivorReady0``",
  "2. ``docker stop $Victim``",
  "3. 存活实例 readyz=``$survivorReady1``",
  "4. LB Chat 探测（$LbAddr）：$chatOk",
  '',
  '## 观测',
  '',
  "- 开始：``$startedStr``",
  "- 结束：``$endedStr``",
  "- 本脚本探测耗时：${elapsed}s（**不是**端到端 30s RTO 断言）",
  '- Chat 输出摘要：',
  '```',
  $chatDetail,
  '```',
  '',
  '## 结论',
  '',
  "- 存活 Engine readiness：$readyLabel",
  "- 新请求经 LB 成功：$chatLabel",
  '- **禁止**将本记录写成简历「30s RTO」 unless 另有端到端 kill-owner 计时证据',
  '',
  '## 恢复',
  '',
  '```powershell',
  "docker start $Victim",
  '```',
  ''
)
[System.IO.File]::WriteAllLines($recordPath, $lines, [System.Text.UTF8Encoding]::new($false))

Write-Host ""
Write-Host "result=$result record=$recordPath elapsed_sec=$elapsed"
Write-Host "Restore: docker start $Victim"
if (-not $pass) { exit 1 }
