"""Idempotent isolated PostgreSQL primary/standby; run on the authorized Linux host."""
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess

os.chdir(Path(__file__).resolve().parent)
os.umask(0o077)
private = Path('private')
private.mkdir(exist_ok=True, mode=0o700)
os.chmod(private, 0o700)
for name in ['admin', 'change', 'query', 'replication']:
    path = private / name
    if not path.exists():
        path.write_text(secrets.token_hex(24))
    os.chmod(path, 0o644)  # container service access; parent remains 0700

def compose(*args, **kwargs):
    return subprocess.run(['docker', 'compose', *args], check=True, **kwargs)

compose('config', '--quiet')
if not subprocess.check_output(['docker', 'compose', 'ps', '-q']).strip():
    for port in (15432, 15433):
        with socket.socket() as sock:
            sock.bind(('127.0.0.1', port))
compose('pull')
if not Path('.env').exists():
    image = subprocess.check_output(['docker', 'image', 'inspect', '--format', '{{index .RepoDigests 0}}', 'postgres:19'], text=True).strip()
    if '@sha256:' not in image:
        raise RuntimeError('immutable image identity missing')
    Path('.env').write_text('POSTGRES_IMAGE=' + image + '\n')
compose('up', '-d', '--wait', '--wait-timeout', '240', 'primary')

def sql(text):
    return subprocess.check_output(['docker', 'compose', 'exec', '-T', '-u', 'postgres', 'primary', 'psql', '-X', '-v', 'ON_ERROR_STOP=1', '-d', 'yearning_pg', '-At'], input=text, text=True)

for role, secret, attrs in [('yearning_change', 'change', 'LOGIN'), ('yearning_query', 'query', 'LOGIN'), ('yearning_repl', 'replication', 'LOGIN REPLICATION')]:
    if sql("SELECT count(*) FROM pg_roles WHERE rolname='%s';" % role).strip() == '0':
        sql("CREATE ROLE %s %s PASSWORD '%s';" % (role, attrs, (private / secret).read_text().strip()))
sql("""
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
CREATE SCHEMA IF NOT EXISTS app AUTHORIZATION yearning_change;
GRANT CONNECT ON DATABASE yearning_pg TO yearning_change,yearning_query;
GRANT USAGE ON SCHEMA app TO yearning_query;
ALTER ROLE yearning_change SET temp_file_limit='64MB';
ALTER ROLE yearning_query SET temp_file_limit='64MB';
ALTER ROLE yearning_change SET work_mem='4MB';
ALTER ROLE yearning_query SET work_mem='4MB';
ALTER ROLE yearning_change SET max_parallel_workers_per_gather=0;
ALTER ROLE yearning_query SET max_parallel_workers_per_gather=0;
GRANT pg_monitor TO yearning_change,yearning_query;
GRANT EXECUTE ON FUNCTION pg_catalog.pg_control_system() TO yearning_change,yearning_query;
SET ROLE yearning_change;
CREATE TABLE IF NOT EXISTS app.connection_checks(id integer PRIMARY KEY,note text);
GRANT SELECT ON ALL TABLES IN SCHEMA app TO yearning_query;
ALTER DEFAULT PRIVILEGES IN SCHEMA app GRANT SELECT ON TABLES TO yearning_query;
RESET ROLE;
""")
# Docker's default host rule covers the database, but physical replication needs its own rule.
compose('exec', '-T', '-u', 'postgres', 'primary', 'sh', '-c', "grep -q 'yearning_repl' \"$PGDATA/pg_hba.conf\" || printf '\nhost replication yearning_repl all scram-sha-256\n' >> \"$PGDATA/pg_hba.conf\"")
sql('SELECT pg_reload_conf();')
compose('up', '-d', '--wait', '--wait-timeout', '240', 'standby')
Path('evidence').mkdir(exist_ok=True)
info = {'version': sql('SELECT version();').strip(), 'image': Path('.env').read_text().strip(), 'primary': '127.0.0.1:15432', 'standby': '127.0.0.1:15433'}
Path('evidence/deployment.json').write_text(json.dumps(info, indent=2))
print(json.dumps(info), flush=True)
compose('ps')
