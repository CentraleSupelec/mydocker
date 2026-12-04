#!/usr/bin/env bash
set -euo pipefail

echo "--- docker service ls ---"
docker service ls || true

echo "--- docker service ps --no-trunc mydocker_backend ---"
docker service ps --no-trunc mydocker_backend || true

echo "--- docker service ps --no-trunc mydocker_docker-api ---"
docker service ps --no-trunc mydocker_docker-api || true

echo "--- docker ps -a --filter name=mydocker_ ---"
docker ps -a --filter name=mydocker_ || true

echo "--- BACKEND container & logs ---"
CID=$(docker ps -a --filter name=mydocker_backend -q | head -n1 || true); echo "BACKEND:$CID"; if [ -n "$CID" ]; then docker logs --tail 200 "$CID" || true; fi

echo "--- DOCKER-API container & logs ---"
CID=$(docker ps -a --filter name=mydocker_docker-api -q | head -n1 || true); echo "DOCKER-API:$CID"; if [ -n "$CID" ]; then docker logs --tail 200 "$CID" || true; fi

echo "--- MAILHOG container & logs ---"
CID=$(docker ps -a --filter name=mydocker_mailhog -q | head -n1 || true); echo "MAILHOG:$CID"; if [ -n "$CID" ]; then docker logs --tail 200 "$CID" || true; fi

echo "--- POSTGRES container & logs ---"
CID=$(docker ps -a --filter name=mydocker_postgres -q | head -n1 || true); echo "POSTGRES:$CID"; if [ -n "$CID" ]; then docker logs --tail 200 "$CID" || true; fi

echo "--- CADDY container & logs ---"
CID=$(docker ps -a --filter name=mydocker_caddy -q | head -n1 || true); echo "CADDY:$CID"; if [ -n "$CID" ]; then docker logs --tail 200 "$CID" || true; fi

echo "--- backend service inspect (pretty) ---"
docker service inspect mydocker_backend --pretty || true

# Exit with success so Ansible reports ok/changed normally
exit 0
