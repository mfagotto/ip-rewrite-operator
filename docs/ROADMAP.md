# Roadmap

## 0.2.0 beta

Gate and matrix: [test-records/beta-0.2.0-gate.md](test-records/beta-0.2.0-gate.md) · [test-records/beta-0.2.0-matrix.md](test-records/beta-0.2.0-matrix.md).

## 0.2.1 (closed on branch `0.2.1`)

1. [x] **Webhook honors namespace scope** (fix 0.2.0 scope FAIL) — `targetNamespaceMode` AllowList (default) / All; AllowList uses `targetNamespaces`; fail-open (no inject) if config unreadable.
2. [x] **Declarative DHCP mode** — `iprewrite.reip.io/<id>-mode: dhcp|static`; inject without `*-ip` when mode=dhcp; init RHEL/Windows write paths. **Lab:** static→DHCP proven on all 7 OS (matrix) + OLM smoke (rhel8/win2019).
3. [x] **NIC targeting by MAC / KubeVirt `interfaces[].name`** (single-NIC) — companions `<id>-mac` / `<id>-interface`; init MAC match; applied resolves targeting. **Lab:** Method 1 + Method 2 PASS on 7 OS. Multi-NIC deferred to 0.2.2.
4. [x] **SCC fully reconciled by the operator**; Service CA documented as kustomize default (OLM keeps OLM serving certs); Quay bundle/catalog **segregated repo defaults** (overridable). **Live OLM/SCC drift PASS**.
5. [x] **Regression matrix including NS scope** — 7-OS `MATRIX_EXIT:0` + label-only/scope extras. OperatorHub submission deferred to 0.2.2.
6. [x] **Label-only ascertain** — `enabled=true` without rewrite annotations → no init (unit + lab extras).
7. [x] **SELinux on stock RHEL** — enforcing guests; init sets NM/ifcfg/cloud-init SELinux xattrs offline (`setxattr`). Webhook honors `IPRewriteConfig.spec.initContainerImage`.

Release notes: [CHANGELOG.md](../CHANGELOG.md).  
Platform: documented on OpenShift **4.22**; **lab-validated on OpenShift 5.0.6** — [test-records/beta-0.2.1-ocp5.0.6.md](test-records/beta-0.2.1-ocp5.0.6.md). Bundle `com.redhat.openshift.versions: v4.22-v5.0`.

## 0.2.2 (planned)

1. **Multi-NIC lab** — 2+ NICs, two rewrite IDs, per-NIC asserts; harness coverage.
2. **Windows DHCP → static reverse** — matrix already proves static→DHCP on Windows; add explicit reverse phase after DHCP.
3. **OperatorHub / Hub submission** — publish catalog track after 0.2.1 is tagged and stable.

## Research (after Hub / 0.2.2 stability)

**`IPRewriteClaim`** — companion CRD for site-specific desired IP/DNS; keep `enabled` + `applied` on the VM. Candidate later **0.2.x** or **1.0**.

Design notes and delivery sketch: [research/iprewriteclaim.md](research/iprewriteclaim.md).
