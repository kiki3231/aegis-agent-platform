# PostgreSQL 备份恢复演练记录

**日期：** 2026-07-27  
**场景 ID：** D7  
**环境：** Compose `ap-postgres` / db=`agent_platform`  
**结果：** PASS  

## 步骤摘要

1. 写入探针 `drill-20260727-220906`
2. `pg_dump -Fc` → `artifacts/pg-drills/20260727-220906/agent_platform.dump`（46330 bytes，备份 0.27s）
3. 删除探针后计数=0
4. `pg_restore --clean --if-exists` 后探针计数=1（恢复 0.39s）

## 观测

- 开始：`2026-07-27T22:09:06.4689934+08:00`
- 结束：约 `2026-07-27T22:09:08+08:00`
- 端到端：1.56s
- 是否符合期望：PASS

## 约束提醒

- 实测数字仅本轮有效；勿推广为生产 RTO/RPO SLA
- 逻辑备份窗口之后的写入不在恢复集内
- 未宣称 30s RTO / 500 并发 / 检索 p95 / 生产 Recall@5
