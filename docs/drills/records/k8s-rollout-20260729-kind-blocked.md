# K8s rollout drill record

**Date:** 2026-07-29  
**Result:** BLOCKED  
**Attempt:** Kind `aegis-stage8` + Docker Desktop Kubernetes  

## Steps

- Docker Desktop Kubernetes status: **disabled** (CLI cannot enable full cluster; UI Create cluster required)
- kind binary: obtained (`kind v0.27.0`)
- `kind create cluster --name aegis-stage8`: **FAIL** — pull `kindest/node:v1.32.2` from Docker Hub timed out / connection failed
- `kubectl kustomize deploy/k8s`: OK (static)
- Added `deploy/k8s/local-deps/redis.yaml` for future Kind drills (readiness depends on Redis Ping)

## Notes

- This is **not** evidence of a completed rolling upgrade / undo.
- Do not claim production publish/rollback from this record.
