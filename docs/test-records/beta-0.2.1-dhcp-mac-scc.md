# Beta 0.2.1 — DHCP / MAC targeting / SCC reconcile

**Branch:** `0.2.1`  
**Status:** **CLOSED for 0.2.1.** Unit/parse tests **PASS**. Lab structured matrix (MAC/iface/DHCP/L2/scope) — **7-OS MATRIX_EXIT:0**. **OLM + SCC live drift PASS**. SELinux offline label fix in init. Deferred to 0.2.2: multi-NIC lab; Windows DHCP→static reverse; OperatorHub.

## Contract

| Feature | Annotation / behavior |
|---------|------------------------|
| DHCP | `iprewrite.reip.io/<id>-mode: dhcp` (inject without `*-ip`) |
| Static | `<id>-ip` (+ optional `-mode: static`) |
| MAC | `<id>-mac` — preferred init + applied targeting |
| KV iface | `<id>-interface` — applied resolves to VMI `MacAddress` |
| SCC | Operator CreateOrUpdates SCC `ip-rewrite-operator` + use CR/CRB when `manageSCC: true` |
| Quay | `make print-images` defaults to segregated `-bundle` / `-catalog` repos |

## Local gate

| Step | Result |
|------|--------|
| `make fmt vet test` (Go + `images/init/test/test-parse-env.sh`) | **PASS** |
| Webhook: mode/mac/interface env + fingerprint + dhcp inject | **PASS** (unit) |
| Applied: DHCP usable IPv4; MAC / KV interface prefer | **PASS** (unit) |
| `desiredSCC()` field contract | **PASS** (unit) |

## Lab matrix criteria (0.2.1 structured)

Orchestrator: `local/hack/e2e-matrix-0.2.1.sh` · fixtures: `local/examples/matrix-0.2.1/02-vlan-fixtures.yaml`.

| Gate | Requirement |
|------|-------------|
| Preflight fixtures | DNS / DHCP / probe pods Ready with ledger IPs; DNS answers `probe.reip.lab`; DHCP lease smoke in `.100–.200`; probe HTTP OK — **abort if any fail** |
| Preflight testbeds | Every matrix VM Running + AgentConnected — **abort if any fail** (unless `ALLOW_PARTIAL_BOOT=1`) |
| Static / MAC / iface PASS | init + guest IP + applied **and** probe↔guest L2 ping **and** guest DNS → `probe.reip.lab` |
| DHCP PASS | lease in `.100–.200` + applied + L2/DNS asserts on DHCP VLAN |
| IP ledger | `.1–.4` infra, `.5–.99` static guests, `.100+` DHCP only (both L2s) |

## Lab proofs (0.2.1)

- Living results: [beta-0.2.1-matrix.md](beta-0.2.1-matrix.md) — MAC / iface / DHCP / L2 / scope **PASS** (7-OS).
- **Static→DHCP on Windows:** proven via matrix phases (mac/iface static then dhcp) on all Windows SKUs; OLM smoke rhel8+win2019 **43 PASS / 0 FAIL**.
- **OLM + SCC drift:** clean slate → Quay `bundle`/`catalog:0.2.1` (digest-pinned) → CSV Succeeded → `IPRewriteConfig` (`manageSCC: true`) → mutate SCC → operator restored `desiredSCC()` (**PASS**).
- **OLM no post-install:** tear down Subscription/CSV/CR/SCC/MWC → re-Subscribe → CSV Succeeded → cert-dir already OLM path + MWC present → apply `IPRewriteConfig` only (no post-install, no `scc.yaml`) → SCC + use CRB owned by CR (**PASS**).
- **SELinux:** stock RHEL enforcing; init `setxattr` for NM / ifcfg / cloud-init drop-in (offline proof PASS). Canonical init tag: `init-0.2.1` (includes dual-NM + SELinux).

## Deferred to 0.2.2

- Multi-NIC lab (2+ NICs, per-NIC asserts)
- Windows DHCP → static reverse phase (explicit after DHCP)
- OperatorHub / Hub submission
