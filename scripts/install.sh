#!/usr/bin/env sh
# AeroTest Universal Binary Installer (macOS & Linux · amd64 / arm64)
# Supports Global GitHub Releases + China Mirror Speed-Probe Fallback + Mandatory SHA256 Verification
# License: MIT

set -eu

REPO="${AEROTEST_REPO:-EricChan-dev/aerotest}"
VERSION="${AEROTEST_VERSION:-latest}"
INSTALL_DIR="${AEROTEST_INSTALL_DIR:-$HOME/.aerotest/bin}"
PRIMARY_BASE="${AEROTEST_GITHUB_BASE:-https://github.com}"
CN_MIRROR_BASE="${AEROTEST_CN_MIRROR:-https://mirror.ghproxy.com/https://github.com}"

log_info() {
  printf "[AeroTest] %s\n" "$*"
}

log_err() {
  printf "[AeroTest ERROR] %s\n" "$*" >&2
}

need_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    log_err "Required command '$1' was not found in PATH."
    exit 1
  fi
}

detect_os() {
  raw_os="$(uname -s | tr '[:upper:]' '[:lower:]')"
  case "$raw_os" in
    darwin*) echo "darwin" ;;
    linux*)  echo "linux" ;;
    *)
      log_err "Unsupported operating system: $raw_os (use scripts/install.ps1 on Windows)."
      exit 1
      ;;
  esac
}

detect_arch() {
  raw_arch="$(uname -m)"
  case "$raw_arch" in
    x86_64|amd64)   echo "amd64" ;;
    arm64|aarch64)  echo "arm64" ;;
    *)
      log_err "Unsupported CPU architecture: $raw_arch (expected amd64 or arm64)."
      exit 1
      ;;
  esac
}

compute_sha256() {
  target_file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$target_file" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$target_file" | awk '{print $1}'
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$target_file" | awk '{print $NF}'
  else
    log_err "No SHA256 utility found (need sha256sum, shasum, or openssl)."
    exit 1
  fi
}

select_download_base() {
  if [ -n "${AEROTEST_MIRROR:-}" ]; then
    printf "%s" "${AEROTEST_MIRROR%/}"
    return
  fi

  # Probe GitHub connectivity within 3 seconds; fall back to accelerated mirror if unreachable or slow
  if curl -fsSLI --connect-timeout 3 --max-time 4 "${PRIMARY_BASE}/${REPO}" >/dev/null 2>&1; then
    printf "%s" "${PRIMARY_BASE%/}"
  else
    log_info "Direct GitHub probe timed out; falling back to accelerated mirror (${CN_MIRROR_BASE})." >&2
    printf "%s" "${CN_MIRROR_BASE%/}"
  fi
}

download_with_fallback() {
  rel_path="$1"
  dest_file="$2"
  chosen_base="$3"

  if curl -fL --retry 2 --connect-timeout 8 -o "$dest_file" "${chosen_base}/${rel_path}"; then
    return 0
  fi

  if [ "$chosen_base" != "$CN_MIRROR_BASE" ]; then
    log_info "Retrying download via mirror: ${CN_MIRROR_BASE}/${rel_path}"
    if curl -fL --retry 2 --connect-timeout 10 -o "$dest_file" "${CN_MIRROR_BASE}/${rel_path}"; then
      return 0
    fi
  elif [ "$chosen_base" != "$PRIMARY_BASE" ]; then
    log_info "Retrying download via primary GitHub Releases: ${PRIMARY_BASE}/${rel_path}"
    if curl -fL --retry 2 --connect-timeout 10 -o "$dest_file" "${PRIMARY_BASE}/${rel_path}"; then
      return 0
    fi
  fi

  log_err "Failed to download ${rel_path} from both primary and mirror endpoints."
  exit 1
}

main() {
  need_cmd curl
  need_cmd tar
  need_cmd awk

  os="$(detect_os)"
  arch="$(detect_arch)"
  archive_name="aerotest_${os}_${arch}.tar.gz"
  checksums_name="checksums.txt"

  if [ "$VERSION" = "latest" ]; then
    release_prefix="${REPO}/releases/latest/download"
  else
    clean_ver="${VERSION#v}"
    release_prefix="${REPO}/releases/download/v${clean_ver}"
  fi

  base_url="$(select_download_base)"
  tmp_dir="$(mktemp -d 2>/dev/null || mktemp -d -t aerotest_install)"
  trap 'rm -rf "$tmp_dir"' EXIT INT TERM

  log_info "Detected platform: ${os}/${arch} (version: ${VERSION})"
  log_info "Downloading ${archive_name} and ${checksums_name}..."

  download_with_fallback "${release_prefix}/${archive_name}" "${tmp_dir}/${archive_name}" "$base_url"
  download_with_fallback "${release_prefix}/${checksums_name}" "${tmp_dir}/${checksums_name}" "$base_url"

  expected_hash="$(awk -v target="$archive_name" '$2 == target || $2 == ("*" target) {print $1; exit}' "${tmp_dir}/${checksums_name}")"
  if [ -z "$expected_hash" ]; then
    log_err "Could not find SHA256 entry for ${archive_name} in ${checksums_name}."
    exit 1
  fi

  actual_hash="$(compute_sha256 "${tmp_dir}/${archive_name}")"
  if [ "$expected_hash" != "$actual_hash" ]; then
    log_err "SHA256 verification failed for ${archive_name}!"
    log_err "Expected: ${expected_hash}"
    log_err "Actual:   ${actual_hash}"
    exit 1
  fi
  log_info "SHA256 checksum verified: ${actual_hash}"

  mkdir -p "$INSTALL_DIR"
  tar -xzf "${tmp_dir}/${archive_name}" -C "$tmp_dir"

  installed_count=0
  for bin_name in aerotest aerotest-server aerotest-agent; do
    if [ -f "${tmp_dir}/${bin_name}" ]; then
      cp "${tmp_dir}/${bin_name}" "${INSTALL_DIR}/${bin_name}"
      chmod +x "${INSTALL_DIR}/${bin_name}"
      installed_count=$((installed_count + 1))
    fi
  done

  if [ "$installed_count" -eq 0 ]; then
    log_err "Archive did not contain expected AeroTest binary."
    exit 1
  fi

  log_info "Installed AeroTest binary to ${INSTALL_DIR}"
  case ":${PATH}:" in
    *":${INSTALL_DIR}:"*) ;;
    *)
      log_info "Add AeroTest to your PATH:"
      log_info "  export PATH=\"${INSTALL_DIR}:\$PATH\""
      ;;
  esac
  log_info "Run 'aerotest up' to launch AeroTest Studio on http://127.0.0.1:8080"
}

main "$@"
