#!/usr/bin/env bash
#
# Unit tests for lib-parse-env.sh (no guestfish required).
#
# Usage: images/init/test/test-parse-env.sh

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LIB="${SCRIPT_DIR}/../scripts/lib-parse-env.sh"

# Minimal log stubs (lib expects these)
log_info()  { :; }
log_error() { echo "ERROR: $*" >&2; }
log_warn()  { :; }

# shellcheck source=../scripts/lib-parse-env.sh
source "${LIB}"

fail() {
    echo "FAIL: $*" >&2
    exit 1
}

pass() {
    echo "PASS: $*"
}

# ---------------------------------------------------------------------------
# Clear IPREWRITE_* / REWRITE_* between cases
# ---------------------------------------------------------------------------
clear_env() {
    local name
    while IFS= read -r name; do
        unset "${name}" 2>/dev/null || true
    done < <(compgen -v IPREWRITE_ || true)
    while IFS= read -r name; do
        unset "${name}" 2>/dev/null || true
    done < <(compgen -v REWRITE_ || true)
}

# ---------------------------------------------------------------------------
# 1. Static eth0 IP parse
# ---------------------------------------------------------------------------
clear_env
export IPREWRITE_ETH0_IP="10.0.2.100/24;10.0.2.1"

if ! parse_iprewrite_env; then
    fail "static eth0: parse_iprewrite_env returned non-zero"
fi

[[ "${REWRITE_IFACE_COUNT}" == "1" ]] || fail "static eth0: expected count=1 got ${REWRITE_IFACE_COUNT}"
[[ "${REWRITE_IFACE_0}" == "eth0" ]] || fail "static eth0: IFACE=${REWRITE_IFACE_0}"
[[ "${REWRITE_MODE_0}" == "static" ]] || fail "static eth0: MODE=${REWRITE_MODE_0}"
[[ "${REWRITE_IP_0}" == "10.0.2.100" ]] || fail "static eth0: IP=${REWRITE_IP_0}"
[[ "${REWRITE_PREFIX_0}" == "24" ]] || fail "static eth0: PREFIX=${REWRITE_PREFIX_0}"
[[ "${REWRITE_GATEWAY_0}" == "10.0.2.1" ]] || fail "static eth0: GATEWAY=${REWRITE_GATEWAY_0}"
[[ -z "${REWRITE_MAC_0:-}" ]] || fail "static eth0: unexpected MAC=${REWRITE_MAC_0}"
[[ -z "${REWRITE_KV_INTERFACE_0:-}" ]] || fail "static eth0: unexpected KV_INTERFACE"
pass "static eth0 IP parse"

# ---------------------------------------------------------------------------
# 2. dhcp-only id with MODE (no *_IP)
# ---------------------------------------------------------------------------
clear_env
export IPREWRITE_NET1_MODE="dhcp"

if ! parse_iprewrite_env; then
    fail "dhcp-only: parse_iprewrite_env returned non-zero"
fi

[[ "${REWRITE_IFACE_COUNT}" == "1" ]] || fail "dhcp-only: expected count=1 got ${REWRITE_IFACE_COUNT}"
[[ "${REWRITE_IFACE_0}" == "net1" ]] || fail "dhcp-only: IFACE=${REWRITE_IFACE_0}"
[[ "${REWRITE_MODE_0}" == "dhcp" ]] || fail "dhcp-only: MODE=${REWRITE_MODE_0}"
[[ -z "${REWRITE_IP_0:-}" ]] || fail "dhcp-only: IP should be empty got '${REWRITE_IP_0}'"
[[ -z "${REWRITE_PREFIX_0:-}" ]] || fail "dhcp-only: PREFIX should be empty"
[[ -z "${REWRITE_GATEWAY_0:-}" ]] || fail "dhcp-only: GATEWAY should be empty"
pass "dhcp-only id with MODE"

# ---------------------------------------------------------------------------
# 3. Companions MAC / INTERFACE exported (with static IP)
# ---------------------------------------------------------------------------
clear_env
export IPREWRITE_ETH0_IP="192.168.1.10/24;192.168.1.1"
export IPREWRITE_ETH0_MAC="AA:BB:CC:DD:EE:FF"
export IPREWRITE_ETH0_INTERFACE="net1"
export IPREWRITE_DNS="8.8.8.8,1.1.1.1"

if ! parse_iprewrite_env; then
    fail "companions: parse_iprewrite_env returned non-zero"
fi

[[ "${REWRITE_IFACE_COUNT}" == "1" ]] || fail "companions: count=${REWRITE_IFACE_COUNT}"
[[ "${REWRITE_MODE_0}" == "static" ]] || fail "companions: MODE=${REWRITE_MODE_0}"
[[ "${REWRITE_MAC_0}" == "aa:bb:cc:dd:ee:ff" ]] || fail "companions: MAC=${REWRITE_MAC_0}"
[[ "${REWRITE_KV_INTERFACE_0}" == "net1" ]] || fail "companions: KV_INTERFACE=${REWRITE_KV_INTERFACE_0}"
[[ "${REWRITE_DNS}" == "8.8.8.8,1.1.1.1" ]] || fail "companions: DNS=${REWRITE_DNS}"
pass "companions MAC/INTERFACE exported"

# ---------------------------------------------------------------------------
# 4. Gate: no IDs → count 0
# ---------------------------------------------------------------------------
clear_env
export IPREWRITE_DNS="8.8.8.8"

if ! parse_iprewrite_env; then
    fail "gate empty: parse_iprewrite_env returned non-zero"
fi
[[ "${REWRITE_IFACE_COUNT}" == "0" ]] || fail "gate empty: expected count=0 got ${REWRITE_IFACE_COUNT}"
pass "gate empty (DNS only) → count 0"

# ---------------------------------------------------------------------------
# 5. Mixed: static + dhcp sorted by ID
# ---------------------------------------------------------------------------
clear_env
export IPREWRITE_ZED_MODE="dhcp"
export IPREWRITE_AAA_IP="10.0.0.5/24;10.0.0.1"
export IPREWRITE_AAA_MAC="11:22:33:44:55:66"

if ! parse_iprewrite_env; then
    fail "mixed: parse_iprewrite_env returned non-zero"
fi

[[ "${REWRITE_IFACE_COUNT}" == "2" ]] || fail "mixed: count=${REWRITE_IFACE_COUNT}"
[[ "${REWRITE_IFACE_0}" == "aaa" ]] || fail "mixed: IFACE_0=${REWRITE_IFACE_0} (expected aaa first)"
[[ "${REWRITE_MODE_0}" == "static" ]] || fail "mixed: MODE_0=${REWRITE_MODE_0}"
[[ "${REWRITE_MAC_0}" == "11:22:33:44:55:66" ]] || fail "mixed: MAC_0=${REWRITE_MAC_0}"
[[ "${REWRITE_IFACE_1}" == "zed" ]] || fail "mixed: IFACE_1=${REWRITE_IFACE_1}"
[[ "${REWRITE_MODE_1}" == "dhcp" ]] || fail "mixed: MODE_1=${REWRITE_MODE_1}"
pass "mixed static+dhcp sorted by ID"

echo ""
echo "All parse-env tests passed."
