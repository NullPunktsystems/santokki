#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Helper wrapper for Santokki's headless GPU .stk screenshot, crop, and 60 FPS video harness.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# On NixOS, ensure Mesa EGL vendor discovery works inside the devShell.
if [[ -z "${__EGL_VENDOR_LIBRARY_DIRS:-}" && -d /run/opengl-driver/share/glvnd/egl_vendor.d ]]; then
  export __EGL_VENDOR_LIBRARY_DIRS=/run/opengl-driver/share/glvnd/egl_vendor.d
fi
if [[ -z "${LIBGL_DRIVERS_PATH:-}" && -d /run/opengl-driver/lib/dri ]]; then
  export LIBGL_DRIVERS_PATH=/run/opengl-driver/lib/dri
fi

exec nix develop --command go run ./cmd/stk-snap "$@"
