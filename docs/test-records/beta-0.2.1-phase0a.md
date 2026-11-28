# Beta 0.2.1 — Phase 0a local gate (webhook `targetNamespaces`)

**Branch:** `0.2.1`  
**Fix:** mutating webhook skips init inject when pod NS ∉ `IPRewriteConfig.spec.targetNamespaces`.

## Local routine (same as 0.2.0 develop/GA preflight)

| Step | Command | Result |
|------|---------|--------|
| Format | `make fmt` | **PASS** |
| Vet | `make vet` | **PASS** |
| Unit | `make test` (incl. `TestPhase0aGAScopeMatrix`) | **PASS** |
| Build | `make build` | **PASS** (`bin/manager`) |

## Unit proof (replaces 0.2.0 matrix FAIL)

`TestPhase0aGAScopeMatrix` / `TestHandleSkipsOutsideTargetNamespaces`:

| Check | 0.2.0 | 0.2.1 unit |
|-------|-------|------------|
| In-scope NS + `enabled` + `*-ip` → inject | PASS | PASS |
| **Out-of-NS + `enabled` + `*-ip` → no inject** | **FAIL** | **PASS** |
| Empty `targetNamespaces` → no inject | n/a | PASS |
| In-scope, no `*-ip` → no inject | PASS (label-only) | PASS |

## Cluster routine (requires `oc login` + deploy 0.2.1)

Same GA path as 0.2.0, then NS-scope proof:

```bash
# Build/push/deploy (lab)
TAG=0.2.1 QUAY_USER=… QUAY_PASS=… ./local/hack/cluster-build-deploy.sh
# Note: fix script ROOT to repo if still pointing at local/ after the move.

# Full matrix + Phase 0a scope
./local/hack/e2e-matrix-0.2.1.sh

# Or scope-only:
PROBE_PVC=<pvc-in-reip-scope-probe> ./local/hack/e2e-scope-ns-0.2.1.sh
```

Artifacts: `results/beta-0.2.1/` (gitignored).

## Images (local podman)

| Image | Tag | Notes |
|-------|-----|--------|
| Manager | `quay.io/mfagotto/ip-rewrite-operator:0.2.1` | Built from branch `0.2.1` (Phase 0a webhook) |
| Init | `quay.io/mfagotto/ip-rewrite-operator:init-0.2.1` | Built (cache hit; Phase 0a is manager-only) |

Not pushed to Quay in this run (no deploy without `oc login` + `QUAY_*`).

## Cluster deploy (2026-11-28)

| Item | Result |
|------|--------|
| Push/deploy `0.2.1` / `init-0.2.1` | **PASS** (rollout Ready 2/2) |
| `targetNamespaces` | `vm-net-demo` |
| Out-of-NS proof (`reip-scope-out/scope-vm-out-ns`, enabled+ip) | **PASS** — no `ip-rewrite` init, no `applied`, operator log skip |
| Artifacts | `results/beta-0.2.1/scope-ns-20261128T131216Z/` |

## Status

- **Local gate:** **PASS**  
- **Phase 0a out-of-NS e2e:** **PASS** (0.2.0 matrix FAIL case fixed)  
- **Full 7-OS GA matrix:** running in background (`SKIP_APPLY=1`, `MATRIX_FILE=results/beta-0.2.1/matrix-7os.matrix`, `SCOPE_VM=scope-vm-no-enabled`) → `results/beta-0.2.1/matrix-*` / `/tmp/e2e-matrix-0.2.1.log`
