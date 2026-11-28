# Research: `IPRewriteClaim` (companion CRD)

**Status:** brainstorm / design note — **not** scheduled for **0.2.1**.  
**Candidate releases:** **0.2.2** or **1.0** (only after 0.2.1 is stable: Hub/catalog, SCC reconcile, Service CA, matrix).  
**Related:** [ROADMAP.md](../ROADMAP.md)

## Goal

DR / multi-site: replicate the **VirtualMachine** YAML unchanged between sites; put **site-specific** desired IP/DNS on a companion CR. On next stop/start, rewrite if desired ≠ `applied`.

## Agreed shape (working name)

| Piece | Where | Role |
|-------|--------|------|
| Opt-in | VM label `iprewrite.reip.io/enabled=true` | MWC filter; “this VM participates” (same across sites) |
| Desired config | **`IPRewriteClaim`** (namespaced companion CRD) | Ifaces / DNS (and later DHCP mode, NIC identity) for this site |
| Applied marker | VM annotation `iprewrite.reip.io/applied` | Fingerprint of last confirmed desired; noop when it matches |

**Kind:** `IPRewriteClaim` (not ConfigMap — need schema/validation for production; not `ReIpClaim` / `StaticNetworkConfig`).

**DR:** Replicate VM **including** `applied` from site A. Site B has a different Claim → `fingerprint(Claim_B) ≠ applied_A` → inject → rewrite → stamp new `applied`. No need to strip `applied` on failover. Clearing `applied` remains an operational/troubleshooting tool only.

## Why not ConfigMap-only

Too free-form for enterprise reIP (typos, no status, weak UX). Keep **VM annotations** as the simple/lab path when no Claim exists; Claim is the multi-site / production path.

## Design rules (do not forget)

1. **Identity** — Claim binds to one VM (`spec.vmRef` / name + namespace; prefer ownerRef). One active Claim per VM (or explicit primary rule).
2. **Precedence** — If a Claim exists, **Claim wins** for desired config. Conflicting VM `*-ip`/`dns`: ignore or reject (document hard). No Claim → fall back to VM annotations (compat) **or** no rewrite if we choose “Claim required when enabled” later.
3. **Fingerprint** — Desired hash is computed from **Claim spec** (same algorithm family as today), compared to VM `applied`.
4. **Missing Claim + `enabled=true`** — Prefer **safe default**: no inject (or annotation fallback). Pick one and document before coding.
5. **Claim updates while Running** — Desired may change under a live guest; rewrite only on **next** boot (same as today). Optional Claim condition `OutOfSync` when fingerprint ≠ `applied`.
6. **MWC** — Keep selecting on `enabled` only; webhook loads Claim by VM identity in-handler.

## Flow (admission)

1. Pod CREATE, `enabled=true`, NS in `targetNamespaces`.
2. Resolve Claim for VM (else annotation fallback / skip).
3. `desired = fingerprint(Claim.spec)` (or annotations).
4. If `applied == desired` → no inject (noop).
5. Else → inject init from Claim (env) → rewrite → guest agent OK → stamp `applied` on VM.

## Potential delivery steps (later release)

1. API: CRD `IPRewriteClaim` + validation; cluster `IPRewriteConfig` unchanged in role.
2. Webhook: resolve Claim → fingerprint → inject; unit tests for claim / no-claim / mismatch / match.
3. VMApplied: fingerprint source = Claim when present; still stamp VM `applied`.
4. Docs/examples: Claim + VM (`enabled` only); DR narrative; precedence table.
5. Compat: annotation-only path remains until deprecated (if ever).
6. Matrix: single-site Claim; failover simulation (VM+applied from A, Claim B → rewrite).
7. Bundle/Hub: ship CRD in CSV; update alm-examples.

## Explicitly out of scope for 0.2.1

NS-scope fix, DHCP, MAC/KubeVirt iface targeting, SCC/Service CA/Hub, SELinux ascertainment — finish and stabilize **0.2.1** first.
