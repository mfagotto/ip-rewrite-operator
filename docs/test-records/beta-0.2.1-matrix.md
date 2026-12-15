# Beta 0.2.1 — matrix results and restart overhead

Living record for the structured 0.2.1 lab matrix. Same shape as [beta-0.2.0-matrix.md](beta-0.2.0-matrix.md): **PASS/FAIL per path**, **reIP init (guestfs)** as the product overhead metric, plus 0.2.1-only proofs (MAC / iface / DHCP / L2).  
**No lab secrets, cluster URLs, or credentials belong here.**

Overhead is intentional: opted-in VMs pay a measurable libguestfs init cost on rewrite; noop restarts (matching `applied` fingerprint) skip injection.

**Operator:** 0.2.1 · **Init tag:** `init-0.2.1` (includes Method1 dual-NM sync + SELinux xattrs; earlier lab runs used `init-0.2.1-dualnm`)  
**Orchestrator:** `local/hack/e2e-matrix-0.2.1.sh` · **Fixtures:** `local/examples/matrix-0.2.1/`  
**Last updated:** 0.2.1 closeout · **Related:** [beta-0.2.1-dhcp-mac-scc.md](beta-0.2.1-dhcp-mac-scc.md), [beta-0.2.1-phase0a.md](beta-0.2.1-phase0a.md) · **Deferred 0.2.2:** multi-NIC lab; Windows DHCP→static reverse; OperatorHub

**OS set (gate run):** RHEL 8/9/10 · Win 2016/2019/2022/2025  
**Artifacts:** `results/beta-0.2.1/matrix-7os` · **MATRIX_EXIT:0** (98 PASS / 0 FAIL)  
**Prior 6-OS (Win2022 deferred):** mac `matrix-6os` · iface→halt `matrix-6os-iface`

### Guest firmware / agent (lab goldens)

| OS | Firmware | AgentConnected | Matrix |
|---|---|---|---|
| Win 2016 | EFI | True | INCLUDE |
| Win 2019 | BIOS | True | INCLUDE |
| Win 2022 | EFI | True | INCLUDE (rebuilt golden) |
| Win 2025 | EFI | True | INCLUDE |

## How timings are measured (same as 0.2.0)

| Metric | Definition |
|---|---|
| **reIP init (guestfs)** | Wall clock of the `ip-rewrite` init container: prefer init log `entrypoint starting` → `entrypoint completed successfully`. Fallback: init container `startedAt` → `finishedAt`. **This is the product metric.** |
| **noop → Running** | Restart with matching `applied`: **no** `ip-rewrite` init. Guestfs cost = **0s**. |
| **Δ (reIP − noop)** | Extra delay from offline rewrite before the guest can boot. |
| **Harness wall (start→applied)** | Full rewrite clock (boot + agent + IP + stamp). **Not** the product overhead. |

## Results + restart overhead (7-OS · MATRIX_EXIT:0)

| OS / path | rewrite + L2 | noop | change-ip | reIP init (guestfs) | noop → Running | Δ (reIP − noop) | Notes |
|---|---|---|---|---|---|---|---|
| RHEL 8 · MAC | **PASS** | **PASS** | — | **49s** | ~0s init | **~49s** | → `.13` |
| RHEL 8 · iface | **PASS** | — | — | **50s** | — | — | → `.34` |
| RHEL 8 · DHCP | **PASS** | — | — | **49s** | — | — | lease `.136` |
| RHEL 9 · MAC | **PASS** | **PASS** | **PASS** | **52s** | ~0s init | **~52s** | change → `.21` |
| RHEL 9 · iface | **PASS** | — | — | **51s** | — | — | → `.31` |
| RHEL 9 · DHCP | **PASS** | — | — | **50s** | — | — | lease `.137` |
| RHEL 10 · MAC | **PASS** | **PASS** | — | **49s** | ~0s init | **~49s** | → `.14` |
| RHEL 10 · iface | **PASS** | — | — | **59s** | — | — | → `.32` |
| RHEL 10 · DHCP | **PASS** | — | — | **49s** | — | — | lease `.138` |
| Win 2016 · MAC | **PASS** | **PASS** | — | **17s** | ~0s init | **~17s** | → `.15` |
| Win 2016 · iface | **PASS** | — | — | **17s** | — | — | → `.33` |
| Win 2016 · DHCP | **PASS** | — | — | **17s** | — | — | lease `.150` |
| Win 2019 · MAC | **PASS** | **PASS** | — | **16s** | ~0s init | **~16s** | → `.16` |
| Win 2019 · iface | **PASS** | — | — | **16s** | — | — | → `.35` |
| Win 2019 · DHCP | **PASS** | — | — | **16s** | — | — | lease `.153` |
| Win 2022 · MAC | **PASS** | **PASS** | — | **18s** | ~0s init | **~18s** | → `.18` |
| Win 2022 · iface | **PASS** | — | — | **17s** | — | — | → `.36` |
| Win 2022 · DHCP | **PASS** | — | — | **16s** | — | — | lease `.162` |
| Win 2025 · MAC | **PASS** | **PASS** | — | **17s** | ~0s init | **~17s** | → `.17` |
| Win 2025 · iface | **PASS** | — | — | **17s** | — | — | → `.37` |
| Win 2025 · DHCP | **PASS** | — | — | **16s** | — | — | lease `.165` |

## Coverage rule

**Every rewrite path once per OS:**

| Path | Per OS |
|------|--------|
| MAC static (Method 2) + L2 | first-start, noop, change-ip (RHEL 9) |
| iface static (Method 1) + L2 | first-start |
| DHCP (`*-mode=dhcp`) + L2 | first-start + dnsmasq lease cross-check |

Extras (label-only, scope) stay cluster-level (not per-OS) — **PASS** this run.

## 0.2.1 additional proofs

| Gate | Result | Detail |
|---|---|---|
| Fixtures preflight (DNS/DHCP/probe + ledger IPs) | **PASS** | Abort-on-fail |
| Method 2 MAC static + L2 (fixture→guest) | **PASS** | All 7 OS |
| Method 1 iface static + L2 | **PASS** | All 7 OS |
| Declarative DHCP + L2 | **PASS** | All 7 OS; leases in `.100–.200` |
| Label-only (no `*-ip`) | **PASS** | No init |
| Scope: NS ∉ allow-list | **PASS** | No init, no `applied` |
| L2 assert | **PASS** | Probe/DNS → guest ICMP, else ARP |

## Scope control (regression vs 0.2.0)

| Check | 0.2.0 | 0.2.1 |
|---|---|---|
| Granular: target NS, IP ann, **no** `enabled` label | PASS | PASS (extras label-only) |
| Namespace: NS **not** in `targetNamespaces`, but rewrite anns / enabled | **FAIL** (init injected) | **PASS** (webhook skips inject) |

## Lab artifacts

Raw dumps under gitignored `results/beta-0.2.1/matrix-<stamp>/` (`SUMMARY.txt`, `timings/`, `run.log`).

## Lab pitfalls (not product FAIL)

- Harness **start→applied** wall on RHEL secondary-only L2 can be minutes; **not** guestfs cost.
- Method1 after Method2: RHEL can have both `eth0.nmconnection` (interface-name) and `nic0.nmconnection` (MAC). NM activates the MAC profile — fixed in `rhel-handler.sh` (sync sole MAC sibling / prefer sole MAC-bound profile); shipped in `init-0.2.1`.
- Cold pull of init (~5GB) once is separate from guestfs.
- Windows goldens: firmware must match install (EFI vs BIOS); short halt during Setup/specialize can dirty PVC; guest-agent must be sealed into golden.

## Opt-in

Webhook matches pod **label** `iprewrite.reip.io/enabled=true` on `spec.template.metadata.labels`, and namespace must be allowed by `IPRewriteConfig`. Annotation alone does not inject.
