#!/usr/bin/env bash
set -euo pipefail

workspace_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
debug_binary_prefix="${workspace_root}/cmd/server/__debug_bin"

if ! command -v ss >/dev/null 2>&1; then
  echo "Cannot check port 8080: ss is not installed." >&2
  exit 1
fi

mapfile -t listener_pids < <(
  ss -H -ltnp 'sport = :8080' |
    grep -oE 'pid=[0-9]+' |
    cut -d= -f2 |
    sort -u
)

for pid in "${listener_pids[@]}"; do
  executable="$(readlink "/proc/${pid}/exe" 2>/dev/null || true)"
  case "$executable" in
    "${debug_binary_prefix}"*) ;;
    *) continue ;;
  esac

  kill -TERM "$pid" 2>/dev/null || true
  for _ in {1..10}; do
    if ! ss -H -ltnp 'sport = :8080' | grep -q "pid=${pid},"; then
      break
    fi
    sleep 0.1
  done
  if ss -H -ltnp 'sport = :8080' | grep -q "pid=${pid},"; then
    kill -KILL "$pid"
  fi
done
