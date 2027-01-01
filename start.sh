#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

if [ ! -f config.conf ] && [ "${1:-}" != "stop" ]; then
  echo "config.conf tidak ditemukan." >&2
  echo "Silakan salin config.example.conf menjadi config.conf dan isi openai.api_key terlebih dahulu." >&2
  exit 1
fi

build_bin() {
  local tmp_bin="./.zenith.build.$$"
  if ! CGO_ENABLED=0 go build -o "$tmp_bin" ./cmd/zenith; then
    rm -f "$tmp_bin"
    return 1
  fi
  # Atomic replace so an already running background server is never disturbed.
  if ! mv -f "$tmp_bin" ./zenith; then
    rm -f "$tmp_bin"
    return 1
  fi
}

if [ "${1:-}" = "stop" ]; then
  if [ -x ./zenith ]; then
    ./zenith -mode stop -socket data/zenith.sock
  fi
  exit 0
fi

build_bin

while true; do
  set +e
  ./zenith -config config.conf
  rc=$?
  set -e

  printf '\033[?1000l\033[?1002l\033[?1003l\033[?1006l'
  while read -r -t 0.02 -n 1000 _ 2>/dev/null; do :; done

  if [ "$rc" -eq 42 ]; then
    echo "Restarting Zenith (server + panel)..."
    build_bin
    continue
  fi
  if [ "$rc" -eq 0 ]; then
    echo "Panel TUI ditutup. Server background tetap berjalan (log: data/zenith.log)."
    exit 0
  fi

  echo "zenith exit code: $rc"
  while true; do
    printf 'Jalankan lagi? (y/n): '
    if ! IFS= read -r answer; then
      exit 0
    fi
    case "$answer" in
      y|Y|yes)
        break
        ;;
      n|N|no)
        exit 0
        ;;
      *)
        echo "Masukkan y atau n."
        ;;
    esac
  done
done
