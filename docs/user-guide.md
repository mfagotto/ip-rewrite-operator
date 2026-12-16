# IP Rewrite Operator — User guide

Rewrite static guest IPv4 (and optional DNS) on OpenShift Virtualization VMs **before the guest boots**. A mutating webhook injects a libguestfs init container that edits the root disk offline. This is **not** CloudInit-based reIP.

**Version:** 0.2.1 (beta)

| | |
|---|---|
| Operator image | `quay.io/mfagotto/ip-rewrite-operator:0.2.1` |
| Init image | `quay.io/mfagotto/ip-rewrite-operator:init-0.2.1` |
| API group | `iprewrite.reip.io` |

Example fragments: [examples/vm-snippet.yaml](../examples/vm-snippet.yaml) (Linux and Windows).  
How it works: [architecture.md](architecture.md).

---

## 1. Prerequisites

- OpenShift **4.22** with OpenShift Virtualization (KubeVirt + CDI) — primary documented target  
**Also lab-validated on OpenShift 5.0.6** (OpenShift Virtualization 5.0.1) for OLM install + Method 2 static rewrite on RHEL 10 over secondary Layer2 CUDN; see [test-records/beta-0.2.1-ocp5.0.6.md](test-records/beta-0.2.1-ocp5.0.6.md). Until OperatorHub metadata is the install path on 5.x, use a **custom CatalogSource** ([examples/olm-subscription.yaml](../examples/olm-subscription.yaml)).
- Cluster rights to create namespaces, CRDs, ClusterRoles, SCCs, and MutatingWebhookConfigurations (or an admin who installs the operator for you)
- Network reachability to Quay for the images above. The published `mfagotto/ip-rewrite-operator` tags are **public** — no pull secret is required. Use a docker-registry pull secret only if you mirror to a **private** registry or lock the Quay repo down later.
- A namespace for workload VMs
- PVC-backed VM root disks
- Tested guests: **RHEL 8–10**, **Windows Server 2016–2025** / Windows 11

---

## 2. Install with manifests (kustomize)

Recommended when you manage the operator with GitOps or plain YAML.

```bash
oc apply -k config/
```

This installs the CRD, RBAC, operator Deployment, webhook, SCC, and a sample `IPRewriteConfig` into namespace `ip-rewrite-operator`.

Verify:

```bash
oc -n ip-rewrite-operator get deploy,pods
oc get mutatingwebhookconfiguration ip-rewrite-operator
oc get scc ip-rewrite-operator
oc get iprewriteconfig cluster
```

Expect the Deployment **Ready**, the MutatingWebhookConfiguration present, and (with `manageSCC: true`) the SCC present.

Uninstall:

```bash
oc delete -k config/
```

If you also installed via OLM, remove the Subscription / CSV first so the two paths do not fight.

---

## 3. Install with OLM (Preferred)

Use this path when you want the operator under **Operators → Installed Operators**.

1. Ensure no kustomize install is still running (`oc delete -k config/` if needed).
2. Apply the CatalogSource and Subscription:
   ```bash
     oc apply -f examples/olm-subscription.yaml
   ```
3. Wait until the catalog is ready and the CSV succeeds:
   ```bash
     oc -n ip-rewrite-operator get catalogsource ip-rewrite-operator
     oc -n ip-rewrite-operator get csv
   ```
4. Apply an `IPRewriteConfig` (console **Create instance**, or e.g. `oc apply -f config/samples/iprewrite_v1alpha1_iprewriteconfig.yaml` and edit `targetNamespaces`). With `manageSCC: true`, the operator creates/reconciles the SCC 
5. In the console: **Installed Operators** → **IP Rewrite Operator**.

---

## 4. Cluster configuration

**Admin contract (one sentence):** The operator may act only where `targetNamespaceMode` / `targetNamespaces` allow; a VM is rewritten only if its pod template has `iprewrite.reip.io/enabled=true` and at least one rewrite target (`*-ip` or `*-mode=dhcp`, preferably bound by `*-mac`); unchanged config skips rewrite when `applied` matches.

### Who owns what

| Role | Owns | Responsibility |
|------|------|----------------|
| **Platform / cluster admin** | `IPRewriteConfig` (`targetNamespaceMode`, `targetNamespaces`, init image, SCC, webhook policy) | Decides *where* rewrite is allowed and how the operator runs |
| **App / VM owner** (or GitOps for that namespace) | VM template **label** + IP/DNS **annotations** | Decides *which* VMs rewrite and *what* address/DNS they get |

Listing a namespace on `IPRewriteConfig` does **not** enable rewrite for every VM there. Each VM must still opt in.

The operator is configured with a cluster-scoped `IPRewriteConfig` (name `cluster`):

```yaml
apiVersion: iprewrite.reip.io/v1alpha1
kind: IPRewriteConfig
metadata:
  name: cluster
spec:
  targetNamespaceMode: AllowList  # or All (any NS; VM must still set enabled=true)
  targetNamespaces:
    - my-vms                    # allow-list when mode=AllowList; also used for SCC subject bindings
  virtLauncherServiceAccountNames:
    - default
  initContainerImage: quay.io/mfagotto/ip-rewrite-operator:init-0.2.1
  initContainerPullPolicy: IfNotPresent
  requestKVMDevice: true
  manageSCC: true
  webhookFailurePolicy: Ignore
```

Apply or edit as needed:

```bash
oc apply -f config/samples/iprewrite_v1alpha1_iprewriteconfig.yaml
oc edit iprewriteconfig cluster
```

Confirm the webhook is wired (MWC name differs by install path):

```bash
# Kustomize: usually ip-rewrite-operator. OLM: ip-rewrite.reip.io-<suffix>
oc get mutatingwebhookconfiguration | grep ip-rewrite
```

Kustomize installs use OpenShift Service CA (`secret/ip-rewrite-operator-webhook-cert`). OLM installs use OLM-injected certs mounted at `/tmp/k8s-webhook-server/serving-certs` on the operator pod.

---

## 5. Opt in a VirtualMachine

Put labels and annotations on `spec.template.metadata` so KubeVirt copies them onto the virt-launcher pod.

| Kind | Key | Example |
|------|-----|---------|
| **Label** (required) | `iprewrite.reip.io/enabled` | `"true"` |
| Annotation | `iprewrite.reip.io/<guest-iface>-ip` | Method 1: guest OS NIC name + static IP, e.g. `enp1s0-ip` |
| Annotation | `iprewrite.reip.io/<id>-mac` + `<id>-ip` | Method 2: MAC + IP (same `<id>` groups the pair) |
| Annotation | `iprewrite.reip.io/<…>-mode` | `static` \| `dhcp` (optional; default static when `-ip` set) |
| Annotation | `iprewrite.reip.io/dns` | `"8.8.8.8,1.1.1.1"` |
| Annotation | `iprewrite.reip.io/applied` | Fingerprint of desired config (usually stamped automatically) |

Copy-paste fragments: [examples/vm-snippet.yaml](../examples/vm-snippet.yaml).

**Two gates:** (1) namespace allowed by `targetNamespaceMode` / `targetNamespaces`, and (2) template label `enabled=true`.  
**The label is the per-VM opt-in** — annotations alone do not inject.  
**Label alone is not a rewrite** — without at least one `*-ip` **or** `*-mode=dhcp`, the webhook admits the pod unmodified and the disk is untouched.

### When rewrite does / does not run

| Situation | Result |
|-----------|--------|
| Mode **AllowList**, NS **not** in `targetNamespaces` (even if `enabled=true`) | No init inject (0.2.1+) |
| Mode **AllowList**, empty `targetNamespaces` | No inject (deny all) |
| Mode **All**, any NS + `enabled=true` + (`*-ip` or `*-mode=dhcp`) | Inject allowed (SCC auto-bind still uses listed NS only — see §4) |
| Namespace allowed, **no** `enabled=true` | Webhook not invoked; no rewrite |
| `enabled=true`, no `*-ip` and no `*-mode=dhcp` | No inject; guest network unchanged |
| `enabled` + desired config, `applied` matches fingerprint | No inject (noop restart) |
| `enabled` + desired config, `applied` missing or mismatch | Init inject → offline rewrite → `applied` stamped after guest agent confirms |

### Choosing how to bind IP to a NIC (pick **one** method per VM)

The administrator chooses **exactly one** binding style for a given VM (and, later, for a given IPRewriteClaim). **Do not mix** guest-interface-name keys and `*-mac` mappings on the same VM YAML.

| Method | When to use | What you declare |
|--------|-------------|------------------|
| **1 — Guest interface name + IP** | First boot / greenfield when you know the OS NIC name | `iprewrite.reip.io/<guest-iface>-ip` (e.g. `enp1s0-ip`, `eth0-ip`) or `…-mode=dhcp` |
| **2 — MAC + IP** | **DR / black-site / brownfield** where the MAC is the stable NIC identity | `iprewrite.reip.io/<id>-mac` **and** matching `<id>-ip` (or `<id>-mode=dhcp`) |

The operator does **not** invent the binding — **you** annotate. GitOps/automation that acts as admin is fine; the operator never auto-picks a MAC for an IP.

#### Method 1 — Guest interface name (first boot friendly)

If you know how the guest names the NIC (you did your homework for that OS image), bind IP to that name. This works on the **first** virt-launcher start: init looks up NM/ifcfg by device name (and can create a profile for that name on blank goldens).

```yaml
metadata:
  labels:
    iprewrite.reip.io/enabled: "true"
  annotations:
    iprewrite.reip.io/enp1s0-ip: "192.168.100.64/24;192.168.100.1"
    iprewrite.reip.io/dns: "8.8.8.8,1.1.1.1"
# Do NOT also set *-mac on this VM.
```

Caveat: guest names differ by OS/version (`eth0` vs `enp1s0`). Fine when the image is known; brittle across heterogeneous fleets or after NIC renames.

#### Method 2 — MAC + IP (recommended for DR / black site)

For disaster recovery and cold-site restore, the **MAC does not change** when you only change IP annotations or claims. Pin the MAC and bind L3 to it so you are independent of what RHEL 8/9/10 (or Windows) calls the device.

**Advice:** For DR-ready VMs, **pin** `macAddress` **on the KubeVirt interface** in the VirtualMachine spec and use that same value in `*-mac`. Do not rely on “first boot rewrote the VM YAML with a MAC” — KubeVirt assigns the live MAC on the **VMI**; the VirtualMachine object is not always updated.

```yaml
spec:
  template:
    metadata:
      labels:
        iprewrite.reip.io/enabled: "true"
      annotations:
        # <id> only groups -mac with -ip; it is not an OS device name
        iprewrite.reip.io/nic0-mac: "02:00:00:aa:bb:64"
        iprewrite.reip.io/nic0-ip: "192.168.100.64/24;192.168.100.1"
    spec:
      domain:
        devices:
          interfaces:
            - name: secondary
              bridge: {}
              macAddress: "02:00:00:aa:bb:64"   # pin for DR — same as *-mac
```

If the MAC was not pinned at create time: start once, read it from the **VMI**, then switch this VM to Method 2 annotations (and remove Method 1 guest-name keys):

```bash
oc get vmi <vm-name> -n <namespace> \
  -o jsonpath='{range .status.interfaces[*]}{.name}{" "}{.mac}{"\n"}{end}'
```

#### Mutual exclusion

| On one VM (or future Claim) | Allowed? |
|-----------------------------|----------|
| Only guest-iface `-ip` / `-mode` (Method 1) | Yes |
| Only `*-mac` + `*-ip` / `*-mode` (Method 2) | Yes |
| Both Method 1 guest-name keys **and** `*-mac` on the same VM | **No** — choose one method |

The webhook **Denies** virt-launcher admission when Method 1 and Method 2 annotations are mixed on the same pod template (documented exclusivity message). Do not rely on GitOps alone — mixed YAML fails create/update of the launcher pod.

Do **not** also set the same static address in CloudInit `networkData` — that races with offline rewrite. CloudInit `userData` (hostname, scripts) is fine.

---

## 6. First rewrite

1. Leave the VM stopped, or use the first start after clone.
2. Confirm `enabled=true` and the `*-ip` (and optional `dns`) annotations on the template.
3. Start the VM (`virtctl start` or `runStrategy: Always`).
4. The webhook injects init container `ip-rewrite` → libguestfs rewrites the disk → the guest boots.

Expect extra time before the guest can start: roughly **40–50 seconds** on RHEL and **17–18 seconds** on Windows for the offline rewrite. Later restarts with the same IP skip that cost (see below).

---

## 7. Verify

**Injection (operator logs):**

```bash
oc -n ip-rewrite-operator logs deploy/ip-rewrite-operator --tail=100 \
  | grep -E 'Injected IP rewrite|skipping'
```

Look for `Injected IP rewrite init container` and image tag `init-0.2.1`.

**Init container:**

```bash
POD=$(oc get pod -n <vm-namespace> -l kubevirt.io/domain=<vm-name> \
  -o jsonpath='{.items[0].metadata.name}')
oc logs -n <vm-namespace> "$POD" -c ip-rewrite
```

Expect successful OS detection and `IP rewrite entrypoint completed successfully`.

**Guest:** the NIC has the requested IPv4. With the guest agent connected, the operator can stamp `applied` automatically.

---

## 8. Unchanged IP (no-op restart)

When the guest agent confirms the desired config (static: expected IPv4; DHCP: a non-link-local IPv4 on the targeted NIC), the operator writes `iprewrite.reip.io/applied` on the VM template (fingerprint of desired `*-ip` / `*-mode` / `*-mac` / `*-interface` / `dns`). The next stop/start with the **same** desired config **skips** init injection.

Expect operator logs mentioning an applied fingerprint match, and **no** `ip-rewrite` init on the virt-launcher pod.

---

## 9. Change the IP again

Edit `iprewrite.reip.io/<iface>-ip` and/or `dns` on the template. The fingerprint no longer matches, so the next start injects and rewrites again. After the guest comes up on the new address, `applied` is updated automatically.

---

## 10. Limitations

- IPv4 only (no IPv6); no hostname rewrite; no BitLocker
- PVC-backed root disks only; live-migration virt-launcher pods are not rewritten
- Admission webhook is installed with `failurePolicy: Ignore` (fail-open). `IPRewriteConfig.spec.webhookFailurePolicy` does not change the live MWC
- Supported guests: RHEL 7–10 and Windows Server 2016–2025 / Windows 11 only (CentOS Stream and other clones are not supported)

---

## 11. Troubleshooting

| Symptom | What to check |
|---------|----------------|
| No init injected | Label `iprewrite.reip.io/enabled=true` on **template** labels; NS allowed (`AllowList` membership or mode `All`); at least one `*-ip` or `*-mode=dhcp`; webhook CA bundle present; `applied` does not already match desired fingerprint |
| Init runs in an unexpected namespace | Confirm `targetNamespaceMode` / `targetNamespaces`; under AllowList only listed NS receive inject |
| Linux rewrite fails / interface not found | Method 1: `<guest-iface>` must match NM/ifcfg (`enp1s0` vs `eth0`). Method 2: ensure `*-mac` matches the NIC and you did not also leave Method 1 guest-name keys on the same VM |
| Init fails OS detection | Supported guest OS; root PVC mounted into the init; image tag `init-0.2.1` |
| Preparing a VM for DR / black site | Use Method 2: pin `macAddress` on the KubeVirt interface and bind rewrite with `*-mac` + `*-ip` |
| Do not know which MAC to annotate | Pin `macAddress` up front, or `oc get vmi …` after first start (VM YAML may still omit MAC), then use Method 2 only |
| `applied` never stamped | Guest agent connected; expected IPv4 visible to the agent; NS allowed by mode/list; label still `enabled=true` |
| IP does not stick after boot | CloudInit `networkData` (or similar) overriding the offline config — remove conflicting guest network cloud-init |
| Windows shows Install Windows / “unexpected restart” | Disk left mid-Setup from a short verify boot. Re-clone from a finished golden image or snapshot |
| Image pull errors from Quay | Node can reach `quay.io`; if using a private mirror/repo, pull secret + `imagePullSecrets` on the operator SA/Deployment |
| Odd webhook or duplicate operator behavior | Do not run a kustomize Deployment and an OLM Subscription for this operator at the same time |

---

## Further reading

| Document | Audience |
|----------|----------|
| [architecture.md](architecture.md) | How webhook, init, and applied-stamping fit together |
| [olm.md](olm.md) | OLM packaging and catalog (maintainers / advanced install) |
| [CHANGELOG.md](../CHANGELOG.md) | 0.2.1 release notes |
| [test-records/](test-records/README.md) | Scrubbed beta validation matrix and gates |
| [ROADMAP.md](ROADMAP.md) | Closed 0.2.1; planned 0.2.2 |
