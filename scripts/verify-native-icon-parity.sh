#!/bin/bash
# Development-only visual comparison. Native packaging does not require Python.
# Usage: bash scripts/verify-native-icon-parity.sh [output-dir] [old-native.iconset]
# Requires macOS Xcode Command Line Tools and Python Pillow. No app is launched.
set -euo pipefail

if [ "$#" -gt 2 ]; then
  echo "Usage: bash scripts/verify-native-icon-parity.sh [output-dir] [old-native.iconset]" >&2
  exit 2
fi

icon_repo_root="$(cd "$(dirname "$0")/.." && pwd -P)"
icon_review_dir="${1:-$icon_repo_root/output/icon-parity}"
mkdir -p "$icon_review_dir"
icon_review_dir="$(cd "$icon_review_dir" && pwd -P)"

# Swift module caches are compiler output. Even when PNG results are retained
# in the ignored output folder, all compilation scratch stays outside checkout
# and cloud storage. This check is macOS-only, so /private/tmp is the local OS
# scratch root rather than a possibly cloud-backed TMPDIR override.
icon_scratch_root="$(cd /private/tmp && pwd -P)"
if [ "$icon_scratch_root" != "/private/tmp" ]; then
  echo "The native icon check requires local /private/tmp scratch." >&2
  exit 1
fi
icon_scratch_dir="$(mktemp -d "$icon_scratch_root/kobashi-icon-check-XXXXXX")"
case "$icon_scratch_dir" in
  "$icon_repo_root"|"$icon_repo_root"/*|*/OneDrive*|*/onedrive*|*/Library/CloudStorage/*)
    echo "Icon compilation scratch must be outside the checkout and cloud storage." >&2
    exit 1 ;;
  "$icon_scratch_root"/kobashi-icon-check-*) ;;
  *) echo "Unexpected native icon scratch directory." >&2; exit 1 ;;
esac
cleanup_icon_scratch() {
  # Remove only this invocation's mktemp directory, and reject a replaced
  # symlink before recursive cleanup.
  case "$icon_scratch_dir" in
    "$icon_scratch_root"/kobashi-icon-check-*)
      if [ -d "$icon_scratch_dir" ] && [ ! -L "$icon_scratch_dir" ] && \
         [ "$(cd "$icon_scratch_dir" && pwd -P)" = "$icon_scratch_dir" ]; then
        rm -rf -- "$icon_scratch_dir"
      fi ;;
  esac
}
trap cleanup_icon_scratch EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

xcrun --toolchain XcodeDefault swift \
  -module-cache-path "$icon_scratch_dir/swift-cache" \
  "$icon_repo_root/macos/icon.swift" \
  "$icon_repo_root/assets/kobashi-icon.png" "$icon_review_dir/native.iconset"

icon_reference_args=("$icon_repo_root/assets/kobashi-icon.png" "$icon_review_dir/native.iconset" "$icon_review_dir")
if [ "$#" -eq 2 ]; then
  icon_reference_args+=(--before "$2")
fi
python3 "$icon_repo_root/cmd/build/testdata/compare_icon.py" "${icon_reference_args[@]}"
