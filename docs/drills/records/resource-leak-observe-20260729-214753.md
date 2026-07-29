# Resource observation record

**Date:** 2026-07-29
**Result:** PASS_OBSERVED
**Window:** 308.3s (requested 300s); interval 25s
**Load:** concurrency=50 requests/wave=100 lb=`127.0.0.1:50050`
**Claim no sustained leak:** SUPPORTED_BY_THIS_WINDOW

## Engine A

- samples=12 trend=STABLE_OR_MILD
- goroutines: 46 -> 92
- alloc_bytes: 8202208 -> 19184112
- docker mem: 29.05MiB / 11.53GiB -> 49.09MiB / 11.53GiB

## Engine B

- samples=12 trend=STABLE_OR_MILD
- goroutines: 46 -> 91
- alloc_bytes: 9719320 -> 18698608
- docker mem: 30.41MiB / 11.53GiB -> 48.95MiB / 11.53GiB

## Artifacts

- `E:\工作相关\项目\project1-agent\.worktrees\phase-8-validation\artifacts\leak-observe\20260729-214753\samples.csv`
- `E:\工作相关\项目\project1-agent\.worktrees\phase-8-validation\artifacts\leak-observe\20260729-214753\load-waves.txt`

## Notes

- This is a **bounded window** observation (not multi-hour soak).
- `GROWTH_SUSPECT` requires follow-up; do not write resume "no leak" if either engine suspects growth.
- Do not claim 30s RTO / retrieval p95 / production Recall@5 from this drill.