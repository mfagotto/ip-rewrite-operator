#!/usr/bin/env bash
#
# Parse IPREWRITE_* environment variables into indexed REWRITE_* exports.
#
# Annotation → env contract (set by mutating webhook):
#   IPREWRITE_<ID>_IP         - "IP/PREFIX;GATEWAY" (required for mode=static)
#   IPREWRITE_<ID>_MODE       - dhcp|static (optional; default static when _IP present)
#   IPREWRITE_<ID>_MAC        - aa:bb:cc:dd:ee:ff (optional; preferred over guest name)
#   IPREWRITE_<ID>_INTERFACE  - KubeVirt interface name e.g. net1 (logging only)
#   IPREWRITE_DNS             - comma-separated DNS servers (optional, global)
#
# Discover rewrite IDs from any of: *_IP, *_MODE (not DNS).
# Gate: if no IDs with a static IP or mode=dhcp, REWRITE_IFACE_COUNT=0 (caller exits 0).
#
# Exports (per index N = 0..REWRITE_IFACE_COUNT-1):
#   REWRITE_IFACE_N, REWRITE_MODE_N, REWRITE_MAC_N, REWRITE_KV_INTERFACE_N,
#   REWRITE_IP_N, REWRITE_PREFIX_N, REWRITE_GATEWAY_N, REWRITE_DNS, REWRITE_IFACE_COUNT
#
# Intended to be sourced. Requires log_info / log_error (or uses echo fallbacks).
# parse_iprewrite_env returns 0 on success (including empty), 1 on malformed input.

# trim: strip leading/trailing whitespace from a value
trim() {
    local v="$1"
    v="${v#"${v%%[![:space:]]*}"}"
    v="${v%"${v##*[![:space:]]}"}"
    printf '%s' "$v"
}

# normalize_mac: lowercase only (preserve separators)
normalize_mac() {
    printf '%s' "$1" | tr '[:upper:]' '[:lower:]'
}

# parse_static_ip_value VARNAME VALUE → sets _PARSE_IP, _PARSE_PREFIX, _PARSE_GATEWAY
# Returns 0 on success, 1 on malformed (logs via log_error).
parse_static_ip_value() {
    local varname="$1"
    local value="$2"
    local addr_part gateway ip prefix

    if [[ "${value}" != *";"* ]]; then
        log_error "Malformed value for ${varname}: missing ';' separator (expected 'IP/PREFIX;GATEWAY', got '${value}')"
        return 1
    fi

    addr_part=$(trim "${value%;*}")
    gateway=$(trim "${value#*;}")

    if [[ "${addr_part}" != *"/"* ]]; then
        log_error "Malformed value for ${varname}: missing '/' in address (expected 'IP/PREFIX', got '${addr_part}')"
        return 1
    fi

    ip=$(trim "${addr_part%/*}")
    prefix=$(trim "${addr_part#*/}")

    if [[ -z "${ip}" || -z "${prefix}" || -z "${gateway}" ]]; then
        log_error "Malformed value for ${varname}: empty IP, prefix, or gateway (ip='${ip}', prefix='${prefix}', gateway='${gateway}')"
        return 1
    fi

    if ! [[ "${prefix}" =~ ^[0-9]+$ ]] || (( 10#${prefix} < 0 || 10#${prefix} > 32 )); then
        log_error "Malformed value for ${varname}: prefix must be an integer 0-32 (got '${prefix}')"
        return 1
    fi

    _PARSE_IP="${ip}"
    _PARSE_PREFIX="${prefix}"
    _PARSE_GATEWAY="${gateway}"
    return 0
}

# parse_iprewrite_env — main entry. Populates REWRITE_* from IPREWRITE_*.
parse_iprewrite_env() {
    local -A seen_ids=()
    local line varname value id suffix
    local -a ids=()
    local id_upper id_lower mode mac kv_iface
    local ip_var mode_var mac_var iface_var ip_raw mode_raw
    local idx=0

    # Discover IDs from *_IP and *_MODE (exclude DNS — it has neither suffix)
    while IFS= read -r line; do
        [[ -z "${line}" ]] && continue
        varname="${line%%=*}"
        if [[ "${varname}" =~ ^IPREWRITE_(.+)_(IP|MODE)$ ]]; then
            id="${BASH_REMATCH[1]}"
            if [[ -z "${seen_ids[${id}]+isset}" ]]; then
                seen_ids["${id}"]=1
                ids+=("${id}")
            fi
        fi
    done < <(env | grep -E '^IPREWRITE_.+_(IP|MODE)=' | sort || true)

    # Sort IDs for stable indexing
    if (( ${#ids[@]} > 0 )); then
        mapfile -t ids < <(printf '%s\n' "${ids[@]}" | sort)
    fi

    REWRITE_IFACE_COUNT=0

    for id_upper in "${ids[@]}"; do
        [[ -z "${id_upper}" ]] && continue

        ip_var="IPREWRITE_${id_upper}_IP"
        mode_var="IPREWRITE_${id_upper}_MODE"
        mac_var="IPREWRITE_${id_upper}_MAC"
        iface_var="IPREWRITE_${id_upper}_INTERFACE"

        ip_raw="${!ip_var:-}"
        mode_raw=$(trim "${!mode_var:-}")
        mac=$(trim "${!mac_var:-}")
        kv_iface=$(trim "${!iface_var:-}")

        # Default mode: static when _IP present; honor explicit MODE otherwise
        if [[ -n "${mode_raw}" ]]; then
            mode=$(printf '%s' "${mode_raw}" | tr '[:upper:]' '[:lower:]')
        elif [[ -n "${ip_raw}" ]]; then
            mode="static"
        else
            # MODE empty and no IP — should not normally appear; skip
            continue
        fi

        if [[ "${mode}" != "static" && "${mode}" != "dhcp" ]]; then
            log_error "Invalid ${mode_var}='${!mode_var:-}': must be 'dhcp' or 'static'"
            return 1
        fi

        # Gate filter: only keep IDs with static IP or mode=dhcp
        if [[ "${mode}" == "static" && -z "${ip_raw}" ]]; then
            log_error "Mode static for ${id_upper} requires ${ip_var}"
            return 1
        fi
        if [[ "${mode}" != "dhcp" && -z "${ip_raw}" ]]; then
            continue
        fi

        id_lower=$(printf '%s' "${id_upper}" | tr '[:upper:]' '[:lower:]')

        export "REWRITE_IFACE_${idx}=${id_lower}"
        export "REWRITE_MODE_${idx}=${mode}"

        if [[ -n "${mac}" ]]; then
            export "REWRITE_MAC_${idx}=$(normalize_mac "${mac}")"
        else
            export "REWRITE_MAC_${idx}="
        fi

        if [[ -n "${kv_iface}" ]]; then
            export "REWRITE_KV_INTERFACE_${idx}=${kv_iface}"
        else
            export "REWRITE_KV_INTERFACE_${idx}="
        fi

        if [[ "${mode}" == "static" ]]; then
            if ! parse_static_ip_value "${ip_var}" "$(trim "${ip_raw}")"; then
                return 1
            fi
            export "REWRITE_IP_${idx}=${_PARSE_IP}"
            export "REWRITE_PREFIX_${idx}=${_PARSE_PREFIX}"
            export "REWRITE_GATEWAY_${idx}=${_PARSE_GATEWAY}"
            log_info "Parsed interface ${id_lower}: mode=static ip=${_PARSE_IP} prefix=${_PARSE_PREFIX} gateway=${_PARSE_GATEWAY}${mac:+ mac=$(normalize_mac "${mac}")}${kv_iface:+ kv_iface=${kv_iface}}"
        else
            # dhcp: IP/PREFIX/GATEWAY optional — leave empty; do not require *_IP
            export "REWRITE_IP_${idx}="
            export "REWRITE_PREFIX_${idx}="
            export "REWRITE_GATEWAY_${idx}="
            log_info "Parsed interface ${id_lower}: mode=dhcp${mac:+ mac=$(normalize_mac "${mac}")}${kv_iface:+ kv_iface=${kv_iface}}"
        fi

        idx=$((idx + 1))
    done

    export REWRITE_IFACE_COUNT="${idx}"

    if [[ -n "${IPREWRITE_DNS:-}" ]]; then
        REWRITE_DNS=$(trim "${IPREWRITE_DNS}")
        export REWRITE_DNS
        log_info "Parsed DNS servers: ${REWRITE_DNS}"
    else
        export REWRITE_DNS=""
        log_info "No DNS configuration provided"
    fi

    return 0
}
