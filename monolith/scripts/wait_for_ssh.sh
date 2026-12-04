#!/usr/bin/env bash
set -euo pipefail

# Wait for SSH on target host to become available
# Usage: wait_for_ssh.sh <host> [user] [timeout_seconds]

HOST=${1:-}
USER=${2:-ubuntu}
TIMEOUT=${3:-300}

if [ -z "$HOST" ]; then
  echo "Usage: $0 <host> [user] [timeout_seconds]" >&2
  exit 2
fi

echo "Waiting up to ${TIMEOUT}s for SSH to become available on ${USER}@${HOST}..."
end=$(( $(date +%s) + TIMEOUT ))
while [ $(date +%s) -lt $end ]; do
  if nc -z -w3 "$HOST" 22 >/dev/null 2>&1; then
    # try a quick SSH connection check (no command)
    if ssh -o BatchMode=yes -o ConnectTimeout=5 -o StrictHostKeyChecking=no ${USER}@${HOST} true 2>/dev/null; then
      echo "SSH is available on ${HOST}"
      exit 0
    fi
  fi
  sleep 3
done

echo "Timed out waiting for SSH on ${HOST}" >&2
exit 1
