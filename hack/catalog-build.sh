#!/usr/bin/env bash
# Build and push an OLM file-based catalog containing the operator bundle.
# Requires: opm (host, for render/validate), QUAY_USER, QUAY_PASS
# Optional: VERSION, QUAY_ORG, BUNDLE_IMG, CATALOG_IMG, OPM_REF, ENGINE
#
# Runtime image: ubi10/ubi-micro + opm and grpc_health_probe *rebuilt* from
# source with current Go (images/catalog/Containerfile). Upstream release
# binaries embed older Go modules and fail the Quay fixable gate.
#
# Default: segregated Quay repos (ip-rewrite-operator-bundle / -catalog).
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-0.2.1}"
export VERSION QUAY_ORG="${QUAY_ORG:-mfagotto}"
# shellcheck source=image-refs.sh
source "${ROOT}/hack/image-refs.sh"
OPM_REF="${OPM_REF:-v1.74.0}"
GRPC_HEALTH_PROBE_REF="${GRPC_HEALTH_PROBE_REF:-v0.4.63}"

if [[ -z "${QUAY_USER:-}" || -z "${QUAY_PASS:-}" ]]; then
  echo "ERROR: set QUAY_USER and QUAY_PASS" >&2
  exit 1
fi
if ! command -v opm >/dev/null 2>&1; then
  echo "ERROR: opm not found in PATH (host tool for render/validate only)" >&2
  exit 1
fi

ENGINE="${ENGINE:-}"
if [[ -z "${ENGINE}" ]]; then
  if command -v podman >/dev/null 2>&1; then
    ENGINE=podman
  else
    ENGINE=docker
  fi
fi

echo "==> Login quay.io"
echo "${QUAY_PASS}" | ${ENGINE} login -u "${QUAY_USER}" --password-stdin quay.io

echo "==> Ensure bundle image ${BUNDLE_IMG}"
if ! ${ENGINE} image exists "${BUNDLE_IMG}" 2>/dev/null; then
  if [[ -f "${ROOT}/bundle.Dockerfile" ]]; then
    echo "Building bundle from bundle.Dockerfile..."
    ${ENGINE} build -t "${BUNDLE_IMG}" -f "${ROOT}/bundle.Dockerfile" "${ROOT}"
    ${ENGINE} push "${BUNDLE_IMG}"
  else
    ${ENGINE} pull "${BUNDLE_IMG}"
  fi
fi

TMP=$(mktemp -d)
trap 'rm -rf "${TMP}"' EXIT
mkdir -p "${TMP}/catalog"

echo "==> opm render ${BUNDLE_IMG}"
opm render "${BUNDLE_IMG}" > "${TMP}/catalog/ip-rewrite-operator.bundle.yaml"
CSV_NAME="$(grep -Eo 'ip-rewrite-operator\.v[0-9.]+' "${TMP}/catalog/ip-rewrite-operator.bundle.yaml" | head -1 || true)"
if [[ -z "${CSV_NAME}" ]]; then
  echo "ERROR: could not detect bundle name from opm render" >&2
  exit 1
fi
echo "    bundle name: ${CSV_NAME}"

cat > "${TMP}/catalog/ip-rewrite-operator.yaml" <<EOF
---
schema: olm.package
name: ip-rewrite-operator
defaultChannel: alpha
---
schema: olm.channel
package: ip-rewrite-operator
name: alpha
entries:
  - name: ${CSV_NAME}
EOF

opm validate "${TMP}/catalog"

echo "==> Build ${CATALOG_IMG} (rebuilt opm ${OPM_REF} + probe ${GRPC_HEALTH_PROBE_REF})"
cp "${ROOT}/images/catalog/Containerfile" "${TMP}/Containerfile"
${ENGINE} build \
  --build-arg "OPM_REF=${OPM_REF}" \
  --build-arg "GRPC_HEALTH_PROBE_REF=${GRPC_HEALTH_PROBE_REF}" \
  -t "${CATALOG_IMG}" \
  -f "${TMP}/Containerfile" \
  "${TMP}"
${ENGINE} push "${CATALOG_IMG}"

NEW_DIGEST="$(skopeo inspect --format '{{.Digest}}' "docker://${CATALOG_IMG}" 2>/dev/null || echo unknown)"
echo "Pushed ${CATALOG_IMG} (${NEW_DIGEST})"
echo "Use as CatalogSource.spec.image"
echo "Quay VA: https://quay.io/repository/${QUAY_ORG}/ip-rewrite-operator-catalog/manifest/${NEW_DIGEST}?tab=vulnerabilities&fixable=true"
