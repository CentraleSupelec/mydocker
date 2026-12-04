#!/usr/bin/env bash
# Prints, one per line as list:name, the accounts in keycloak_users and cas_users that still use
# the shipped password "Mellon". `make preflight` warns about them: on a public address, anyone
# who has read this installer can sign in with them, as a teacher for casteacher and casadmin.
# Reads inventory/group_vars/all.yml: block lists (indented or not), one-line maps
# `- {username: x, password: y}` and one-line lists `cas_users: ["x::y"]`. Full-line comments
# are skipped. A list spread over several lines in flow style is not read.
set -euo pipefail
file=${1:-inventory/group_vars/all.yml}
[ -f "$file" ] || exit 0
awk '
  function unquote(s) { sub(/[[:space:]]+#.*$/, "", s); gsub(/^[[:space:]]+|[[:space:]]+$/, "", s); gsub(/^["\047]|["\047]$/, "", s); return s }
  function flush() { if (sect == "keycloak_users" && user != "" && pw == "Mellon") print "keycloak_users:" user; user = ""; pw = "" }
  # One map written {username: x, password: y}
  function onemap(m,    k, kv, i, t, u, p) {
    k = split(m, kv, ","); u = ""; p = ""
    for (i = 1; i <= k; i++) {
      if (kv[i] ~ /username:/) { t = kv[i]; sub(/.*username:/, "", t); u = unquote(t) }
      if (kv[i] ~ /password:/) { t = kv[i]; sub(/.*password:/, "", t); p = unquote(t) }
    }
    if (u != "" && p == "Mellon") print "keycloak_users:" u
  }
  # Every {...} on a line, for keycloak_users
  function maps(s,    a, b) {
    while ((a = index(s, "{")) > 0) {
      s = substr(s, a + 1); b = index(s, "}"); if (b == 0) return
      onemap(substr(s, 1, b - 1)); s = substr(s, b + 1)
    }
  }
  function casitem(v,    n) {
    v = unquote(v); n = index(v, "::")
    if (n > 0 && substr(v, n + 2) == "Mellon") print "cas_users:" substr(v, 1, n - 1)
  }
  /^[[:space:]]*#/ { next }
  # A top-level key. A "-" at column 0 is a list item, not a key.
  /^[^[:space:]#-][^:]*:/ {
    flush(); sect = $0; sub(/:.*/, "", sect)
    rest = $0; sub(/^[^:]*:/, "", rest)
    if (sect == "keycloak_users" && rest ~ /\{/) maps(rest)
    if (sect == "cas_users" && rest ~ /\[/) {
      sub(/^[^[]*\[/, "", rest); sub(/\].*$/, "", rest)
      k = split(rest, items, ","); for (i = 1; i <= k; i++) casitem(items[i])
    }
    next
  }
  sect == "keycloak_users" && /^[[:space:]]*-([[:space:]]|$)/ { flush() }
  sect == "keycloak_users" && /\{.*\}/ { maps($0); next }
  sect == "keycloak_users" && /(^|[[:space:]-])username:/ { v = $0; sub(/.*username:/, "", v); user = unquote(v) }
  sect == "keycloak_users" && /(^|[[:space:]-])password:/ { v = $0; sub(/.*password:/, "", v); pw = unquote(v) }
  sect == "cas_users" && /^[[:space:]]*-[[:space:]]/ { v = $0; sub(/^[[:space:]]*-[[:space:]]*/, "", v); casitem(v) }
  END { flush() }
' "$file" | sort -u
