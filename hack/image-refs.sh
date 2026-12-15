#!/usr/bin/env bash
# Shared Quay image reference helpers for Makefile / catalog-build.
#
# Default: segregated repos for bundle and catalog (roadmap 0.2.1 #4).
# Override BUNDLE_IMG / CATALOG_IMG to use same-repo tags if segregated
# repos are not available yet:
#   BUNDLE_IMG=quay.io/$QUAY_ORG/ip-rewrite-operator:bundle-$VERSION
#   CATALOG_IMG=quay.io/$QUAY_ORG/ip-rewrite-operator:catalog-$VERSION
#
# Usage: source this file, then echo "$IMG" "$INIT_IMG" "$BUNDLE_IMG" "$CATALOG_IMG"

QUAY_ORG="${QUAY_ORG:-mfagotto}"
VERSION="${VERSION:-0.2.1}"
QUAY_BASE="${QUAY_BASE:-quay.io/${QUAY_ORG}}"

IMG="${IMG:-${QUAY_BASE}/ip-rewrite-operator:${VERSION}}"
INIT_IMG="${INIT_IMG:-${QUAY_BASE}/ip-rewrite-operator:init-${VERSION}}"
BUNDLE_IMG="${BUNDLE_IMG:-${QUAY_BASE}/ip-rewrite-operator-bundle:${VERSION}}"
CATALOG_IMG="${CATALOG_IMG:-${QUAY_BASE}/ip-rewrite-operator-catalog:${VERSION}}"
