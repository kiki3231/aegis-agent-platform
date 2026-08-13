# Kill-owner RTO drill record (R0-5) — BLOCKED

**Date:** 2026-08-12  
**Branch:** `feat/r0-credibility-fix`  
**Verdict:** **BLOCKED**

## Why blocked

本机 Docker Desktop 服务状态为 `Stopped`（`com.docker.service`），无法执行 Compose 双 Engine + 杀 owner + 轮询 `agent_runs` 的端到端计时。

## Script delivered

`scripts/drills/kill-owner-rto.ps1`

- 参数 `-ThresholdSec`（默认 30）写入脚本，非口头约定  
- 流程：插入陈旧非终态 run（带 `post_llm` 检查点）→ `docker stop` victim → 轮询直至终态 → 写墙钟秒数  
- 判定：`PASS`（≤阈值）/ `PASS_SLOW`（终态但超时）/ `FAIL`（超时未终态）  
- **测出多少写多少**，即使 &gt;30s 也照实记录并修订对外 RTO 表述  

## How to run（环境就绪后）

```powershell
# 先起 Compose 双 Engine + Postgres + Redis + Envoy
.\scripts\drills\kill-owner-rto.ps1 -ThresholdSec 30
# 产出：docs/drills/records/kill-owner-rto-<ts>.md
```

## Claims

- **不得**宣称 30s RTO，直至存在非 BLOCKED 的实测记录且测值 ≤ 阈值。  
- R0-3 单测已证明无客户端参与下 Resumer 可将 run 推到终态（`TestResumerDrivesRunToTerminalWithoutClient` / `TestScannerWithResumerCompletesStaleRun`）；本文件仅缺墙钟计时证据。
