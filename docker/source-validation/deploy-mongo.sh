#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
python3 prepare-mongo.py
docker compose -f compose.yaml -f compose.mongo.yaml config --quiet
if [ -z "$(docker compose -f compose.yaml -f compose.mongo.yaml ps -aq mongodb)" ]; then
  python3 - <<'PY'
import socket
with socket.socket() as probe:
    probe.bind(('127.0.0.1', 27317))
PY
fi
if ! grep -q '^MONGO_IMAGE=' .env; then
  docker pull mongo:8.0
  python3 - <<'PY'
from pathlib import Path
import subprocess
digest = subprocess.check_output(['docker', 'image', 'inspect', '--format',
                                  '{{index .RepoDigests 0}}', 'mongo:8.0'], text=True).strip()
if not digest.startswith('mongo@sha256:'):
    raise RuntimeError('MongoDB image digest unavailable')
with Path('.env').open('a') as output:
    output.write('\nMONGO_IMAGE=' + digest + '\n')
PY
fi
docker compose -f compose.yaml -f compose.mongo.yaml up -d --no-deps --wait --wait-timeout 360 mongodb
docker compose -f compose.yaml -f compose.mongo.yaml exec -T mongodb mongosh --quiet --file /run/mongo-health.js
printf '%s\n' 'MongoDB ready on remote loopback port 27317; authentication and retained canary read passed.'
