#!/usr/bin/env bash
# gRPC mutual TLS between the back (web node) and the Docker API (manager): one CA, a server
# certificate for the manager, a client certificate for the back. Writes
# <inventory>/group_vars/all/grpc-tls.yml, encrypted with ansible-vault. Run once. Prints no
# secret.
# Usage: make-grpc-tls.sh <inventory-dir> <manager-ip>
# <manager-ip> is the address you will enter as the cluster's Go address in Admin > Clusters.
set -euo pipefail
: "${1:?usage: make-grpc-tls.sh <inventory-dir> <manager-ip>}"
# Absolute: the script changes into a temporary directory below.
I=$(cd "$1" && pwd)
IP=${2:?usage: make-grpc-tls.sh <inventory-dir> <manager-ip>}
OUT=$I/group_vars/all/grpc-tls.yml
[ -f "$OUT" ] && { echo "exists, left alone: $OUT"; exit 1; }
[ -f "$I/.vault-pass" ] || { echo "missing $I/.vault-pass: run make-secrets.sh first"; exit 1; }
umask 077
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
cd "$t"

openssl req -x509 -newkey rsa:4096 -nodes -days 3650 -subj /CN=mydocker-grpc-ca \
  -addext basicConstraints=critical,CA:TRUE -addext keyUsage=critical,keyCertSign,cRLSign \
  -keyout ca.key -out ca.crt 2>"$t/err" || { cat "$t/err"; exit 1; }

leaf() { # name cn eku [san]
  openssl req -newkey rsa:4096 -nodes -subj "/CN=$2" -keyout "$1.key" -out "$1.csr" 2>"$t/err" \
    || { cat "$t/err"; exit 1; }
  { echo basicConstraints=CA:FALSE; echo "extendedKeyUsage=$3"; [ -n "${4:-}" ] && echo "subjectAltName=$4"; } >"$1.ext"
  openssl x509 -req -in "$1.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 825 \
    -extfile "$1.ext" -out "$1.crt" 2>"$t/err" || { cat "$t/err"; exit 1; }
}
leaf server mydocker-manager serverAuth "IP:$IP,IP:127.0.0.1,DNS:localhost"
leaf client mydocker-back clientAuth

blk() { printf '%s: |\n' "$1"; sed 's/^/  /' "$2"; }
{
  blk grpc_server_cert server.crt
  blk grpc_server_key server.key
  blk grpc_ca ca.crt
  blk web_back_tls_client_certificate client.crt
  blk web_back_tls_client_key client.key
  blk web_back_tls_ca ca.crt
} >"$OUT"
ansible-vault encrypt --vault-password-file "$I/.vault-pass" "$OUT" >/dev/null
openssl verify -CAfile ca.crt server.crt client.crt
echo "encrypted $OUT; certificates expire in 825 days, the CA in 10 years"
