"""Run precompiled project tests on the same Linux host as the Compose stack."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

from prepare import prepare


def main():
    root = Path(__file__).resolve().parent
    credentials = root / 'private' / 'credentials.json'
    if not credentials.exists():
        raise RuntimeError('deploy the isolated source stack before testing')
    env = dict(os.environ, **prepare(root))
    env.pop('YEARNING_NATIVE_POSTGRES_DSN', None)
    suites = [
        ('redis-engine', 'engine-server', '^TestRedisLiveIntegration$'),
        ('redis-lua', 'engine-rediscmd', '^TestRedisLuaIntegration$'),
        ('redis-lost-ack', 'engine-rediscmd', '^TestRedisLostAcknowledgementLive$'),
        ('redis-query', 'engine-datasource', '^TestRedisQueryIntegration$'),
        ('cluster-engine', 'engine-server', '^TestRedisClusterLiveIntegration$'),
        ('cluster-metadata', 'engine-sourceconn', '^TestRedisClusterMetadataLive$'),
        ('cluster-query', 'engine-datasource', '^TestRedisClusterQueryLive$'),
        ('mysql-audit', 'engine-server', '^TestNativeAudit$/^mysql$'),
        ('mysql-guard', 'engine-queryguard', '^TestQueryGuardLive$/^mysql$'),
        ('mysql-masking', 'engine-datasource', '^TestQueryMaskingAndGuardLive$/^mysql$'),
    ]
    for _, name, _ in suites:
        if not (root / 'bin' / name).is_file():
            raise RuntimeError('missing Linux test binary: ' + name)
    evidence = root / 'evidence' / ('run-' + time.strftime('%Y%m%dT%H%M%SZ', time.gmtime()))
    evidence.mkdir(mode=0o700, parents=True, exist_ok=False)
    results = []
    private_values = json.loads(credentials.read_text()).values()
    for name, binary, pattern in suites:
        command = [str(root / 'bin' / binary), '-test.run=' + pattern,
                   '-test.v', '-test.count=3', '-test.shuffle=on', '-test.timeout=10m']
        started = time.monotonic()
        output = subprocess.run(command, cwd=root, env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=630)
        log = output.stdout.decode('utf-8', errors='replace')
        for secret in private_values:
            log = log.replace(secret, '<REDACTED>')
        (evidence / (name + '.log')).write_text(log)
        passed = len(re.findall(r'^\s*--- PASS: ', log, re.MULTILINE))
        failed = len(re.findall(r'^\s*--- FAIL: ', log, re.MULTILINE))
        skipped = len(re.findall(r'^\s*--- SKIP: ', log, re.MULTILINE))
        result = dict(suite=name, exit_code=output.returncode, passed_events=passed,
                      failed_events=failed, skipped_events=skipped, seconds=round(time.monotonic()-started, 2))
        result['ok'] = output.returncode == 0 and passed >= 3 and failed == 0 and skipped == 0
        results.append(result)
        print(json.dumps(result), flush=True)
        (evidence / 'results.json').write_text(json.dumps(results, indent=2) + '\n')
    return 0 if all(result['ok'] for result in results) else 1


if __name__ == '__main__':
    sys.exit(main())
