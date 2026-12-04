#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
test "$(uname -s)" = Linux
docker compose version
python3 prepare.py
mkdir -p evidence bin
docker compose config --quiet

# Fail before starting a fresh stack if any required host port is already in use.
if ! docker compose ps -q | grep -q .; then
  python3 - <<'PY'
import socket
ports = [16379, 13306, *range(17001,17007), *range(27001,27007)]
held = []
try:
    for port in ports:
        sock = socket.socket()
        held.append(sock)
        sock.bind(('127.0.0.1', port))
finally:
    for sock in held:
        sock.close()
PY
fi
docker compose pull
# Resolve release-line tags once, then retain immutable image identities.
if [ ! -e .env ]; then
  python3 - <<'PY'
import os, subprocess
from pathlib import Path
images = [('REDIS_IMAGE','redis:7.4'),('MYSQL_IMAGE','mysql:8.4')]
lines = []
for key, tag in images:
    digest = subprocess.check_output(['docker','image','inspect','--format','{{index .RepoDigests 0}}', tag], text=True).strip()
    if '@sha256:' not in digest:
        raise RuntimeError('image digest unavailable')
    lines.append(key + '=' + digest)
with open('.env', 'x') as output:
    output.write('\n'.join(lines) + '\n')
os.chmod('.env', 0o600)
PY
fi
docker compose up -d --wait --wait-timeout 240
# Recover an interrupted first initialization without rotating retained passwords.
users=$(docker compose exec -T mysql mysql --defaults-extra-file=/run/secrets/mysql-client.cnf -Nse "SELECT COUNT(*) FROM mysql.user WHERE User='yearning_test' AND Host='%'")
if [ "$users" = 0 ]; then
  docker compose exec -T mysql mysql --defaults-extra-file=/run/secrets/mysql-client.cnf < private/mysql-init.sql
fi
docker compose exec -T mysql mysql --defaults-extra-file=/run/secrets/mysql-client.cnf -e "DROP USER IF EXISTS 'root'@'%'"
state=$(docker compose exec -T cluster1 sh -c 'export REDISCLI_AUTH="$(sed -n "s/^requirepass //p" /usr/local/etc/redis/redis.conf)"; redis-cli -p 17001 cluster info')
if printf '%s\n' "$state" | grep -q 'cluster_known_nodes:1'; then
  # No existing topology is reset. A retained cluster is checked below.
  docker compose exec -T cluster1 sh -c 'export REDISCLI_AUTH="$(sed -n "s/^requirepass //p" /usr/local/etc/redis/redis.conf)"; exec redis-cli --cluster create 127.0.0.1:17001 127.0.0.1:17002 127.0.0.1:17003 127.0.0.1:17004 127.0.0.1:17005 127.0.0.1:17006 --cluster-replicas 1 --cluster-yes'
fi
python3 - <<'PY'
import json, subprocess, time
for attempt in range(60):
    ready = True
    for n in range(1, 7):
        script = 'export REDISCLI_AUTH="$(sed -n "s/^requirepass //p" /usr/local/etc/redis/redis.conf)"; '
        script += 'redis-cli -p ' + str(17000+n) + ' --json CLUSTER SLOTS'
        result = subprocess.run(['docker','compose','exec','-T','cluster'+str(n),'sh','-c',script], capture_output=True, text=True, timeout=10)
        try:
            spans = sorted(json.loads(result.stdout), key=lambda span: span[0])
            end = -1
            for span in spans:
                if len(span) != 4 or span[0] != end + 1:
                    raise ValueError('replica or contiguous slots not yet ready')
                end = span[1]
            ready = ready and end == 16383
        except (ValueError, TypeError, IndexError):
            ready = False
        if not ready:
            break
    if ready:
        break
    time.sleep(1)
else:
    raise SystemExit('cluster replicas/topology did not become ready; data retained')
PY
docker compose exec -T cluster1 sh -c 'export REDISCLI_AUTH="$(sed -n "s/^requirepass //p" /usr/local/etc/redis/redis.conf)"; exec redis-cli --cluster check 127.0.0.1:17001' > evidence/cluster-check.txt
docker compose ps --format json > evidence/compose-ps.json
cp .env evidence/images.env
ss -lnt > evidence/listeners.txt
printf '%s\n' 'Deployment ready. Credentials: private/validation.env (0600). Data volumes retained.'
