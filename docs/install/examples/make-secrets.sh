#!/usr/bin/env bash
# Generate the web node secrets into <inventory>/group_vars/all/vault.yml, encrypted with
# ansible-vault. Run once. Prints no secret. Needs OpenSSL 3 or later (not LibreSSL).
# Usage: make-secrets.sh <inventory-dir>
# Read it later: ansible-vault view --vault-password-file <inventory>/.vault-pass <file>
set -euo pipefail
: "${1:?usage: make-secrets.sh <inventory-dir>}"
I=$(cd "$1" && pwd)
OUT=$I/group_vars/all/vault.yml
[ -f "$OUT" ] && { echo "exists, left alone: $OUT"; exit 1; }
case $(openssl version) in
  LibreSSL*) echo "needs OpenSSL 3 or later, found: $(openssl version)"; exit 1 ;;
esac
umask 077
[ -f "$I/.vault-pass" ] || openssl rand -base64 32 >"$I/.vault-pass"

t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
openssl genrsa -traditional -out "$t/priv.pem" 4096 2>"$t/err" || { cat "$t/err"; exit 1; }
openssl rsa -traditional -pubout -in "$t/priv.pem" -out "$t/pub.pem" 2>"$t/err" \
  || { cat "$t/err"; exit 1; }
{
  echo "vault_web_pg_password: $(openssl rand -hex 24)"
  echo "vault_web_jwt_secret: $(openssl rand -hex 48)"
  echo "vault_web_back_private_key: |"; sed 's/^/  /' "$t/priv.pem"
  echo "vault_web_back_public_key: |"; sed 's/^/  /' "$t/pub.pem"
  # Your SMTP relay password. Edit it in with: ansible-vault edit <file>
  echo "vault_smtp_password: CHANGE_ME"
} >"$OUT"
ansible-vault encrypt --vault-password-file "$I/.vault-pass" "$OUT" >/dev/null
echo "encrypted $OUT"
