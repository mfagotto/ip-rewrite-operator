# Roadmap

## 0.2.0 beta

Gate and matrix: [test-records/beta-0.2.0-gate.md](test-records/beta-0.2.0-gate.md) · [test-records/beta-0.2.0-matrix.md](test-records/beta-0.2.0-matrix.md).

## 0.2.1 (in progress on branch `0.2.1`)

1. [x] **Webhook honors namespace scope** (fix 0.2.0 scope FAIL) — `targetNamespaceMode` AllowList (default) / All; AllowList uses `targetNamespaces`; fail-open (no inject) if config unreadable.
2. Declarative DHCP mode (static ↔ DHCP via annotations).
3. **NIC targeting by MAC / KubeVirt `interfaces[].name`** (replace guest OS names as the primary key; fix Linux `enp*` / Windows `eth0` confusion).
4. SCC fully reconciled by the operator; Service CA webhook default; Quay bundle/catalog segregation.
5. Regression matrix including NS scope; then OperatorHub track.
6. Ascertain: `enabled=true` **without** `*-ip` annotations → no init, guest network unchanged (label-only is not a rewrite).
7. Ascertain / fix: RHEL guests with **SELinux enforcing** (in-place edit vs new NM keyfile; restorecon/fcontext if needed — 0.2.0 has no SELinux handling).

## Research (after 0.2.1 is stable)

**`IPRewriteClaim`** — companion CRD for site-specific desired IP/DNS; keep `enabled` + `applied` on the VM. Candidate **0.2.2** or **1.0** (Hub/SCC/catalog first).

Design notes and delivery sketch: [research/iprewriteclaim.md](research/iprewriteclaim.md).

**Not** part of the 0.2.1 delivery order.
