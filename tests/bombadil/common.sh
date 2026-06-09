#!/usr/bin/env bash

resolve_bombadil_repo_root() {
  local script_dir
  script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
  cd "$script_dir/../.." && pwd
}

absolute_path() {
  case "$1" in
    /*) printf '%s\n' "$1" ;;
    *) printf '%s/%s\n' "$PWD" "${1#./}" ;;
  esac
}

resolve_bombadil_bin() {
  if [[ -n "${BOMBADIL_BIN:-}" ]]; then
    absolute_path "$BOMBADIL_BIN"
    return
  fi

  local candidate
  while IFS= read -r candidate; do
    case "$candidate" in
      */node_modules/.bin/bombadil) continue ;;
    esac
    printf '%s\n' "$candidate"
    return
  done < <(type -P -a bombadil)

  echo "Could not find a source-built Bombadil binary on PATH." >&2
  echo "Set BOMBADIL_BIN=/absolute/path/to/bombadil if npm scripts find the wrong binary." >&2
  exit 2
}

build_or_resolve_a1s_exe() {
  if [[ -n "${A1S_BOMBADIL_EXE:-}" ]]; then
    local provided
    provided="$(absolute_path "$A1S_BOMBADIL_EXE")"
    if [[ ! -x "$provided" ]]; then
      echo "A1S_BOMBADIL_EXE is not executable: $provided" >&2
      exit 2
    fi
    printf '%s\n' "$provided"
    return
  fi

  local exe
  exe="$PWD/.tmp/bombadil-bin/a1s"
  mkdir -p "$(dirname "$exe")"
  go build -o "$exe" ./cmd/a1s
  printf '%s\n' "$exe"
}
