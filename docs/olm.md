# OLM bundle — 0.2.1 (OpenShift 4.22 · lab-validated 5.0.6)

Maintainer / packaging notes for the Operator Lifecycle Manager bundle for **version 0.2.1**.  
**Install:** [examples/olm-subscription.yaml](../examples/olm-subscription.yaml) → apply an `IPRewriteConfig` · **end-user overview:** [user-guide.md](user-guide.md) · **release notes:** [CHANGELOG.md](../CHANGELOG.md).

| | |
|---|---|
| Package | `ip-rewrite-operator` |
| Channel | `alpha` |
| CSV | `ip-rewrite-operator.v0.2.1` (replaces `ip-rewrite-operator.v0.2.0`) |
| Install modes | `OwnNamespace`, `SingleNamespace`, **`AllNamespaces`** (webhook must see virt-launcher pods outside the operator namespace). `MultiNamespace` is not supported. |
| OpenShift versions | `com.redhat.openshift.versions: v4.22-v5.0` — **4.22** documented; **5.0.6** lab-validated ([test record](test-records/beta-0.2.1-ocp5.0.6.md)). Prefer a **digest-pinned custom CatalogSource** on 5.x until OperatorHub listing covers that range. |

## Production install (no post-install script)

1. Apply CatalogSource + Subscription ([examples/olm-subscription.yaml](../examples/olm-subscription.yaml)).
2. Wait for CSV `ip-rewrite-operator.v0.2.1` **Succeeded**.
3. Apply your cluster `IPRewriteConfig` (console “Create instance” from CSV examples, or your own manifest). With `manageSCC: true`, the operator CreateOrUpdates SCC `ip-rewrite-operator` and use bindings.

OLM creates the MutatingWebhookConfiguration from CSV `webhookdefinitions` and mounts TLS at `/tmp/k8s-webhook-server/serving-certs`. The CSV Deployment already sets `--cert-dir` to that path. **No post-install script is required.**

Verified: clean Subscription → CSV Succeeded → cert-dir + MWC present → apply CR only → SCC owned by `IPRewriteConfig/cluster`.

## Published images (0.2.1)

Defaults from `make print-images` / [hack/image-refs.sh](../hack/image-refs.sh): **segregated** Quay repos for bundle and catalog. CSV pins **digests** in `relatedImages` and Deployment args (tags below are for humans / rebuilds).

| Image | Reference |
|-------|-----------|
| Manager | `quay.io/mfagotto/ip-rewrite-operator:0.2.1` |
| Init | `quay.io/mfagotto/ip-rewrite-operator:init-0.2.1` |
| Bundle | `quay.io/mfagotto/ip-rewrite-operator-bundle:0.2.1` |
| Catalog | `quay.io/mfagotto/ip-rewrite-operator-catalog:0.2.1` |

Verify digests before install:

```bash
skopeo inspect --format '{{.Digest}}' docker://quay.io/mfagotto/ip-rewrite-operator:0.2.1
skopeo inspect --format '{{.Digest}}' docker://quay.io/mfagotto/ip-rewrite-operator:init-0.2.1
skopeo inspect --format '{{.Digest}}' docker://quay.io/mfagotto/ip-rewrite-operator-bundle:0.2.1
skopeo inspect --format '{{.Digest}}' docker://quay.io/mfagotto/ip-rewrite-operator-catalog:0.2.1
```

For a non-moving CatalogSource, pin the catalog image by digest (not only the `:0.2.1` tag).

Private Quay repos need a pull secret on the operator namespace and `CatalogSource.spec.secrets` (commented example in [examples/olm-subscription.yaml](../examples/olm-subscription.yaml)).

## Bundle contents (registry+v1)

| Manifest | Purpose |
|----------|---------|
| CSV | Deployment, RBAC, `webhookdefinitions`, `relatedImages` |
| CRD | `IPRewriteConfig` (`iprewrite.reip.io`) |
| Service | Webhook Service (OLM also generates an admission `*-service`) |

`MutatingWebhookConfiguration` and `SecurityContextConstraints` are **not** valid registry+v1 bundle objects. OLM creates the MWC; the operator owns the SCC when `manageSCC: true` on the CR.

**Webhook TLS:** OLM installs use **OLM-injected** serving certs at `/tmp/k8s-webhook-server/serving-certs`. Do not retarget the MWC at an OpenShift Service-CA webhook Service — that fights CSV reconcile. (Kustomize installs use Service CA instead; see [user-guide.md](user-guide.md).)

## Validate / build / publish (0.2.1)

```bash
make print-images          # IMG / INIT_IMG / BUNDLE_IMG / CATALOG_IMG
make bundle-validate
make bundle-build          # → BUNDLE_IMG (…/ip-rewrite-operator-bundle:0.2.1)
podman push "$BUNDLE_IMG"
./hack/catalog-build.sh    # needs opm; pushes CATALOG_IMG (…/ip-rewrite-operator-catalog:0.2.1)
```

After a same-version catalog rebuild, bump the CatalogSource image digest (or wait for registry poll) so OLM reloads the CSV.
