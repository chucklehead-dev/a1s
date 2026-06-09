#!/usr/bin/env bash
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/common.sh"

repo_root="$(resolve_bombadil_repo_root)"
cd "$repo_root"

exec "$(resolve_bombadil_bin)" terminal test --help
