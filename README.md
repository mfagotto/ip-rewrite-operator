# ip-rewrite-operator

Rewrite static guest IPv4 (and optional DNS) on OpenShift Virtualization VMs **before the guest boots**. A mutating webhook injects a libguestfs init container that edits the root disk offline. This is **not** CloudInit-based reIP.

**Version:** 0.2.1 (beta) · OpenShift **4.22** (documented) · **lab-validated on OpenShift 5.0.6** / OpenShift Virtualization  

**Images:** `quay.io/mfagotto/ip-rewrite-operator:0.2.1` (manager, UBI 10) · `:init-0.2.1` (libguestfs init) · segregated OLM `:bundle` / `:catalog` repos — see [docs/olm.md](docs/olm.md)

Designed around OpenShift webhook TLS (Service CA for kustomize; OLM-injected certs for OLM), optional SCC management (`manageSCC`), and a fail-open webhook.

Architecture inspired by [Soteria IP Rewrite](https://raffaelespazzoli.github.io/soteria/architecture/ip-rewrite/) — see [NOTICE](NOTICE).

## Documentation

| Document | Contents |
|----------|----------|
| [User guide](docs/user-guide.md) | Install, configure, opt in VMs, verify, troubleshoot, limitations |
| [Architecture](docs/architecture.md) | Webhook, init, and applied-stamping flow |
| [Examples](examples/vm-snippet.yaml) | Lean Linux and Windows VM annotation fragments |
| [OLM](docs/olm.md) | Bundle / catalog packaging; production install is Subscription + `IPRewriteConfig` |
| [Changelog](CHANGELOG.md) | 0.2.1 release notes |
| [Test records](docs/test-records/README.md) | Scrubbed beta validation matrix and gates |
| [Roadmap](docs/ROADMAP.md) | Closed 0.2.1 items; planned 0.2.2 work |

## Repository

- Origin: `https://github.com/mfagotto/ip-rewrite-operator.git`
- Layout: operator (`cmd/`, `internal/`), init image (`images/init/`), manifests (`config/`), OLM (`bundle/`), docs (`docs/`)

## Develop

```bash
make test    # unit tests
make build   # compile the manager
make fmt vet
```

Container images (when ready to push):

```bash
make docker-build        # manager
make docker-build-init   # init
make print-images        # IMG / INIT_IMG / BUNDLE_IMG / CATALOG_IMG
```

OLM bundle checks: `make bundle-validate` (see [docs/olm.md](docs/olm.md)).

**Install and day-2 usage** (kustomize, OLM, VM annotations, limitations): follow the [user guide](docs/user-guide.md).

## Validation

- Unit: `make test`
- Cluster / VM e2e evidence: [docs/test-records/README.md](docs/test-records/README.md)

## Status

**0.2.1** is the current beta line (namespace scope, DHCP mode, MAC/iface targeting, SCC reconcile, SELinux offline xattrs, digest-pinned OLM). Limits and day-2 guidance: [user guide](docs/user-guide.md). Next: [roadmap](docs/ROADMAP.md) §0.2.2.
