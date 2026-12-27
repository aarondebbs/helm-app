#!/usr/bin/env bash
# Build HelmIO, the Mac's screen capture and input program. Needs macOS (swiftc).
#   installer/build-helmio.sh <amd64|arm64> <out>
# ScreenCaptureKit is linked weakly because it does not exist before macOS 12.3; HelmIO checks before it uses it.
set -euo pipefail
case $1 in amd64) CPU=x86_64 ;; arm64) CPU=arm64 ;; *) echo "unknown processor $1" >&2; exit 1 ;; esac
swiftc -O -target "$CPU-apple-macos12.0" -Xlinker -weak_framework -Xlinker ScreenCaptureKit \
  -o "$2" "$(cd "$(dirname "$0")" && pwd)/macos/HelmIO.swift"
