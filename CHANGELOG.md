# Changelog

## 0.2.1

Beta release replacing **0.2.0**. Offline guest IP rewrite for OpenShift Virtualization (mutating webhook + libguestfs init).

### Shipped

- **Namespace scope** — `targetNamespaceMode` AllowList (default) / All; webhook skips inject outside allow-list (fixes 0.2.0 FAIL).
- **Declarative DHCP** — `*-mode: dhcp|static`; static→DHCP proven on RHEL 8/9/10 and Windows 2016/2019/2022/2025.
- **NIC targeting (single-NIC)** — `*-mac` (Method 2) and `*-interface` (Method 1) with applied fingerprinting.
- **SCC reconcile** — `manageSCC: true` CreateOrUpdates SCC + use bindings; live OLM drift PASS.
- **SELinux** — offline `setxattr` on NM keyfiles / ifcfg / cloud-init drop-in for enforcing RHEL guests.
- **OLM packaging** — segregated Quay repos for bundle and catalog; CSV digest-pinned relatedImages; production install is Subscription + `IPRewriteConfig` only (no post-install script).
- **Webhook** — honors `IPRewriteConfig.spec.initContainerImage` / pull policy / `requestKVMDevice` over Deployment flag defaults.
- **Lab** — 7-OS structured matrix `MATRIX_EXIT:0`; OLM smoke (rhel8 + win2019) PASS against digest-pinned install.
- **Platform** — documented on OpenShift **4.22**; **lab-validated on OpenShift 5.0.6** (Virt 5.0.1) for OLM digest catalog + Method 2 RHEL 10 secondary Layer2 CUDN ([test-records/beta-0.2.1-ocp5.0.6.md](docs/test-records/beta-0.2.1-ocp5.0.6.md)). Bundle annotation `com.redhat.openshift.versions: v4.22-v5.0`.

### Images (Quay tags; CSV pins digests)

| Image | Tag |
|-------|-----|
| Operator | `quay.io/mfagotto/ip-rewrite-operator:0.2.1` |
| Init | `quay.io/mfagotto/ip-rewrite-operator:init-0.2.1` |
| Bundle | `quay.io/mfagotto/ip-rewrite-operator-bundle:0.2.1` |
| Catalog | `quay.io/mfagotto/ip-rewrite-operator-catalog:0.2.1` |

Digest pins live in `bundle/manifests/ip-rewrite-operator.clusterserviceversion.yaml` (`relatedImages` + Deployment args). Verify with `skopeo inspect` before install; CatalogSource may use catalog digest for a non-moving install.

### Not in 0.2.1 (planned 0.2.2)

- Multi-NIC lab proof / harness
- Windows DHCP → static reverse phase
- OperatorHub / Hub submission

### Docs

- [README.md](README.md) · [docs/user-guide.md](docs/user-guide.md) · [docs/olm.md](docs/olm.md)
- [docs/ROADMAP.md](docs/ROADMAP.md) · [docs/test-records/](docs/test-records/README.md)

## 0.2.0

Initial beta: reip.io API, applied stamping, OLM bundle, 7-OS matrix. Known hole: webhook injected outside `targetNamespaces` (fixed in 0.2.1).
