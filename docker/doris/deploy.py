"""Deploy the dedicated development instance without replacing retained secrets."""
import json
import csv
import io
import os
from pathlib import Path
import secrets
import subprocess
import time

ROOT = Path(__file__).resolve().parent
os.chdir(ROOT)
private = ROOT / 'private'
private.mkdir(mode=0o700, exist_ok=True)
private.chmod(0o700)
secret_file = private / 'credentials.json'
if not secret_file.exists():
    credentials = {name: secrets.token_hex(32) for name in ('root', 'admin', 'change', 'query')}
    secret_file.touch(mode=0o600, exist_ok=False)
    secret_file.write_text(json.dumps(credentials))
secret_file.chmod(0o600)
credentials = json.loads(secret_file.read_text())
if set(credentials) != {'root', 'admin', 'change', 'query'} or any(
    len(v) != 64 or any(c not in '0123456789abcdef' for c in v) for v in credentials.values()
):
    raise RuntimeError('Invalid retained credential file')
client_config = private / 'root.cnf'
client_config.write_text('[client]\nhost=127.0.0.1\nport=9030\nuser=root\npassword=' + credentials['root'] + '\n')
client_config.chmod(0o644)  # Container root reads it; the parent directory is private.


def compose(*args, **kwargs):
    return subprocess.run(['docker', 'compose', *args], check=True, **kwargs)


def sql(statement, bootstrap=False, headers=False):
    command = ['docker', 'compose', 'exec', '-T', 'fe', 'mysql']
    command += ['-uroot', '-h127.0.0.1', '-P9030'] if bootstrap else ['--defaults-extra-file=/run/secrets/root.cnf']
    command += ['--connect-timeout=3', '--batch']
    if not headers:
        command.append('--skip-column-names')
    result = subprocess.run(command, input=statement, text=True, capture_output=True, timeout=20)
    if result.returncode:
        raise RuntimeError('Doris SQL operation failed; diagnostics suppressed to protect credentials')
    return result.stdout


compose('config', '--quiet')
compose('up', '-d', 'fe')
for attempt in range(90):
    try:
        sql('SELECT 1;')
        break
    except RuntimeError:
        try:
            sql("SET PASSWORD FOR 'root' = PASSWORD('" + credentials['root'] + "');", bootstrap=True)
            sql('SELECT 1;')
            break
        except RuntimeError:
            time.sleep(2)
else:
    raise RuntimeError('FE did not become ready; inspect compose logs fe')
print('FE authenticated and ready', flush=True)
sql("SET PASSWORD FOR 'admin' = PASSWORD('" + credentials['admin'] + "');")
backends = sql('SHOW BACKENDS;')
if '172.30.46.3' not in backends:
    sql('ALTER SYSTEM ADD BACKEND "172.30.46.3:9050";')
compose('up', '-d', 'be')
for attempt in range(90):
    backends = sql('SHOW BACKENDS;', headers=True)
    rows = csv.DictReader(io.StringIO(backends), delimiter='\t')
    if any(row.get('Host') == '172.30.46.3' and row.get('Alive', '').lower() == 'true' for row in rows):
        break
    time.sleep(2)
else:
    raise RuntimeError('BE heartbeat did not become ready; inspect SHOW BACKENDS and compose logs be')
sql('CREATE DATABASE IF NOT EXISTS yearning_doris_dev;')
for name, grant in (
    ('change', 'SELECT_PRIV,LOAD_PRIV,ALTER_PRIV,CREATE_PRIV,DROP_PRIV'),
    ('query', 'SELECT_PRIV'),
):
    sql("CREATE USER IF NOT EXISTS 'yearning_" + name + "' IDENTIFIED BY '" + credentials[name] + "';\n"
        'GRANT ' + grant + " ON yearning_doris_dev.* TO 'yearning_" + name + "';")
sql('''CREATE TABLE IF NOT EXISTS yearning_doris_dev.connection_checks (
  id BIGINT NOT NULL,
  note VARCHAR(128) NULL
) DUPLICATE KEY(id)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES("replication_num"="1");''')
print('Doris ready: FE=127.0.0.1:19030 database=yearning_doris_dev users=yearning_change/yearning_query', flush=True)
compose('ps')
