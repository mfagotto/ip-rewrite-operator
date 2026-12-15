#!/usr/bin/env bash
set -euo pipefail
#
# RHEL IP Rewrite Handler — Augeas-Based
#
# Rewrites guest IPv4 (and optional DNS) on RHEL 7/8/9/10 filesystems
# using guestfish and Augeas. Supports both ifcfg (Shellvars.lns) and
# NetworkManager keyfile (NetworkManager.lns) config formats.
#
# Declarative annotations win:
#   mode=static — convert on-disk DHCP (BOOTPROTO=dhcp/bootp or NM method=auto/dhcp)
#                 to static; set IP/prefix/gateway (and optional DNS).
#   mode=dhcp   — set BOOTPROTO=dhcp / ipv4.method=auto; clear static address fields.
#
# Called by entrypoint.sh via 'source'. All configuration is available
# through exported REWRITE_* environment variables:
#   REWRITE_DISK          - Path to the boot disk
#   REWRITE_OS_NAME       - OS family (linux)
#   REWRITE_OS_DISTRO     - Distribution (rhel)
#   REWRITE_OS_MAJOR      - Major version (7, 8, 9, 10)
#   REWRITE_OS_MINOR      - Minor version
#   REWRITE_OS_PRODUCT    - Full product name
#   REWRITE_DNS           - Comma-separated DNS servers (optional)
#   REWRITE_IFACE_COUNT   - Number of interfaces to configure
#   REWRITE_IFACE_<N>     - Logical id / guest name fallback (e.g., eth0)
#   REWRITE_MODE_<N>      - dhcp|static (default static)
#   REWRITE_MAC_<N>       - Optional MAC (preferred match over guest name)
#   REWRITE_KV_INTERFACE_<N> - Optional KubeVirt iface name (logging)
#   REWRITE_IP_<N>        - IP address (required for static)
#   REWRITE_PREFIX_<N>    - Prefix length (required for static)
#   REWRITE_GATEWAY_<N>   - Gateway address (required for static)
#
# Interface detection strategies (tried in order):
#   0. MAC match — NM 802-3-ethernet/mac-address or ifcfg HWADDR
#   1. NM keyfile — Augeas match on /etc/NetworkManager/system-connections/
#   2. ifcfg by DEVICE — Augeas match on /etc/sysconfig/network-scripts/ifcfg-*/DEVICE
#   3. ifcfg by filename — file check for /etc/sysconfig/network-scripts/ifcfg-<iface>
#   4. nm_create — create a new NM keyfile from scratch (RHEL 8+ cloud-init VMs)
#
# Two-phase approach:
#   Phase 1 (read-only):  Detect config format for each interface
#   Phase 2 (read-write): Apply aug-set commands or create new keyfiles

# ---------------------------------------------------------------------------
# Validate required environment variables
# ---------------------------------------------------------------------------

if [[ -z "${REWRITE_DISK:-}" ]]; then
    log_error "REWRITE_DISK is not set"
    return 1
fi

if [[ ! -e "${REWRITE_DISK}" ]]; then
    log_error "REWRITE_DISK does not exist: ${REWRITE_DISK}"
    return 1
fi

if [[ -z "${REWRITE_IFACE_COUNT:-}" ]] || (( REWRITE_IFACE_COUNT < 1 )); then
    log_error "REWRITE_IFACE_COUNT is not set or is zero"
    return 1
fi

for ((i = 0; i < REWRITE_IFACE_COUNT; i++)); do
    iface_var="REWRITE_IFACE_${i}"
    mode_var="REWRITE_MODE_${i}"
    ip_var="REWRITE_IP_${i}"
    prefix_var="REWRITE_PREFIX_${i}"
    gw_var="REWRITE_GATEWAY_${i}"

    if [[ -z "${!iface_var:-}" ]]; then
        log_error "Missing required variable for interface index ${i}: ${iface_var}"
        return 1
    fi

    mode="${!mode_var:-static}"
    if [[ "${mode}" != "static" && "${mode}" != "dhcp" ]]; then
        log_error "Invalid ${mode_var}='${mode}': must be dhcp or static"
        return 1
    fi

    # mode=dhcp: IP/PREFIX/GATEWAY not required
    if [[ "${mode}" == "static" ]]; then
        if [[ -z "${!ip_var:-}" || -z "${!prefix_var:-}" || -z "${!gw_var:-}" ]]; then
            log_error "Missing required static variables for interface index ${i}: ${ip_var}, ${prefix_var}, ${gw_var}"
            return 1
        fi
    fi
done

log_info "RHEL handler invoked"
log_info "  Disk: ${REWRITE_DISK}"
log_info "  OS: ${REWRITE_OS_PRODUCT:-unknown} (${REWRITE_OS_DISTRO:-unknown} ${REWRITE_OS_MAJOR:-?}.${REWRITE_OS_MINOR:-?})"
log_info "  Interfaces: ${REWRITE_IFACE_COUNT}"

# Temp directory for RHEL handler scratch files (cleaned up on EXIT)
RHEL_HANDLER_TMPDIR=$(mktemp -d /tmp/rhel-handler-XXXXXX)
_RHEL_PREV_TRAP=$(trap -p EXIT 2>/dev/null || true)
rhel_handler_cleanup() {
    rm -rf "${RHEL_HANDLER_TMPDIR}" 2>/dev/null || true
}
trap rhel_handler_cleanup EXIT

# ---------------------------------------------------------------------------
# Phase 1: Discovery (read-only guestfish session)
#
# Discover all NM keyfile interface-name paths, ifcfg DEVICE paths, and
# ifcfg BOOTPROTO paths in a single read-only session.
# ---------------------------------------------------------------------------

log_info "Phase 1: Detecting config format for each interface..."

discovery_commands="aug-init / 0
aug-match '/files/etc/NetworkManager/system-connections/*/connection/interface-name'
aug-match '/files/etc/NetworkManager/system-connections/*/802-3-ethernet/mac-address'
aug-match '/files/etc/sysconfig/network-scripts/ifcfg-*/DEVICE'
aug-match '/files/etc/sysconfig/network-scripts/ifcfg-*/HWADDR'
aug-match '/files/etc/sysconfig/network-scripts/ifcfg-*/BOOTPROTO'
"

GF_STDERR=$(mktemp /tmp/gf-stderr-XXXXXX.txt)
discovery_output=""
discovery_rc=0
discovery_output=$(echo -e "${discovery_commands}" | guestfish --ro -a "${REWRITE_DISK}" -i 2>"${GF_STDERR}") || discovery_rc=$?

if [[ -s "${GF_STDERR}" ]]; then
    log_warn "Phase 1 guestfish stderr: $(cat "${GF_STDERR}")"
fi
: > "${GF_STDERR}"

if (( discovery_rc != 0 )); then
    log_error "Phase 1 guestfish discovery failed (exit code ${discovery_rc})"
    log_error "Output: ${discovery_output}"
    rm -f "${GF_STDERR}"
    return 1
fi

log_info "Phase 1: Discovery output received"

# Parse discovery output into path categories.
# Filter to lines starting with /files/ to exclude any stray guestfish output.
nm_paths=()
nm_mac_paths=()
ifcfg_device_paths=()
ifcfg_hwaddr_paths=()
ifcfg_bootproto_paths=()

while IFS= read -r line; do
    [[ -z "${line}" ]] && continue
    [[ "${line}" == /files/* ]] || continue
    if [[ "${line}" == */connection/interface-name ]]; then
        nm_paths+=("${line}")
    elif [[ "${line}" == */802-3-ethernet/mac-address ]]; then
        nm_mac_paths+=("${line}")
    elif [[ "${line}" == */DEVICE ]]; then
        ifcfg_device_paths+=("${line}")
    elif [[ "${line}" == */HWADDR ]]; then
        ifcfg_hwaddr_paths+=("${line}")
    elif [[ "${line}" == */BOOTPROTO ]]; then
        ifcfg_bootproto_paths+=("${line}")
    fi
done <<< "${discovery_output}"

log_info "  Found ${#nm_paths[@]} NM iface-name(s), ${#nm_mac_paths[@]} NM mac-address(es), ${#ifcfg_device_paths[@]} ifcfg DEVICE(s), ${#ifcfg_hwaddr_paths[@]} ifcfg HWADDR(s), ${#ifcfg_bootproto_paths[@]} ifcfg BOOTPROTO(s)"

# ---------------------------------------------------------------------------
# Phase 1b: Resolve values from discovered paths
# ---------------------------------------------------------------------------

declare -A NM_IFACE_PATHS=()     # iface_name -> augeas file path prefix
declare -A NM_MAC_PATHS=()       # lowercase mac -> augeas file path prefix
declare -A IFCFG_IFACE_PATHS=()  # iface_name -> augeas file path prefix
declare -A IFCFG_MAC_PATHS=()    # lowercase mac -> augeas file path prefix
declare -A IFCFG_BOOTPROTO=()    # augeas file path prefix -> bootproto value
declare -A KNOWN_IFCFG_FILES=()  # augeas file path prefix -> 1 (all discovered ifcfg paths)

_rhel_normalize_mac() {
    printf '%s' "$1" | tr '[:upper:]' '[:lower:]'
}

_resolve_path_count=$(( ${#nm_paths[@]} + ${#nm_mac_paths[@]} + ${#ifcfg_device_paths[@]} + ${#ifcfg_hwaddr_paths[@]} + ${#ifcfg_bootproto_paths[@]} ))

if (( _resolve_path_count > 0 )); then
    resolve_commands="aug-init / 0\n"
    for p in "${nm_paths[@]}"; do
        resolve_commands+="aug-get '${p}'\n"
    done
    for p in "${nm_mac_paths[@]}"; do
        resolve_commands+="aug-get '${p}'\n"
    done
    for p in "${ifcfg_device_paths[@]}"; do
        resolve_commands+="aug-get '${p}'\n"
    done
    for p in "${ifcfg_hwaddr_paths[@]}"; do
        resolve_commands+="aug-get '${p}'\n"
    done
    for p in "${ifcfg_bootproto_paths[@]}"; do
        resolve_commands+="aug-get '${p}'\n"
    done

    resolve_output=""
    resolve_rc=0
    resolve_output=$(echo -e "${resolve_commands}" | guestfish --ro -a "${REWRITE_DISK}" -i 2>"${GF_STDERR}") || resolve_rc=$?

    if [[ -s "${GF_STDERR}" ]]; then
        log_warn "Phase 1b guestfish stderr: $(cat "${GF_STDERR}")"
    fi
    : > "${GF_STDERR}"

    if (( resolve_rc != 0 )); then
        log_error "Phase 1b guestfish resolve failed (exit code ${resolve_rc})"
        log_error "Output: ${resolve_output}"
        rm -f "${GF_STDERR}"
        return 1
    fi

    # Parse resolve output: values come back one per line in order
    resolve_values=()
    while IFS= read -r line; do
        [[ -z "${line}" ]] && continue
        resolve_values+=("${line}")
    done <<< "${resolve_output}"

    val_idx=0

    # Map NM keyfile paths to interface names (with duplicate detection)
    for p in "${nm_paths[@]}"; do
        iface_name="${resolve_values[${val_idx}]:-}"
        if [[ -n "${iface_name}" ]]; then
            file_prefix="${p%/connection/interface-name}"
            if [[ -n "${NM_IFACE_PATHS[${iface_name}]+isset}" ]]; then
                existing="${NM_IFACE_PATHS[${iface_name}]}"
                log_warn "Duplicate NM profiles for interface '${iface_name}': ${existing} and ${file_prefix}"
                log_warn "Using first discovered profile: ${existing}"
            else
                NM_IFACE_PATHS["${iface_name}"]="${file_prefix}"
                log_info "  NM keyfile: interface '${iface_name}' at ${file_prefix}"
            fi
        fi
        val_idx=$((val_idx + 1))
    done

    # Map NM mac-address paths
    for p in "${nm_mac_paths[@]}"; do
        mac_val="${resolve_values[${val_idx}]:-}"
        if [[ -n "${mac_val}" ]]; then
            mac_key="$(_rhel_normalize_mac "${mac_val}")"
            file_prefix="${p%/802-3-ethernet/mac-address}"
            if [[ -n "${NM_MAC_PATHS[${mac_key}]+isset}" ]]; then
                log_warn "Duplicate NM profiles for MAC '${mac_key}': ${NM_MAC_PATHS[${mac_key}]} and ${file_prefix} — using first"
            else
                NM_MAC_PATHS["${mac_key}"]="${file_prefix}"
                log_info "  NM keyfile: MAC '${mac_key}' at ${file_prefix}"
            fi
        fi
        val_idx=$((val_idx + 1))
    done

    # Map ifcfg DEVICE paths to interface names
    for p in "${ifcfg_device_paths[@]}"; do
        iface_name="${resolve_values[${val_idx}]:-}"
        if [[ -n "${iface_name}" ]]; then
            file_prefix="${p%/DEVICE}"
            IFCFG_IFACE_PATHS["${iface_name}"]="${file_prefix}"
            KNOWN_IFCFG_FILES["${file_prefix}"]=1
            log_info "  ifcfg: interface '${iface_name}' at ${file_prefix}"
        fi
        val_idx=$((val_idx + 1))
    done

    # Map ifcfg HWADDR paths
    for p in "${ifcfg_hwaddr_paths[@]}"; do
        mac_val="${resolve_values[${val_idx}]:-}"
        if [[ -n "${mac_val}" ]]; then
            mac_key="$(_rhel_normalize_mac "${mac_val}")"
            file_prefix="${p%/HWADDR}"
            IFCFG_MAC_PATHS["${mac_key}"]="${file_prefix}"
            KNOWN_IFCFG_FILES["${file_prefix}"]=1
            log_info "  ifcfg: MAC '${mac_key}' at ${file_prefix}"
        fi
        val_idx=$((val_idx + 1))
    done

    # Map ifcfg BOOTPROTO values to file prefixes
    for p in "${ifcfg_bootproto_paths[@]}"; do
        bootproto_val="${resolve_values[${val_idx}]:-}"
        file_prefix="${p%/BOOTPROTO}"
        IFCFG_BOOTPROTO["${file_prefix}"]="${bootproto_val}"
        KNOWN_IFCFG_FILES["${file_prefix}"]=1
        val_idx=$((val_idx + 1))
    done
fi

# ---------------------------------------------------------------------------
# Match each requested interface to its config file and format
# ---------------------------------------------------------------------------

declare -a IFACE_NAMES=()
declare -a IFACE_FORMATS=()    # "nm", "ifcfg", or "nm_create"
declare -a IFACE_AUG_PATHS=()  # Augeas file path prefix
declare -a IFACE_MODES=()      # dhcp|static

_rhel_log_ifcfg_mode_transition() {
    local target_iface="$1"
    local aug_path="$2"
    local mode="$3"
    local bootproto="${IFCFG_BOOTPROTO[${aug_path}]:-}"
    if [[ "${mode}" == "static" && ( "${bootproto}" == "dhcp" || "${bootproto}" == "bootp" ) ]]; then
        log_info "  Interface '${target_iface}': ifcfg BOOTPROTO=${bootproto} — will convert to static (declarative reIP wins)"
    elif [[ "${mode}" == "dhcp" && "${bootproto}" != "dhcp" && "${bootproto}" != "bootp" && -n "${bootproto}" ]]; then
        log_info "  Interface '${target_iface}': ifcfg BOOTPROTO=${bootproto} — will convert to dhcp (declarative reIP wins)"
    fi
}

for ((i = 0; i < REWRITE_IFACE_COUNT; i++)); do
    iface_var="REWRITE_IFACE_${i}"
    mode_var="REWRITE_MODE_${i}"
    mac_var="REWRITE_MAC_${i}"
    kv_var="REWRITE_KV_INTERFACE_${i}"
    target_iface="${!iface_var}"
    target_mode="${!mode_var:-static}"
    target_mac="${!mac_var:-}"
    kv_iface="${!kv_var:-}"

    if [[ -n "${kv_iface}" ]]; then
        log_info "  Interface '${target_iface}': KubeVirt iface=${kv_iface} (logging; MAC preferred when set)"
    fi

    format=""
    aug_path=""

    # Strategy 0: MAC match (HWADDR / mac-address) — Method 2 binding
    if [[ -n "${target_mac}" ]]; then
        mac_key="$(_rhel_normalize_mac "${target_mac}")"
        if [[ -n "${NM_MAC_PATHS[${mac_key}]+isset}" ]]; then
            format="nm"
            aug_path="${NM_MAC_PATHS[${mac_key}]}"
            log_info "  Interface '${target_iface}': matched NM keyfile by MAC ${mac_key} at ${aug_path}"
        elif [[ -n "${IFCFG_MAC_PATHS[${mac_key}]+isset}" ]]; then
            aug_path="${IFCFG_MAC_PATHS[${mac_key}]}"
            _rhel_log_ifcfg_mode_transition "${target_iface}" "${aug_path}" "${target_mode}"
            format="ifcfg"
            log_info "  Interface '${target_iface}': matched ifcfg by HWADDR ${mac_key} at ${aug_path}"
        else
            # Method 2: do not treat <id> as a guest device name (nic0 ≠ eth0).
            # Fall through to Strategy 4 nm_create with mac-address only.
            log_info "  Interface '${target_iface}': MAC ${mac_key} not on disk yet — will nm_create by MAC"
        fi
    fi

    # Strategy 1: Check NM keyfile by interface-name (Method 1: guest OS name)
    if [[ -z "${format}" && -z "${target_mac}" && -n "${NM_IFACE_PATHS[${target_iface}]+isset}" ]]; then
        format="nm"
        aug_path="${NM_IFACE_PATHS[${target_iface}]}"
        log_info "  Interface '${target_iface}': matched NM keyfile at ${aug_path}"
        # After Method 2, a MAC-bound keyfile (e.g. nic0.nmconnection) often remains.
        # NM activates the MAC profile over a name-only eth0.nmconnection — sync both when
        # exactly one MAC-bound ethernet profile exists (typical single-NIC guest).
        if (( ${#NM_MAC_PATHS[@]} == 1 )); then
            for mac_key in "${!NM_MAC_PATHS[@]}"; do
                sib="${NM_MAC_PATHS[${mac_key}]}"
                if [[ "${sib}" != "${aug_path}" ]]; then
                    aug_path="${aug_path} ${sib}"
                    log_info "  Interface '${target_iface}': also syncing MAC-bound keyfile at ${sib} (dual-profile)"
                fi
            done
        fi

    # Strategy 2: Check ifcfg by DEVICE field (Method 1 only)
    elif [[ -z "${format}" && -z "${target_mac}" && -n "${IFCFG_IFACE_PATHS[${target_iface}]+isset}" ]]; then
        aug_path="${IFCFG_IFACE_PATHS[${target_iface}]}"
        _rhel_log_ifcfg_mode_transition "${target_iface}" "${aug_path}" "${target_mode}"
        format="ifcfg"
        log_info "  Interface '${target_iface}': matched ifcfg (DEVICE) at ${aug_path}"

    elif [[ -z "${format}" && -z "${target_mac}" ]]; then
        # Strategy 3: Check ifcfg by filename convention (ifcfg-<iface>) — Method 1 only
        candidate_path="/files/etc/sysconfig/network-scripts/ifcfg-${target_iface}"

        # If this path was discovered with a different DEVICE, skip it
        if [[ -n "${KNOWN_IFCFG_FILES[${candidate_path}]+isset}" ]]; then
            log_warn "  ifcfg file at ${candidate_path} exists but DEVICE differs from '${target_iface}' — skipping filename match"
        else
            # Verify the file exists in the guest filesystem
            fs_candidate="/etc/sysconfig/network-scripts/ifcfg-${target_iface}"
            verify_output=""
            verify_rc=0
            verify_output=$(echo "is-file '${fs_candidate}'" | guestfish --ro -a "${REWRITE_DISK}" -i 2>"${GF_STDERR}") || verify_rc=$?
            if [[ -s "${GF_STDERR}" ]]; then
                log_warn "Strategy 3 guestfish stderr: $(cat "${GF_STDERR}")"
            fi
            : > "${GF_STDERR}"

            if (( verify_rc == 0 )) && [[ "${verify_output}" == "true" ]]; then
                bp_cmd="aug-init / 0\naug-get '${candidate_path}/BOOTPROTO'"
                bp_output=""
                bp_rc=0
                bp_output=$(echo -e "${bp_cmd}" | guestfish --ro -a "${REWRITE_DISK}" -i 2>"${GF_STDERR}") || bp_rc=$?
                : > "${GF_STDERR}"

                if (( bp_rc == 0 )); then
                    IFCFG_BOOTPROTO["${candidate_path}"]="${bp_output}"
                    _rhel_log_ifcfg_mode_transition "${target_iface}" "${candidate_path}" "${target_mode}"
                fi

                format="ifcfg"
                aug_path="${candidate_path}"
                log_info "  Interface '${target_iface}': matched ifcfg (filename convention) at ${aug_path}"
            fi
        fi
    fi

    # Strategy 1b: Method 1 when disk only has a MAC-bound profile (common after Method 2).
    # Prefer rewriting that profile over nm_create — otherwise NM keeps the MAC profile's IP
    # and ignores a newly created interface-name keyfile.
    if [[ -z "${format}" && -z "${target_mac}" && ${#NM_MAC_PATHS[@]} -eq 1 ]]; then
        for mac_key in "${!NM_MAC_PATHS[@]}"; do
            format="nm"
            aug_path="${NM_MAC_PATHS[${mac_key}]}"
            log_info "  Interface '${target_iface}': Method 1 using sole MAC-bound keyfile at ${aug_path} (mac=${mac_key})"
        done
    fi

    # Strategy 4: Create a new NM keyfile from scratch (RHEL 8+)
    # Cloud-init VMs typically have no persistent network config on disk;
    # cloud-init generates connections at runtime in /run/. We create a
    # persistent keyfile so the IP rewrite takes effect before cloud-init.
    if [[ -z "${format}" && "${REWRITE_OS_MAJOR:-0}" -ge 8 ]]; then
        log_info "  No existing config found for '${target_iface}' — will create NM keyfile (Strategy 4)"
        format="nm_create"
        aug_path=""   # not applicable — we write the file directly via guestfish
    fi

    if [[ -z "${format}" ]]; then
        log_error "Interface '${target_iface}' not found in any config file on the guest filesystem"
        log_error "Searched: NM keyfiles in /etc/NetworkManager/system-connections/, ifcfg files in /etc/sysconfig/network-scripts/"
        rm -f "${GF_STDERR}"
        return 1
    fi

    IFACE_NAMES+=("${target_iface}")
    IFACE_FORMATS+=("${format}")
    IFACE_AUG_PATHS+=("${aug_path}")
    IFACE_MODES+=("${target_mode}")
done

# ---------------------------------------------------------------------------
# Phase 2: Rewrite (read-write guestfish session)
# ---------------------------------------------------------------------------

log_info "Phase 2: Applying IP configuration..."

# ---------------------------------------------------------------------------
# Phase 2a: Handle nm_create interfaces (write new NM keyfiles to disk)
# ---------------------------------------------------------------------------
NM_CREATE_FILES=()   # local temp files to upload

for ((i = 0; i < REWRITE_IFACE_COUNT; i++)); do
    if [[ "${IFACE_FORMATS[${i}]}" != "nm_create" ]]; then
        continue
    fi

    iface_var="REWRITE_IFACE_${i}"
    mac_var="REWRITE_MAC_${i}"
    ip_var="REWRITE_IP_${i}"
    prefix_var="REWRITE_PREFIX_${i}"
    gw_var="REWRITE_GATEWAY_${i}"

    target_iface="${!iface_var}"
    target_mode="${IFACE_MODES[${i}]}"
    target_mac="${!mac_var:-}"
    target_ip="${!ip_var:-}"
    target_prefix="${!prefix_var:-}"
    target_gw="${!gw_var:-}"

    if [[ "${target_mode}" == "dhcp" ]]; then
        log_info "  Creating NM keyfile for '${target_iface}': mode=dhcp (method=auto)"
    else
        log_info "  Creating NM keyfile for '${target_iface}': ${target_ip}/${target_prefix} gw ${target_gw}"
    fi

    # Build NM keyfile content.
    # When a MAC is set, do NOT pin interface-name — NM requires both to match, and
    # the logical rewrite id (e.g. nic0) is not the guest NIC name (eth0/enp*).
    # Match by mac-address only so nm_create works on blank goldens.
    nm_keyfile_content="[connection]
id=${target_iface}
type=ethernet
autoconnect=true
autoconnect-priority=1
"
    if [[ -n "${target_mac}" ]]; then
        nm_keyfile_content+="
[802-3-ethernet]
mac-address=${target_mac}
"
    else
        nm_keyfile_content+="interface-name=${target_iface}
"
    fi

    if [[ "${target_mode}" == "dhcp" ]]; then
        nm_keyfile_content+="
[ipv4]
method=auto"
    else
        nm_keyfile_content+="
[ipv4]
method=manual
address1=${target_ip}/${target_prefix},${target_gw}"
    fi

    # DNS (optional) — semicolon-separated with trailing semicolon
    if [[ -n "${REWRITE_DNS:-}" ]]; then
        dns_value="${REWRITE_DNS//,/;}"
        dns_value="${dns_value};"
        nm_keyfile_content+="
dns=${dns_value}"
    fi

    nm_keyfile_content+="

[ipv6]
method=disabled
"

    # Write keyfile to a local temp file
    NM_KEYFILE_LOCAL=$(mktemp "${RHEL_HANDLER_TMPDIR}/nm-keyfile-${target_iface}-XXXXXX.nmconnection")
    echo "${nm_keyfile_content}" > "${NM_KEYFILE_LOCAL}"

    # Record the guest path and local file for upload
    NM_GUEST_PATH="/etc/NetworkManager/system-connections/${target_iface}.nmconnection"
    NM_CREATE_FILES+=("${NM_KEYFILE_LOCAL}:${NM_GUEST_PATH}")

    log_info "  NM keyfile prepared: ${NM_GUEST_PATH}"
done

# Upload any new NM keyfiles via guestfish (ext4/xfs mounts are not blocked)
if [[ ${#NM_CREATE_FILES[@]} -gt 0 ]]; then
    log_info "Phase 2a: Uploading ${#NM_CREATE_FILES[@]} new NM keyfile(s) to disk..."

    # guestfish upload creates unlabeled files; under SELINUX=enforcing, NM keyfiles
    # must be NetworkManager_etc_rw_t (matches /etc/NetworkManager/system-connections fcontext).
    # guestfish API: setxattr xattr val vallen path
    NM_SELINUX_CTX="system_u:object_r:NetworkManager_etc_rw_t:s0"
    upload_cmds=""
    for entry in "${NM_CREATE_FILES[@]}"; do
        local_file="${entry%%:*}"
        guest_path="${entry#*:}"
        upload_cmds+="upload '${local_file}' '${guest_path}'\n"
        upload_cmds+="chmod 0600 '${guest_path}'\n"
        upload_cmds+="setxattr security.selinux '${NM_SELINUX_CTX}' ${#NM_SELINUX_CTX} '${guest_path}'\n"
    done

    upload_output=""
    upload_rc=0
    upload_output=$(echo -e "${upload_cmds}" | guestfish -a "${REWRITE_DISK}" -i 2>"${GF_STDERR}") || upload_rc=$?

    if [[ -s "${GF_STDERR}" ]]; then
        log_warn "Phase 2a guestfish stderr: $(cat "${GF_STDERR}")"
    fi
    : > "${GF_STDERR}"

    if (( upload_rc != 0 )); then
        log_error "Phase 2a guestfish upload failed (exit code ${upload_rc})"
        log_error "Output: ${upload_output}"
        rm -f "${GF_STDERR}"
        return 1
    fi

    log_info "Phase 2a: NM keyfiles uploaded successfully"
fi

# ---------------------------------------------------------------------------
# Phase 2b: Augeas-based rewrite for existing configs (nm / ifcfg formats)
# ---------------------------------------------------------------------------

gf_commands="aug-init / 0\n"
has_augeas_changes=false

for ((i = 0; i < REWRITE_IFACE_COUNT; i++)); do
    iface_var="REWRITE_IFACE_${i}"
    ip_var="REWRITE_IP_${i}"
    prefix_var="REWRITE_PREFIX_${i}"
    gw_var="REWRITE_GATEWAY_${i}"

    target_iface="${!iface_var}"
    target_mode="${IFACE_MODES[${i}]}"
    target_ip="${!ip_var:-}"
    target_prefix="${!prefix_var:-}"
    target_gw="${!gw_var:-}"
    aug_path="${IFACE_AUG_PATHS[${i}]}"
    format="${IFACE_FORMATS[${i}]}"

    # nm_create is already handled above
    if [[ "${format}" == "nm_create" ]]; then
        continue
    fi

    has_augeas_changes=true
    if [[ "${target_mode}" == "dhcp" ]]; then
        log_info "  Rewriting interface '${target_iface}' (${format}): mode=dhcp"
    else
        log_info "  Rewriting interface '${target_iface}' (${format}): ${target_ip}/${target_prefix} gw ${target_gw}"
    fi

    # Method 1 may sync a sibling MAC-bound keyfile (space-separated aug paths).
    # shellcheck disable=SC2206
    aug_path_list=(${aug_path})
    for aug_path in "${aug_path_list[@]}"; do
    if [[ "${format}" == "ifcfg" ]]; then
        if [[ "${target_mode}" == "dhcp" ]]; then
            gf_commands+="aug-set '${aug_path}/BOOTPROTO' 'dhcp'\n"
            # Clear static IP fields
            gf_commands+="aug-rm '${aug_path}/IPADDR'\n"
            gf_commands+="aug-rm '${aug_path}/PREFIX'\n"
            gf_commands+="aug-rm '${aug_path}/GATEWAY'\n"
            gf_commands+="aug-rm '${aug_path}/NETMASK'\n"
            gf_commands+="aug-rm '${aug_path}/IPADDR0'\n"
            gf_commands+="aug-rm '${aug_path}/PREFIX0'\n"
            gf_commands+="aug-rm '${aug_path}/GATEWAY0'\n"
        else
            # Set primary IP fields (DHCP → static conversion)
            gf_commands+="aug-set '${aug_path}/IPADDR' '${target_ip}'\n"
            gf_commands+="aug-set '${aug_path}/PREFIX' '${target_prefix}'\n"
            gf_commands+="aug-set '${aug_path}/GATEWAY' '${target_gw}'\n"
            gf_commands+="aug-set '${aug_path}/BOOTPROTO' 'none'\n"

            # Clear stale NETMASK (conflicts with PREFIX)
            gf_commands+="aug-rm '${aug_path}/NETMASK'\n"

            # Clear numbered variants (IPADDR0/PREFIX0/GATEWAY0 conflict with unnumbered)
            gf_commands+="aug-rm '${aug_path}/IPADDR0'\n"
            gf_commands+="aug-rm '${aug_path}/PREFIX0'\n"
            gf_commands+="aug-rm '${aug_path}/GATEWAY0'\n"
        fi

        # DNS: set when REWRITE_DNS provided; clear DNS* when switching to dhcp without DNS
        if [[ -n "${REWRITE_DNS:-}" ]]; then
            IFS=',' read -ra dns_servers <<< "${REWRITE_DNS}"
            for ((d = 0; d < ${#dns_servers[@]}; d++)); do
                dns_idx=$((d + 1))
                gf_commands+="aug-set '${aug_path}/DNS${dns_idx}' '${dns_servers[${d}]}'\n"
            done
            for ((d = ${#dns_servers[@]} + 1; d <= 10; d++)); do
                gf_commands+="aug-rm '${aug_path}/DNS${d}'\n"
            done
        elif [[ "${target_mode}" == "dhcp" ]]; then
            for ((d = 1; d <= 10; d++)); do
                gf_commands+="aug-rm '${aug_path}/DNS${d}'\n"
            done
        fi

    elif [[ "${format}" == "nm" ]]; then
        if [[ "${target_mode}" == "dhcp" ]]; then
            gf_commands+="aug-set '${aug_path}/ipv4/method' 'auto'\n"
            gf_commands+="aug-rm '${aug_path}/ipv4/address1'\n"
            gf_commands+="aug-rm '${aug_path}/ipv4/gateway'\n"
            gf_commands+="aug-rm '${aug_path}/ipv4/route1'\n"
            if [[ -n "${REWRITE_DNS:-}" ]]; then
                dns_value="${REWRITE_DNS//,/;}"
                dns_value="${dns_value};"
                gf_commands+="aug-set '${aug_path}/ipv4/dns' '${dns_value}'\n"
            else
                gf_commands+="aug-rm '${aug_path}/ipv4/dns'\n"
            fi
        else
            # Set method and combined address1 (IP/prefix,gateway)
            gf_commands+="aug-set '${aug_path}/ipv4/method' 'manual'\n"
            gf_commands+="aug-set '${aug_path}/ipv4/address1' '${target_ip}/${target_prefix},${target_gw}'\n"

            # Clear standalone gateway key (would override address1 combined form)
            gf_commands+="aug-rm '${aug_path}/ipv4/gateway'\n"
            # Clear stale route1 if present
            gf_commands+="aug-rm '${aug_path}/ipv4/route1'\n"

            # DNS (optional) — semicolon-separated with trailing semicolon
            if [[ -n "${REWRITE_DNS:-}" ]]; then
                dns_value="${REWRITE_DNS//,/;}"
                dns_value="${dns_value};"
                gf_commands+="aug-set '${aug_path}/ipv4/dns' '${dns_value}'\n"
            fi
        fi
    fi
    done
done

if [[ "${has_augeas_changes}" == "true" ]]; then
    gf_commands+="aug-save\n"

    # chmod 0600 on modified NM keyfiles (NetworkManager ignores files without 0600).
    # Also (re)apply SELinux type: unlabeled uploads or prior rewrites without labels
    # leave keyfiles without security.selinux; enforcing guests need NetworkManager_etc_rw_t.
    # ifcfg in-place Augeas edits normally keep net_conf_t; set explicitly for consistency.
    # guestfish API: setxattr xattr val vallen path
    NM_SELINUX_CTX="system_u:object_r:NetworkManager_etc_rw_t:s0"
    IFCFG_SELINUX_CTX="system_u:object_r:net_conf_t:s0"
    for ((i = 0; i < REWRITE_IFACE_COUNT; i++)); do
        if [[ "${IFACE_FORMATS[${i}]}" == "nm" ]]; then
            # shellcheck disable=SC2206
            for one_aug in ${IFACE_AUG_PATHS[${i}]}; do
                fs_path="${one_aug#/files}"
                gf_commands+="chmod 0600 '${fs_path}'\n"
                gf_commands+="setxattr security.selinux '${NM_SELINUX_CTX}' ${#NM_SELINUX_CTX} '${fs_path}'\n"
            done
        elif [[ "${IFACE_FORMATS[${i}]}" == "ifcfg" ]]; then
            # shellcheck disable=SC2206
            for one_aug in ${IFACE_AUG_PATHS[${i}]}; do
                fs_path="${one_aug#/files}"
                gf_commands+="setxattr security.selinux '${IFCFG_SELINUX_CTX}' ${#IFCFG_SELINUX_CTX} '${fs_path}'\n"
            done
        fi
    done

    log_info "Phase 2b: Executing Augeas rewrite commands..."

    rewrite_output=""
    rewrite_rc=0
    rewrite_output=$(echo -e "${gf_commands}" | guestfish -a "${REWRITE_DISK}" -i 2>"${GF_STDERR}") || rewrite_rc=$?

    if [[ -s "${GF_STDERR}" ]]; then
        log_warn "Phase 2b guestfish stderr: $(cat "${GF_STDERR}")"
    fi
    rm -f "${GF_STDERR}"

    if (( rewrite_rc != 0 )); then
        log_error "Phase 2b guestfish rewrite failed (exit code ${rewrite_rc})"
        log_error "Output: ${rewrite_output}"
        return 1
    fi

    log_info "Phase 2b: Rewrite completed successfully"
else
    rm -f "${GF_STDERR}"
    log_info "Phase 2b: No Augeas changes needed (all interfaces used nm_create)"
fi

# ---------------------------------------------------------------------------
# Phase 3: Disable cloud-init network management (RHEL 8+)
# ---------------------------------------------------------------------------
# Cloud-init caches network configuration on the root disk and can override
# our changes at boot time — even if networkData is removed from the VM spec.
# Writing this drop-in tells cloud-init to leave networking alone.

if (( ${REWRITE_OS_MAJOR:-0} >= 8 )); then
    CLOUD_DISABLE_FILE="${RHEL_HANDLER_TMPDIR}/99-disable-network-config.cfg"
    echo "network: {config: disabled}" > "${CLOUD_DISABLE_FILE}"

    CLOUD_GUEST_PATH="/etc/cloud/cloud.cfg.d/99-disable-network-config.cfg"
    log_info "Phase 3: Disabling cloud-init network management (${CLOUD_GUEST_PATH})"

    CLOUD_SELINUX_CTX="system_u:object_r:etc_t:s0"
    cloud_cmds=""
    cloud_cmds+="mkdir-p /etc/cloud/cloud.cfg.d\n"
    cloud_cmds+="upload '${CLOUD_DISABLE_FILE}' '${CLOUD_GUEST_PATH}'\n"
    cloud_cmds+="chmod 0644 '${CLOUD_GUEST_PATH}'\n"
    # Stock cloud.cfg.d files are etc_t; unlabeled drop-ins are avoidable noise under enforcing.
    # guestfish API: setxattr xattr val vallen path
    cloud_cmds+="setxattr security.selinux '${CLOUD_SELINUX_CTX}' ${#CLOUD_SELINUX_CTX} '${CLOUD_GUEST_PATH}'\n"

    # Wipe all cloud-init state so it starts fresh and honors the disable file.
    # Without this, cloud-init replays cached network config from /var/lib/cloud/seed/
    # or /var/lib/cloud/instances/ that was saved during a previous boot.
    cloud_cmds+="-rm-rf /var/lib/cloud\n"

    cloud_output=""
    cloud_rc=0
    cloud_output=$(echo -e "${cloud_cmds}" | guestfish -a "${REWRITE_DISK}" -i 2>"${GF_STDERR}") || cloud_rc=$?

    if [[ -s "${GF_STDERR}" ]]; then
        log_warn "Phase 3 guestfish stderr: $(cat "${GF_STDERR}")"
    fi
    rm -f "${GF_STDERR}"

    if (( cloud_rc != 0 )); then
        log_warn "Phase 3 failed (non-fatal, exit code ${cloud_rc}): ${cloud_output}"
    else
        log_info "Phase 3: Cloud-init network disabled successfully"
    fi
fi

# ---------------------------------------------------------------------------
# Summary
# ---------------------------------------------------------------------------

for ((i = 0; i < REWRITE_IFACE_COUNT; i++)); do
    iface_var="REWRITE_IFACE_${i}"
    ip_var="REWRITE_IP_${i}"
    prefix_var="REWRITE_PREFIX_${i}"
    gw_var="REWRITE_GATEWAY_${i}"
    fmt="${IFACE_FORMATS[${i}]}"
    mode="${IFACE_MODES[${i}]}"
    if [[ "${fmt}" == "nm_create" ]]; then
        fmt="nm (created)"
    fi
    if [[ "${mode}" == "dhcp" ]]; then
        log_info "  Updated: ${!iface_var} → dhcp (${fmt})"
    else
        log_info "  Updated: ${!iface_var} → ${!ip_var}/${!prefix_var} gw ${!gw_var} (${fmt})"
    fi
done

if [[ -n "${REWRITE_DNS:-}" ]]; then
    log_info "  DNS: ${REWRITE_DNS}"
fi

log_info "RHEL handler completed — ${REWRITE_IFACE_COUNT} interface(s) rewritten"

# Restore previous EXIT trap
rhel_handler_cleanup
eval "${_RHEL_PREV_TRAP:-trap - EXIT}"

return 0
