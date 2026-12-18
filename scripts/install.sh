#!/usr/bin/env sh
# AeroTest Universal Binary Installer (macOS & Linux · amd64 / arm64)
# Supports Global GitHub Releases + China Mirror Speed-Probe Fallback + Strict SHA256 Supply-Chain Verification
#
# Supply-Chain Trust Boundary:
#   - Binary archives (.tar.gz) may be downloaded from an accelerated mirror when direct GitHub is slow/unreachable.
#   - Verification hashes are ALWAYS anchored to `AEROTEST_EXPECTED_SHA256` (if pinned by caller) or fetched
#     directly from official GitHub (`PRIMARY_BASE`). Mirror fallback for `checksums.txt` is DISABLED by default
#     and only permitted when the operator explicitly opts in with `AEROTEST_ALLOW_MIRROR_CHECKSUM=1`.
# License: MIT

set -eu

REPO="${AEROTEST_REPO:-yingshuaichen/aerotest}"
VERSION="${AEROTEST_VERSION:-latest}"
FALLBACK_VERSION="v1.2.1"
INSTALL_DIR="${AEROTEST_INSTALL_DIR:-$HOME/.aerotest/bin}"
PRIMARY_BASE="${AEROTEST_GITHUB_BASE:-https://github.com}"
CN_MIRROR_BASE="${AEROTEST_CN_MIRROR:-https://gh-proxy.com/https://github.com}"
ALLOW_MIRROR_CHECKSUM="${AEROTEST_ALLOW_MIRROR_CHECKSUM:-0}"
EXPECTED_SHA256_PIN="${AEROTEST_EXPECTED_SHA256:-}"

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

to_lower() {
  printf "%s" "$1" | tr '[:upper:]' '[:lower:]'
}

is_valid_sha256() {
  printf "%s\n" "$1" | grep -Eq '^[0-9a-f]{64}$'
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

  # Probe GitHub connectivity within 3 seconds; fall back to accelerated mirror for archive payload if unreachable
  if curl -fsSLI --connect-timeout 3 --max-time 4 "${PRIMARY_BASE%/}/${REPO}" >/dev/null 2>&1; then
    printf "%s" "${PRIMARY_BASE%/}"
  else
    log_info "Direct GitHub probe timed out; using accelerated mirror for binary archive (${CN_MIRROR_BASE%/})." >&2
    printf "%s" "${CN_MIRROR_BASE%/}"
  fi
}

download_archive_with_fallback() {
  rel_path="$1"
  dest_file="$2"
  chosen_base="$3"

  if curl -fL --retry 3 --retry-delay 2 --connect-timeout 8 -o "$dest_file" "${chosen_base}/${rel_path}"; then
    return 0
  fi

  if [ "$chosen_base" != "${CN_MIRROR_BASE%/}" ]; then
    log_info "Retrying archive download via mirror: ${CN_MIRROR_BASE%/}/${rel_path}"
    if curl -fL --retry 3 --retry-delay 2 --connect-timeout 10 -o "$dest_file" "${CN_MIRROR_BASE%/}/${rel_path}"; then
      return 0
    fi
  elif [ "$chosen_base" != "${PRIMARY_BASE%/}" ]; then
    log_info "Retrying archive download via primary GitHub Releases: ${PRIMARY_BASE%/}/${rel_path}"
    if curl -fL --retry 3 --retry-delay 2 --connect-timeout 10 -o "$dest_file" "${PRIMARY_BASE%/}/${rel_path}"; then
      return 0
    fi
  fi

  log_err "Failed to download ${rel_path} from both primary and mirror endpoints."
  exit 1
}

download_checksums_authoritative() {
  rel_path="$1"
  dest_file="$2"
  primary_clean="${PRIMARY_BASE%/}"
  mirror_clean="${AEROTEST_MIRROR:-$CN_MIRROR_BASE}"
  mirror_clean="${mirror_clean%/}"

  if curl -fL --retry 2 --connect-timeout 8 -o "$dest_file" "${primary_clean}/${rel_path}"; then
    return 0
  fi

  if [ "$ALLOW_MIRROR_CHECKSUM" = "1" ]; then
    log_info "WARNING: Official GitHub checksum endpoint unreachable; fetching checksums.txt from mirror because AEROTEST_ALLOW_MIRROR_CHECKSUM=1 is set."
    if curl -fL --retry 2 --connect-timeout 10 -o "$dest_file" "${mirror_clean}/${rel_path}"; then
      return 0
    fi
  fi

  log_err "Failed to fetch authoritative checksums.txt directly from official GitHub (${primary_clean})."
  log_err "For supply-chain safety, mirror checksums are blocked by default. Either:"
  log_err "  1) Pin an explicit hash via AEROTEST_EXPECTED_SHA256=<64-hex-sha256> (recommended), or"
  log_err "  2) Opt in explicitly via AEROTEST_ALLOW_MIRROR_CHECKSUM=1 if you trust the configured mirror."
  exit 1
}

resolve_latest_tag() {
  # 1. Zero-rate-limit HTTP redirect probe against GitHub releases/latest
  redirect_url="$(curl -fsSLI --connect-timeout 5 --max-time 8 -o /dev/null -w '%{url_effective}' "${PRIMARY_BASE%/}/${REPO}/releases/latest" 2>/dev/null || true)"
  case "$redirect_url" in
    */releases/tag/*)
      tag="${redirect_url##*/releases/tag/}"
      tag="${tag%%\?*}"
      tag="${tag%%#*}"
      if [ -n "$tag" ]; then
        printf "%s" "$tag"
        return 0
      fi
      ;;
  esac

  # 2. Fallback to GitHub REST API
  api_tag="$(curl -fsSL --connect-timeout 6 --max-time 10 "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1 || true)"
  if [ -n "$api_tag" ]; then
    printf "%s" "$api_tag"
    return 0
  fi

  # 3. Fallback to accelerated mirror redirect probe
  mirror_redirect="$(curl -fsSLI --connect-timeout 6 --max-time 10 -o /dev/null -w '%{url_effective}' "${CN_MIRROR_BASE%/}/${REPO}/releases/latest" 2>/dev/null || true)"
  case "$mirror_redirect" in
    */releases/tag/*)
      tag="${mirror_redirect##*/releases/tag/}"
      tag="${tag%%\?*}"
      tag="${tag%%#*}"
      if [ -n "$tag" ]; then
        printf "%s" "$tag"
        return 0
      fi
      ;;
  esac

  # 4. Final safe fallback to known latest stable release
  printf "%s" "$FALLBACK_VERSION"
}

main() {
  need_cmd curl
  need_cmd tar
  need_cmd awk
  need_cmd grep
  need_cmd tr

  os="$(detect_os)"
  arch="$(detect_arch)"
  checksums_name="SHA256SUMS.txt"

  if [ "$VERSION" = "latest" ]; then
    resolved_tag="$(resolve_latest_tag)"
    clean_ver="${resolved_tag#v}"
    VERSION="v${clean_ver}"
  else
    clean_ver="${VERSION#v}"
    VERSION="v${clean_ver}"
  fi
  release_prefix="${REPO}/releases/download/v${clean_ver}"
  archive_name="aerotest-v${clean_ver}-${os}-${arch}.tar.gz"

  if [ -n "$EXPECTED_SHA256_PIN" ]; then
    expected_hash="$(to_lower "$EXPECTED_SHA256_PIN")"
    if ! is_valid_sha256 "$expected_hash"; then
      log_err "Invalid AEROTEST_EXPECTED_SHA256 value (expected 64 lowercase/uppercase hex characters)."
      exit 1
    fi
  else
    expected_hash=""
  fi

  base_url="$(select_download_base)"
  tmp_dir="$(mktemp -d 2>/dev/null || mktemp -d -t aerotest_install)"
  trap 'rm -rf "$tmp_dir"' EXIT INT TERM

  log_info "Detected platform: ${os}/${arch} (version: ${VERSION})"
  log_info "Downloading ${archive_name}..."
  download_archive_with_fallback "${release_prefix}/${archive_name}" "${tmp_dir}/${archive_name}" "$base_url"

  if [ -z "$expected_hash" ]; then
    log_info "Fetching authoritative ${checksums_name}..."
    download_checksums_authoritative "${release_prefix}/${checksums_name}" "${tmp_dir}/${checksums_name}"
    raw_expected="$(awk -v target="$archive_name" '$2 == target || $2 == ("*" target) {print $1; exit}' "${tmp_dir}/${checksums_name}")"
    expected_hash="$(to_lower "$raw_expected")"
    if ! is_valid_sha256 "$expected_hash"; then
      log_err "Invalid or missing 64-char hex SHA256 entry for ${archive_name} in ${checksums_name}."
      exit 1
    fi
  fi

  actual_hash="$(to_lower "$(compute_sha256 "${tmp_dir}/${archive_name}")")"
  if ! is_valid_sha256 "$actual_hash"; then
    log_err "Failed to compute valid 64-char hex SHA256 digest for ${archive_name}."
    exit 1
  fi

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
  installed_unified=0
  for bin_name in aerotest aerotest-server aerotest-agent; do
    found_bin="$(find "${tmp_dir}" -maxdepth 3 -type f -name "${bin_name}" 2>/dev/null | head -n 1 || true)"
    if [ -n "$found_bin" ] && [ -f "$found_bin" ]; then
      # Atomic same-directory temp file + chmod 0755 + mv -f prevents ETXTBSY on running Linux binaries
      staged_bin="${INSTALL_DIR}/.${bin_name}.tmp.$$"
      rm -f "$staged_bin"
      cp "$found_bin" "$staged_bin"
      chmod 0755 "$staged_bin"
      mv -f "$staged_bin" "${INSTALL_DIR}/${bin_name}"
      installed_count=$((installed_count + 1))
      if [ "$bin_name" = "aerotest" ]; then
        installed_unified=1
      fi
    fi
  done
  # Ensure unified 'aerotest' command points to freshly installed 'aerotest-server' when no standalone 'aerotest' binary is in archive
  if [ "$installed_unified" -eq 0 ] && [ -f "${INSTALL_DIR}/aerotest-server" ]; then
    ln -sf "${INSTALL_DIR}/aerotest-server" "${INSTALL_DIR}/aerotest"
  fi

  if [ "$installed_count" -eq 0 ]; then
    log_err "Archive did not contain expected AeroTest binary."
    exit 1
  fi

  log_info "Installed AeroTest binary to ${INSTALL_DIR}"

  linked_path=""
  case ":${PATH}:" in
    *":${INSTALL_DIR}:"*)
      linked_path="${INSTALL_DIR}/aerotest"
      ;;
    *)
      for candidate_dir in /opt/homebrew/bin /usr/local/bin "$HOME/.local/bin"; do
        case ":${PATH}:" in
          *":${candidate_dir}:"*)
            if [ -d "$candidate_dir" ] && [ -w "$candidate_dir" ] && [ -f "${INSTALL_DIR}/aerotest" ]; then
              if ln -sf "${INSTALL_DIR}/aerotest" "${candidate_dir}/aerotest" 2>/dev/null; then
                linked_path="${candidate_dir}/aerotest"
                log_info "Linked ${linked_path} -> ${INSTALL_DIR}/aerotest (ready to use immediately)"
                break
              fi
            fi
            ;;
        esac
      done

      if [ -z "$linked_path" ]; then
        path_line="export PATH=\"${INSTALL_DIR}:\$PATH\""
        updated_profile=""
        for rc_file in "$HOME/.zshrc" "$HOME/.bashrc" "$HOME/.profile"; do
          if [ -f "$rc_file" ] && [ -w "$rc_file" ]; then
            if ! grep -Fq "${INSTALL_DIR}" "$rc_file" 2>/dev/null; then
              printf "\n# AeroTest CLI\n%s\n" "$path_line" >> "$rc_file"
              updated_profile="$rc_file"
            fi
          fi
        done
        if [ -n "$updated_profile" ]; then
          log_info "Added ${INSTALL_DIR} to ${updated_profile}. Run the following to use it in this terminal:"
          log_info "  ${path_line}"
        else
          log_info "Add AeroTest to your PATH:"
          log_info "  ${path_line}"
        fi
      fi
      ;;
  esac
  log_info "Run 'aerotest up' to launch AeroTest Studio on http://127.0.0.1:8080"
}

main "$@"
