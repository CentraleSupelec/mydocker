#!/usr/bin/env bash
# helper script to create an SSH keypair in the assets directory
# usage: ./scripts/generate_ssh_key.sh [keyname]

set -e
assets_dir="$(dirname "$0")/../assets"
mkdir -p "$assets_dir"
keyname=${1:-id_rsa}
keypath="$assets_dir/$keyname"

if [ -f "$keypath" ] || [ -f "$keypath.pub" ]; then
  echo "SSH keypair already exists at $keypath and $keypath.pub"
  exit 0
fi

ssh-keygen -t rsa -b 4096 -f "$keypath" -N "" -C "mydocker auto-generated"
echo "Generated keypair: $keypath and $keypath.pub"
