# Beta 0.2.1 — `targetNamespaceMode` (AllowList / All)

**Branch:** `0.2.1`  
**API:** `IPRewriteConfig.spec.targetNamespaceMode` = `AllowList` (default) | `All`.

## Semantics

| Mode | Inject / applied | SCC auto-bind |
|------|------------------|---------------|
| AllowList + non-empty list | Only listed NS | Subjects for listed NS |
| AllowList + empty list | Deny all | No subjects |
| All | Any NS (VM still needs `enabled`) | Only if `targetNamespaces` lists NS for bindings; empty → skip auto-bind |

## Local gate

| Step | Result |
|------|--------|
| `make fmt vet test` (incl. `TestNamespaceAllowed`, Phase 0a + All cases) | **PASS** |
| Out-of-NS under AllowList still no inject | **PASS** (unit) |
| Foreign NS under mode All injects | **PASS** (unit) |

## Cluster functional

Manager image tag: `0.2.1` (rolled out). Probe: enabled VM in a namespace **not** on the allow-list.

| Check | Result |
|-------|--------|
| AllowList + out-of-NS + enabled+ip → **no** `ip-rewrite` | **PASS** |
| Mode All + same VM → **`ip-rewrite` injected** | **PASS** |
| Restored `targetNamespaceMode: AllowList` after test | **PASS** |

Raw lab dumps stay under gitignored `results/` (not committed).
