# SPDX-License-Identifier: Unlicense OR MIT
{
  description = "Gio build environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-25.05";
    utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, utils }:
    utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs {
          inherit system;

          # allow unfree Android packages.
          config.allowUnfree = true;
          # accept the Android SDK license.
          config.android_sdk.accept_license = true; 
        };
      in {
        devShells = let
          android-sdk = let
            androidComposition = pkgs.androidenv.composeAndroidPackages {
              platformVersions = [ "latest" ];
              abiVersions = [ "armeabi-v7a" "arm64-v8a" ];
               # Omit the deprecated tools package.
              toolsVersion = null;
              includeNDK = true;
            };
          in androidComposition.androidsdk;
        in {
          default = with pkgs;
            mkShell (rec {
              ANDROID_HOME = "${android-sdk}/libexec/android-sdk";
              packages = [ android-sdk jdk clang ]
                ++ (if stdenv.isLinux then [
                  vulkan-headers
                  libxkbcommon
                  wayland
                  xorg.libX11
                  xorg.libXcursor
                  xorg.libXfixes
                  libGL
                  pkg-config
                ] else
                  [ ]);
              shellHook = ''
                if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
                  git config core.hooksPath .githooks
                fi
                mkdir -p "$PWD/.nix-bin"
                cat > "$PWD/.nix-bin/syubil" <<'SYUBIL_SHIM'
                #!/usr/bin/env bash
                set -euo pipefail
                ROOT="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
                COMMON_DIR="$(git -C "$ROOT" rev-parse --git-common-dir 2>/dev/null || echo "$ROOT/.git")"
                case "$COMMON_DIR" in
                  /*) ;;
                  *) COMMON_DIR="$ROOT/$COMMON_DIR" ;;
                esac
                MAIN_ROOT="$(cd "$COMMON_DIR/.." 2>/dev/null && pwd || echo "$ROOT")"
                if [[ -n "''${NP_SYUBIL_BIN:-}" && -x "$NP_SYUBIL_BIN" ]]; then
                  exec "$NP_SYUBIL_BIN" "$@"
                fi
                for cand in "$ROOT/../syubil" "$MAIN_ROOT/../syubil"; do
                  if [[ -f "$cand/go.mod" && -d "$cand/cmd/syubil" ]]; then
                    SIBLING="$(cd "$cand" && pwd)"
                    SHA="$(env -u GIT_DIR -u GIT_WORK_TREE git -C "$SIBLING" rev-parse --short=12 HEAD 2>/dev/null || echo dev)"
                    CACHE_DIR="''${XDG_CACHE_HOME:-$HOME/.cache}/nullpunkt"
                    BIN="$CACHE_DIR/syubil-$SHA"
                    if [[ ! -x "$BIN" ]]; then
                      mkdir -p "$CACHE_DIR"
                      TMP="$BIN.tmp.$$"
                      (cd "$SIBLING" && CGO_ENABLED=0 go build -trimpath -o "$TMP" ./cmd/syubil)
                      chmod 0755 "$TMP"
                      mv -f "$TMP" "$BIN"
                    fi
                    exec "$BIN" "$@"
                  fi
                done
                echo "FAIL: syubil not found (set NP_SYUBIL_BIN or clone sibling ../syubil)." >&2
                exit 1
                SYUBIL_SHIM
                chmod 0755 "$PWD/.nix-bin/syubil"
                export PATH="$PWD/.nix-bin:$PATH"
              '';
            } // (if stdenv.isLinux then {
              LD_LIBRARY_PATH = "${vulkan-loader}/lib";
            } else
              { }));
        };
      });
}
