#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
fail=0
report() {
  printf 'trace hit: %s\n' "$1"
  fail=1
}

check_patterns() {
  files=$(git ls-files)
  if [ -z "$files" ]; then
    return 0
  fi
  if printf '%s\n' "$files" | grep -E '(^|/)(\.garble(\.toml)?|garble\.toml|garble\.cfg|\.gogarble)$' >/tmp/scan-traces.out 2>&1; then
    report "garble config file (built-in)"
    sed 's/^/    /' /tmp/scan-traces.out
  fi
  if printf '%s\n' "$files" | xargs grep -nIE 't\.me/(\+|joinchat/)[A-Za-z0-9_-]+' >/tmp/scan-traces.out 2>&1; then
    report "invite link (built-in)"
    sed 's/^/    /' /tmp/scan-traces.out
  fi
  if printf '%s\n' "$files" | xargs grep -nIE '(ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|gho_[A-Za-z0-9]{20,}|AKIA[0-9A-Z]{16})' >/tmp/scan-traces.out 2>&1; then
    report "token (built-in)"
    sed 's/^/    /' /tmp/scan-traces.out
  fi
  if printf '%s\n' "$files" | xargs grep -nIE '[0-9]{8,10}:[A-Za-z0-9_-]{30,}' >/tmp/scan-traces.out 2>&1; then
    report "bot token shape (built-in)"
    sed 's/^/    /' /tmp/scan-traces.out
  fi
  if printf '%s\n' "$files" | xargs grep -nIE '-----BEGIN (RSA |OPENSSH |EC |PGP )?PRIVATE KEY' >/tmp/scan-traces.out 2>&1; then
    report "private key block (built-in)"
    sed 's/^/    /' /tmp/scan-traces.out
  fi
  if printf '%s\n' "$files" | xargs grep -nwIE 'gtgs[12]:[A-Za-z0-9_-]+' >/tmp/scan-traces.out 2>&1; then
    report "gtg session string (built-in)"
    sed 's/^/    /' /tmp/scan-traces.out
  fi
  if printf '%s\n' "$files" | xargs grep -nwIE '[A-Za-z0-9_-]{352,364}' >/tmp/scan-traces.out 2>&1; then
    report "session-string shape (built-in)"
    sed 's/^/    /' /tmp/scan-traces.out
  fi
  for var in GTG_CHAT_ID GTG_OWNER_USER_ID; do
    value=$(eval "printf '%s' \"\${$var:-}\"")
    case "$value" in
      ''|*'<'*|*' '*)
        continue
        ;;
    esac
    if printf '%s\n' "$files" | xargs grep -nF -- "$value" >/tmp/scan-traces.out 2>&1; then
      report "numeric chat/user id from \$$var (built-in)"
      sed 's/^/    /' /tmp/scan-traces.out
    fi
  done
  for var in GTG_PROXY_HOST GTG_PROXY_PORT GTG_PROXY_SECRET GTG_PROXY_TLS_DOMAIN GTG_PROXY_PLAIN_HOST GTG_PROXY_PLAIN_PORT GTG_PROXY_PLAIN_SECRET GTG_PROXY_DD_HOST GTG_PROXY_DD_PORT GTG_PROXY_DD_SECRET; do
    value=$(eval "printf '%s' \"\${$var:-}\"")
    case "$value" in
      ''|*'<'*|*' '*)
        continue
        ;;
    esac
    if printf '%s\n' "$files" | xargs grep -nF -- "$value" >/tmp/scan-traces.out 2>&1; then
      report "proxy value from \$$var (built-in)"
      sed 's/^/    /' /tmp/scan-traces.out
    fi
  done
}
check_denylist() {
  denylist=${GTG_TRACE_DENYLIST:-}
  if [ -z "$denylist" ]; then
    printf 'scan-traces: GTG_TRACE_DENYLIST not set, denylist pass skipped\n'
    return 0
  fi
  if [ ! -r "$denylist" ]; then
    printf 'scan-traces: denylist %s is not readable\n' "$denylist"
    return 1
  fi
  files=$(git ls-files)
  count=0
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      ''|\#*)
        continue
        ;;
    esac
    count=$((count + 1))
    if printf '%s\n' "$files" | xargs grep -nF -- "$line" >/tmp/scan-traces.out 2>&1; then
      report "denylist entry #$count"
      sed 's/^/    /' /tmp/scan-traces.out
    fi
  done < "$denylist"
  printf 'scan-traces: checked %d denylist entries\n' "$count"
}
check_patterns
check_denylist
trap 'rm -f /tmp/scan-traces.out' EXIT
if [ "$fail" -ne 0 ]; then
  printf 'trace scan: FAILED\n'
  exit 1
fi
printf 'trace scan: clean\n'
