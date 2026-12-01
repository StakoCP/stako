#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
set -euo pipefail

curl -fsSLO https://raw.githubusercontent.com/StakoCP/stako/refs/heads/main/installer/install.sh
if [[ " $* " == *" --version "* ]]; then
  bash install.sh --update "$@"
else
  bash install.sh --update --from-source "$@"
fi
