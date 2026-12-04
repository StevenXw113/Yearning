"""Capture non-secret deployment evidence and verify fixture isolation."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import time

root = Path(__file__).resolve().parent
os.chdir(root)
evidence = root / 'evidence'
private = json.loads((root / 'private/credentials.json').read_text())


def run(*args, env=None):
    output = subprocess.check_output(args, text=True, timeout=60, env=env)
    for secret in private.values():
        if secret in output:
            raise RuntimeError('unexpected credential in captured command output')
    return output


records = [json.loads(line) for line in run('docker', 'compose', 'ps', '--format', 'json').splitlines() if line]
assert len(records) == 8 and all(r['State'] == 'running' and r['Health'] == 'healthy' for r in records)
listeners = run('ss', '-lnt')
ports = {13306, 16379, *range(17001, 17007), *range(27001, 27007)}
seen = set()
for line in listeners.splitlines()[1:]:
    address = line.split()[3]
    host, _, port = address.rpartition(':')
    if port.isdigit() and int(port) in ports:
        assert host == '127.0.0.1', 'test listener is not loopback: ' + address
        seen.add(int(port))
assert seen == ports
for name in ('credentials.json', 'validation.env'):
    assert (root/'private'/name).stat().st_mode & 0o777 == 0o600
assert (root/'private').stat().st_mode & 0o777 == 0o700

mysql = ['docker','compose','exec','-T','mysql','mysql','--defaults-extra-file=/run/secrets/mysql-client.cnf','-Nse']
mysql_identity = run(*mysql, "SELECT VERSION(); SELECT User,Host,plugin FROM mysql.user WHERE User IN ('root','yearning_test'); SELECT @@binlog_format,@@binlog_row_image;")
assert "root\t%\t" not in mysql_identity
bad = dict(os.environ, MYSQL_PWD='deliberately-wrong-validation-password')
auth = subprocess.run(['docker','compose','exec','-T','-e','MYSQL_PWD='+bad['MYSQL_PWD'],'mysql','mysql','-h','127.0.0.1','-u','yearning_test','-Nse','SELECT 1'], capture_output=True, text=True, timeout=15)
assert auth.returncode != 0 and 'Access denied' in auth.stderr

latest = sorted(evidence.glob('run-*'))[-1]
tests = json.loads((latest/'results.json').read_text())
assert len(tests) == 10 and all(test['ok'] and test['skipped_events'] == 0 for test in tests)
assert 'FAULT_EXIT 0' in (evidence/'cluster-failover.log').read_text()
assert 'RESTART_EXIT 0' in (evidence/'restart-check.log').read_text()

manifest = {str(path.relative_to(root)):hashlib.sha256(path.read_bytes()).hexdigest()
            for path in sorted((root/'bin').iterdir()) if path.is_file()}
checked = 0
for path in evidence.rglob('*'):
    if path.is_file():
        raw = path.read_bytes()
        assert all(secret.encode() not in raw for secret in private.values()), 'credential in evidence: '+path.name
        checked += 1
summary = dict(captured_at_utc=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()),
               containers_healthy=8, loopback_ports=sorted(seen), credential_evidence_files_checked=checked,
               credential_hits=0, mysql_wrong_password_rejected=True, latest_suite=str(latest.relative_to(root)),
               passed_events=sum(test['passed_events'] for test in tests), failed_events=0, skipped_events=0,
               binaries_sha256=manifest)
(evidence/'final-summary.json').write_text(json.dumps(summary,indent=2)+'\n')
(evidence/'compose-ps-final.json').write_text(json.dumps(records,indent=2)+'\n')
(evidence/'listeners-final.txt').write_text(listeners)
(evidence/'mysql-identity.txt').write_text(mysql_identity)
(evidence/'images.env').write_text((root/'.env').read_text())
(evidence/'redis-version.txt').write_text(run('docker','compose','exec','-T','redis','redis-server','--version'))
(evidence/'memory-final.txt').write_text(run('docker','stats','--no-stream','--format','{{.Name}} {{.MemUsage}}'))
print(json.dumps(summary), flush=True)
