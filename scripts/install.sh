#!/bin/sh
set -eu
igi_setup_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if [ ! -x "$igi_setup_dir/igi-setup" ] || [ ! -f "$igi_setup_dir/checksums.txt" ]; then
  echo 'Extract the complete igotit release package, then run its install.sh.' >&2
  exit 1
fi
igi_expected=$(awk '$2 == "igi-setup" { print $1 }' "$igi_setup_dir/checksums.txt")
if command -v sha256sum >/dev/null 2>&1; then
  igi_actual=$(sha256sum "$igi_setup_dir/igi-setup" | cut -d ' ' -f 1)
elif command -v shasum >/dev/null 2>&1; then
  igi_actual=$(shasum -a 256 "$igi_setup_dir/igi-setup" | cut -d ' ' -f 1)
else
  echo 'A SHA-256 tool (sha256sum or shasum) is needed to verify the installer.' >&2
  exit 1
fi
if [ -z "$igi_expected" ] || [ "$igi_expected" != "$igi_actual" ]; then
  echo 'Installer checksum mismatch. Re-extract a complete trusted release package.' >&2
  exit 1
fi
exec "$igi_setup_dir/igi-setup" "$@"
