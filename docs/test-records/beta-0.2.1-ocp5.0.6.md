# Beta 0.2.1 — lab validation on OpenShift 5.0.6

**Status:** lab-validated (custom CatalogSource). Not an OperatorHub submission by itself.  
**Date:** 2026-12-16  
**Operator:** `ip-rewrite-operator` **v0.2.1** (tag/branch `0.2.1`, commit `8dcdd56`)  
**Install:** OLM — CatalogSource + Subscription ([examples/olm-subscription.yaml](../../examples/olm-subscription.yaml) pattern), catalog pinned by digest

## Environment

| Component | Version / detail |
|-----------|------------------|
| OpenShift | **5.0.6** |
| OpenShift Virtualization | **5.0.1** (HCO `kubevirt-hyperconverged-operator.v5.0.1`) |
| KubeVirt (observed) | **1.9.1** |
| ODF | **5.0.2** — StorageCluster Ready; Ceph healthy |
| Default StorageClass (VMs) | `ocs-storagecluster-ceph-rbd-virtualization` (`cloneStrategy: csi-clone`) |

**Published images verified (skopeo) before install:**

| Image | Digest |
|-------|--------|
| `quay.io/mfagotto/ip-rewrite-operator:0.2.1` | `sha256:79227f1c0f22c5d93bb1a18bf437fd4954868b989a0a48a3e2985ab3e1a9cb1f` |
| `…:init-0.2.1` | `sha256:0422288311f5d050d44fc0872d1a569cabb1bbd641c865591c2a726023644a48` |
| `…-bundle:0.2.1` | `sha256:ada8def4b3ec280d28f0b009d3e17e679630e95a672373f8064850fc93f4d6cb` |
| `…-catalog:0.2.1` | `sha256:affbfccd21f4ad2c2331042a7e00ad376b0432e7e162801e9bf190733d6b9754` |

CSV `relatedImages` / Deployment args matched the manager + init digests above.

## Install / day-0

1. CatalogSource (catalog **by digest**) + OperatorGroup (AllNamespaces) + Subscription `startingCSV: ip-rewrite-operator.v0.2.1`
2. CSV **Succeeded**; Deployment **2/2 Ready**; MWC present (`failurePolicy: Ignore`, objectSelector `iprewrite.reip.io/enabled=true`)
3. `IPRewriteConfig/cluster` with `manageSCC: true`, `targetNamespaceMode: AllowList`
4. SCC `ip-rewrite-operator` created and owned by the CR; use bindings via ClusterRoleBinding subjects

**Note:** Install used a **custom CatalogSource** (not OperatorHub channel filtering alone). Bundle metadata now declares `com.redhat.openshift.versions: v4.22-v5.0` (docs + annotation update accompanying this record).

## Functional coverage (CUDN L2 + RHEL 10 Method 2)

| Gate / feature | Result |
|----------------|--------|
| Webhook inject on virt-launcher CREATE | **PASS** |
| Offline rewrite RHEL 10 Method 2 (secondary Multus → Layer2 CUDN, IPAM disabled) | **PASS** |
| Guest L3 on CUDN secondary | **PASS** |
| Guest agent + `applied` stamp | **PASS** |
| No-op restart (no re-inject) | **PASS** |
| Change IP → re-inject + rewrite | **PASS** |
| AllowList: NS outside `targetNamespaces` (no inject) | **PASS** |
| Mixed Method 1 + Method 2 → admission Deny | **PASS** |
| SCC auto-bind for new allow-listed NS | **PASS** |

Unit tests on the checked-out tree: `make test` **PASS**.

## Out of scope for this lab

Windows guests; Method 1 guest-iface-only; DHCP mode e2e; multi-NIC; Primary CUDN / `l2bridge`; OperatorHub discoverability on 5.x; long soak / upgrade 0.2.0→0.2.1 on 5.x.

## Maintainer notes

- Go module still pins `kubevirt.io/api v1.4.0` while the lab cluster ran KubeVirt **1.9.1**; applied controller worked — consider a client bump when formalizing broader 5.x support.
- Operator may log retries if started before Virtualization CRDs exist; self-heals when CRDs appear.
- `webhookFailurePolicy` on the CR remains informational (MWC stays `Ignore`) — as documented.

## Recommendation

Treat **0.2.1 as lab-validated on OCP 5.0.6** for OLM digest-pinned install, AllowList + SCC reconcile, and Method 2 static rewrite on RHEL 10 over secondary Layer2 CUDN. 
