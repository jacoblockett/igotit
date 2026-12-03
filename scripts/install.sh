#!/bin/sh
set -eu

REPO="${IGOTIT_REPO:-jacoblockett/igotit}"
TAG="${IGOTIT_VERSION:-v1.0.0}"

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  else
    echo 'A SHA-256 tool (sha256sum or shasum) is needed to verify the download.' >&2
    exit 1
  fi
}

# Support running directly from an extracted release archive.
if [ -n "${0:-}" ] && [ -f "$0" ]; then
  script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
  if [ -x "$script_dir/igi" ] && [ -f "$script_dir/checksums.txt" ]; then
    expected=$(awk '$2 == "igi" { print $1 }' "$script_dir/checksums.txt")
    actual=$(sha256_file "$script_dir/igi")
    if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
      echo 'igi checksum mismatch. Re-extract a complete trusted release archive.' >&2
      exit 1
    fi
    exec "$script_dir/igi" setup "$@" --package "$script_dir"
  fi
fi

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  darwin|linux) ;;
  *) echo "Unsupported OS: $os" >&2; exit 1 ;;
esac

arch=$(uname -m)
case "$arch" in
  x86_64|amd64) arch="amd64" ;;
  arm64|aarch64) arch="arm64" ;;
  *) echo "Unsupported architecture: $arch" >&2; exit 1 ;;
esac

archive="igotit_${TAG}_${os}_${arch}.tar.gz"
base_url="https://github.com/${REPO}/releases/download/${TAG}"
tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT

echo "Downloading igotit ${TAG} (${os}/${arch})..."
curl -fsSL "${base_url}/${archive}" -o "${tmpdir}/${archive}"
curl -fsSL "${base_url}/SHA256SUMS" -o "${tmpdir}/SHA256SUMS"

expected=$(awk -v f="$archive" '$2 == f { print $1 }' "${tmpdir}/SHA256SUMS")
actual=$(sha256_file "${tmpdir}/${archive}")
if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
  echo "Checksum mismatch for ${archive}." >&2
  exit 1
fi

mkdir -p "${tmpdir}/pkg"
tar -xzf "${tmpdir}/${archive}" -C "${tmpdir}/pkg"

if [ $# -eq 0 ] && [ -r /dev/tty ]; then
  "${tmpdir}/pkg/igi" setup install --package "${tmpdir}/pkg" </dev/tty
elif [ $# -eq 0 ]; then
  "${tmpdir}/pkg/igi" setup install --package "${tmpdir}/pkg" --yes
else
  "${tmpdir}/pkg/igi" setup "$@" --package "${tmpdir}/pkg"
fi
