"""Verify retained canaries across restarts of this dedicated Compose stack."""
import json
import os
from pathlib import Path
import subprocess
import time
import uuid

root = Path(__file__).resolve().parent
os.chdir(root)


def run(*args, input=None):
    result = subprocess.run(args, input=input, text=True, capture_output=True, timeout=90, check=True)
    return result.stdout.strip()


def redis(*args):
    # All arguments below are locally generated fixtures; never supply a password.
    script = 'export REDISCLI_AUTH="$(sed -n "s/^requirepass //p" /usr/local/etc/redis/redis.conf)"; exec redis-cli -p 16379 "$@"'
    return run('docker', 'compose', 'exec', '-T', 'redis', 'sh', '-c', script, 'fixture', *args)


def mysql(sql):
    return run('docker', 'compose', 'exec', '-T', 'mysql', 'mysql', '--defaults-extra-file=/run/secrets/mysql-client.cnf', '-N', input=sql)


fixture = uuid.uuid4().hex
key = 'yearning:restart-test:' + fixture
schema = 'restart_' + fixture
assert redis('SET', key, 'retained-' + fixture) == 'OK'
mysql(f'CREATE DATABASE `{schema}`; CREATE TABLE `{schema}`.probe(id INT PRIMARY KEY, value VARCHAR(100)); INSERT INTO `{schema}`.probe VALUES(1,\'retained-{fixture}\');')
assert redis('SAVE') == 'OK'
run('docker', 'compose', 'restart', 'redis', 'mysql')
for attempt in range(60):
    records = [json.loads(line) for line in run('docker', 'compose', 'ps', '--format', 'json').splitlines() if line]
    expected = {'redis', 'mysql'} | {'cluster' + str(i) for i in range(1, 7)}
    selected = [record for record in records if record['Service'] in expected]
    if {record['Service'] for record in selected} == expected and all(
            record['State'] == 'running' and record['Health'] == 'healthy' for record in selected):
        break
    time.sleep(1)
else:
    raise RuntimeError('stack did not become healthy after restart')
assert redis('GET', key) == 'retained-' + fixture
assert mysql(f'SELECT value FROM `{schema}`.probe WHERE id=1;') == 'retained-' + fixture
secret = json.loads((root / 'private/credentials.json').read_text())
assert all(len(value) == 64 for value in secret.values())
result = dict(redis_key=key, mysql_schema=schema, redis_persisted=True, mysql_persisted=True,
              containers_healthy=8, fixture_retained=True)
evidence = root / 'evidence' / ('restart-' + time.strftime('%Y%m%dT%H%M%SZ', time.gmtime()))
evidence.mkdir(mode=0o700)
(evidence / 'result.json').write_text(json.dumps(result, indent=2) + '\n')
print(json.dumps(result), flush=True)
