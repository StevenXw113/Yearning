"""Create private credentials/config once, without touching existing data."""
import argparse
import json
import os
from pathlib import Path
import secrets
import shlex


def prepare(root):
    private = root / 'private'
    private.mkdir(mode=0o700, parents=True, exist_ok=True)
    private.chmod(0o700)
    credentials = private / 'credentials.json'
    if credentials.exists():
        config = json.loads(credentials.read_text())
    else:
        config = {name: secrets.token_hex(32) for name in ('redis', 'cluster', 'mysql', 'mysql_root')}
        write_private(credentials, json.dumps(config, indent=2) + '\n')
    for name, port in [('redis', 16379)] + [('cluster' + str(i), 17000 + i) for i in range(1, 7)]:
        cluster = name != 'redis'
        password = config['cluster' if cluster else 'redis']
        text = f'''bind 127.0.0.1
protected-mode yes
port {port}
dir /data
appendonly yes
appendfsync everysec
maxmemory {'64mb' if cluster else '256mb'}
maxmemory-policy noeviction
requirepass {password}
'''
        if cluster:
            text += f'''masterauth {password}
cluster-enabled yes
cluster-config-file nodes.conf
cluster-node-timeout 5000
cluster-announce-ip 127.0.0.1
cluster-announce-port {port}
cluster-announce-bus-port {port + 10000}
'''
        # Individual files are bind-mounted into the container. Parent stays 0700.
        write_private(private / (name + '.conf'), text, mode=0o644, replace=True)
    write_private(private / 'mysql-root', config['mysql_root'] + '\n', mode=0o644)
    write_private(private / 'mysql-client.cnf', '[client]\nuser=root\npassword=' + config['mysql_root'] + '\n', mode=0o644)
    write_private(private / 'mysql-init.sql', "CREATE USER 'yearning_test'@'%' IDENTIFIED BY '" + config['mysql'] + "';\nGRANT ALL PRIVILEGES ON *.* TO 'yearning_test'@'%';\n", mode=0o644)
    dsn = 'yearning_test:' + config['mysql'] + '@tcp(127.0.0.1:13306)/native_audit?parseTime=true&multiStatements=true'
    environment = {
        'YEARNING_REDIS_TEST_ADDR': '127.0.0.1:16379',
        'YEARNING_REDIS_TEST_PASSWORD': config['redis'],
        'REDIS_TEST_ADDR': '127.0.0.1:16379',
        'REDIS_TEST_PASS': config['redis'],
        'YEARNING_REDIS_CLUSTER_TEST_ADDR': ','.join(f'127.0.0.1:{17000 + i}' for i in range(1, 7)),
        'YEARNING_REDIS_CLUSTER_TEST_PASSWORD': config['cluster'],
        'YEARNING_NATIVE_MYSQL_DSN': dsn,
        'YEARNING_KEEP_TEST_DATA': '1',
    }
    write_private(private / 'validation.env', ''.join('export ' + key + '=' + shlex.quote(value) + '\n' for key, value in environment.items()))
    return environment


def write_private(path, value, mode=0o600, replace=False):
    # Never rotate passwords underneath a retained database volume.
    if path.exists():
        if path.read_text() != value:
            if not replace:
                raise RuntimeError('existing configuration differs: ' + path.name)
            with path.open('w', newline='\n') as output:
                output.write(value)
        path.chmod(mode)
        return
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, mode)
    with os.fdopen(fd, 'w', newline='\n') as output:
        output.write(value)
    path.chmod(mode)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--directory', type=Path, default=Path(__file__).resolve().parent)
    args = parser.parse_args()
    prepare(args.directory)
    print('Private configuration prepared; credentials were not printed.')
