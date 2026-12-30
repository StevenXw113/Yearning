"""Opt-in, disposable real database failover; never stops registered sources."""
import argparse
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import time

PROJECT = 'yearning-topology-validation'
ROOT = Path(os.environ.get('YEARNING_TOPOLOGY_ROOT', '/home/ubuntu/yearning-topology-validation'))


def command(args, text=None, timeout=120, check=True):
    result = subprocess.run(args, input=text, capture_output=True, text=True, timeout=timeout)
    if check and result.returncode:
        detail = result.stderr[-2000:]
        password_file = ROOT / 'password'
        if password_file.exists():
            detail = detail.replace(password_file.read_text().strip(), '<redacted>')
        raise RuntimeError('command failed: ' + ' '.join(args[:4]) + ': ' + detail)
    return result


def compose(*args, check=True, timeout=180):
    return command(['docker', 'compose', '-p', PROJECT, '-f', str(ROOT / 'compose.json'), *args], check=check, timeout=timeout)


def container(service):
    name = compose('ps', '-aq', service).stdout.strip()
    if not name:
        raise RuntimeError('missing isolated service ' + service)
    item = json.loads(command(['docker', 'inspect', name]).stdout)[0]
    if item['Config']['Labels'].get('com.docker.compose.project') != PROJECT:
        raise RuntimeError('refusing a container outside the isolated project')
    return name


def execute(service, args, text=None, check=True):
    return command(['docker', 'exec', '-i', container(service), *args], text, check=check)


def sql(service, query, pg=False, check=True):
    args = ['psql', '-U', 'postgres', '-d', 'topology', '-At', '-v', 'ON_ERROR_STOP=1'] if pg else ['mysql', '--defaults-extra-file=/run/topology/client.cnf', '-N', '-B']
    return execute(service, args, query + '\n', check=check)


def wait(predicate, seconds=90):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        try:
            if predicate():
                return
        except (RuntimeError, OSError, subprocess.TimeoutExpired):
            pass
        time.sleep(1)
    raise RuntimeError('isolated topology readiness deadline exceeded')


def private(name, value, mode=0o644):
    path = ROOT / name
    if path.exists():
        path.chmod(mode | 0o200)
    path.write_text(value)
    path.chmod(mode)
    return str(path)


def save(name, value):
    private(name, json.dumps(value, indent=2) + '\n', 0o600)


def mysql_source(port, password, kind='mysql'):
    return {'kind': kind, 'ip': '127.0.0.1', 'port': port, 'username': 'root', 'password': password}


def postgres_source(port, password):
    return {'kind': 'postgres', 'username': 'postgres', 'password': password,
            'connection': {'kind': 'postgres', 'postgres': {'address': '127.0.0.1', 'port': port, 'database': 'topology', 'ssl_mode': 'disable'}}}


def mongo_source(password, port=None):
    address = f'mongodb://127.0.0.1:{port}/?directConnection=true' if port else 'mongodb://127.0.0.1:27601,127.0.0.1:27602,127.0.0.1:27603/?replicaSet=topology&serverSelectionTimeoutMS=5000'
    return {'kind': 'mongodb', 'username': 'topology', 'password': password,
            'connection': {'kind': 'mongodb', 'mongodb': {'address': address, 'auth_db': 'admin'}}}


def mongo(service, script, check=True):
    prefix = "const p=require('fs').readFileSync('/run/topology/password','utf8').trim();db.getSiblingDB('admin').auth('topology',p);"
    return execute(service, ['mongosh', '--quiet', '--host', '127.0.0.1', '--port', str(27600 + int(service[-1]))], prefix + script + '\n', check=check)


def setup(kind):
    ROOT.mkdir(mode=0o700, parents=True, exist_ok=True)
    ROOT.chmod(0o700)
    existing = command(['docker', 'ps', '-aq', '--filter', f'label=com.docker.compose.project={PROJECT}']).stdout.strip()
    if existing:
        raise RuntimeError('previous isolated topology still exists; inspect and clean it first')
    password = secrets.token_hex(16)
    private('password', password + '\n')
    private('client.cnf', '[client]\nuser=root\nhost=127.0.0.1\nprotocol=TCP\nport=' + ('9030' if kind == 'doris' else '3306') + '\npassword=' + password + '\n')
    services, volumes = {}, {}
    spec = {'name': PROJECT, 'services': services, 'volumes': volumes}
    state = {'kind': kind, 'password': password, 'old': None, 'new': None}

    def service(name, image, memory, ports=None):
        volume = name + '-data'
        volumes[volume] = {}
        allowed = {'password','client.cnf','pg-init.sql','pg-init.sh','pg-standby.sh','mongo-key','mongo-start.sh','fe.conf','be.conf'}
        mounts = [str(p)+':/run/topology/'+p.name+':ro' for p in ROOT.iterdir() if p.name in allowed]
        item = {'image': image, 'mem_limit': memory, 'restart': 'no', 'volumes': mounts}
        if ports:
            item['ports'] = ports
        services[name] = item
        return item, volume

    if kind == 'mysql':
        for i in (1, 2):
            item, volume = service(f'mysql{i}', 'mysql:8.4', '640m', [f'127.0.0.1:{23305+i}:3306'])
            item['volumes'].append(volume + ':/var/lib/mysql')
            item['environment'] = {'MYSQL_ROOT_PASSWORD_FILE': '/run/topology/password', 'MYSQL_ROOT_HOST': '%', 'MYSQL_DATABASE': 'topology'}
            item['command'] = ['--server-id=' + str(9800+i), '--log-bin=mysql-bin', '--gtid-mode=ON', '--enforce-gtid-consistency=ON', '--log-replica-updates=ON', '--binlog-format=ROW', '--innodb-buffer-pool-size=64M', '--max-connections=30']
        save('compose.json', spec)
        compose('up', '-d')
        for node in ('mysql1', 'mysql2'):
            wait(lambda: sql(node, 'SELECT 1', check=False).stdout.strip() == '1')
        initialized=sql('mysql1','SELECT @@GLOBAL.gtid_executed').stdout.strip()
        sql('mysql2',f"RESET BINARY LOGS AND GTIDS;SET GLOBAL gtid_purged='{initialized}';")
        sql('mysql1', f"CREATE USER 'repl'@'%' IDENTIFIED BY '{password}'; GRANT REPLICATION SLAVE ON *.* TO 'repl'@'%';")
        sql('mysql2', f"CHANGE REPLICATION SOURCE TO SOURCE_HOST='mysql1',SOURCE_USER='repl',SOURCE_PASSWORD='{password}',SOURCE_AUTO_POSITION=1,GET_SOURCE_PUBLIC_KEY=1; START REPLICA; SET GLOBAL super_read_only=ON;")
        state.update(old='mysql1', new='mysql2', source=mysql_source(23306, password), old_source=mysql_source(23306, password), after=mysql_source(23307, password))
    elif kind == 'postgres':
        private('pg-init.sql', f"CREATE ROLE repl WITH REPLICATION LOGIN PASSWORD '{password}';\nCREATE SCHEMA app;\n")
        private('pg-init.sh', '''#!/bin/sh
echo 'host replication repl 0.0.0.0/0 scram-sha-256' >> "$PGDATA/pg_hba.conf"
''')
        private('pg-standby.sh', '''#!/bin/sh
set -eu
mkdir -p "$PGDATA"
chown postgres:postgres "$PGDATA"
if [ ! -s "$PGDATA/PG_VERSION" ]; then
  export PGPASSWORD="$(cat /run/topology/password)"
  gosu postgres pg_basebackup -h pg1 -U repl -D "$PGDATA" -R -X stream
fi
exec /usr/local/bin/docker-entrypoint.sh postgres -c shared_buffers=32MB -c max_connections=20
''')
        for i in (1, 2):
            item, volume = service(f'pg{i}', 'postgres:19', '384m', [f'127.0.0.1:{25430+i}:5432'])
            item['volumes'].append(volume + ':/var/lib/postgresql')
            item['environment'] = {'POSTGRES_PASSWORD_FILE': '/run/topology/password', 'POSTGRES_DB': 'topology', 'PGDATA': '/var/lib/postgresql/19/docker'}
            if i == 1:
                item['volumes'].append(str(ROOT/'pg-init.sql') + ':/docker-entrypoint-initdb.d/topology.sql:ro')
                item['volumes'].append(str(ROOT/'pg-init.sh') + ':/docker-entrypoint-initdb.d/topology.sh:ro')
                item['command'] = ['postgres', '-c', 'shared_buffers=32MB', '-c', 'max_connections=20', '-c', 'wal_level=replica', '-c', 'wal_keep_size=64MB', '-c', 'max_wal_senders=4']
            else:
                item['entrypoint'] = ['sh', '/run/topology/pg-standby.sh']
        save('compose.json', spec)
        compose('up', '-d', 'pg1')
        wait(lambda: sql('pg1', 'SELECT 1', pg=True, check=False).stdout.strip() == '1')
        compose('up', '-d', 'pg2')
        wait(lambda: sql('pg2', 'SELECT pg_is_in_recovery()', pg=True, check=False).stdout.strip() == 't')
        state.update(old='pg1', new='pg2', source=postgres_source(25431, password), old_source=postgres_source(25431, password), after=postgres_source(25432, password))
    elif kind == 'mongodb':
        private('mongo-key', secrets.token_hex(384) + '\n', 0o400)
        private('mongo-start.sh', '''#!/bin/sh
set -eu
cp /run/topology/mongo-key /tmp/topology-key
chown mongodb:mongodb /tmp/topology-key
chmod 400 /tmp/topology-key
exec /usr/local/bin/docker-entrypoint.sh mongod --replSet topology --keyFile /tmp/topology-key --bind_ip 127.0.0.1 --port "$TOPOLOGY_PORT" --wiredTigerCacheSizeGB 0.25
''')
        for i in (1, 2, 3):
            item, volume = service(f'mongo{i}', 'mongo:8.0', '512m')
            item['network_mode'] = 'host'
            item['volumes'].append(volume + ':/data/db')
            item['environment'] = {'TOPOLOGY_PORT': str(27600+i)}
            item['entrypoint'] = ['sh', '/run/topology/mongo-start.sh']
        save('compose.json', spec)
        compose('up', '-d')
        for node in services:
            wait(lambda node=node: execute(node, ['mongosh','--quiet','--host','127.0.0.1','--port',str(27600+int(node[-1])),'--eval','quit(db.runCommand({ping:1}).ok===1?0:1)'], check=False).returncode == 0)
        execute('mongo1', ['mongosh','--quiet','--port','27601'], "rs.initiate({_id:'topology',members:[{_id:0,host:'127.0.0.1:27601',priority:2},{_id:1,host:'127.0.0.1:27602'},{_id:2,host:'127.0.0.1:27603'}]});\n")
        wait(lambda: execute('mongo1',['mongosh','--quiet','--port','27601','--eval','quit(db.hello().isWritablePrimary?0:1)'],check=False).returncode == 0)
        execute('mongo1',['mongosh','--quiet','--port','27601'],f"db.getSiblingDB('admin').createUser({{user:'topology',pwd:'{password}',roles:['root']}},{{w:'majority'}});\n")
        state.update(old='mongo1', source=mongo_source(password), old_source=mongo_source(password, 27601), after=mongo_source(password))
    elif kind == 'doris':
        spec['networks'] = {'topology': {'ipam': {'config': [{'subnet':'172.30.47.0/24'}]}}}
        fe_image = 'apache/doris:fe-2.1.11'
        be_image = 'apache/doris:be-2.1.11'
        # Small heap and executor counts keep the isolated quorum within the test host budget.
        private('fe.conf', '''JAVA_OPTS="-Xms128m -Xmx384m -Xss512k -XX:+UseG1GC -Dlog4j2.formatMsgNoLookups=true"
JAVA_OPTS_FOR_JDK_9="-Xms128m -Xmx384m -Xss512k -XX:+UseG1GC -Dlog4j2.formatMsgNoLookups=true"
JAVA_OPTS_FOR_JDK_17="-Xms128m -Xmx384m -Xss512k -XX:+UseG1GC -Dlog4j2.formatMsgNoLookups=true"
meta_dir=/opt/apache-doris/fe/doris-meta
priority_networks=172.30.47.0/24
sys_log_level=WARN
arrow_flight_sql_port=-1
''')
        private('be.conf', '''storage_root_path=/opt/apache-doris/be/storage
priority_networks=172.30.47.0/24
mem_limit=1280M
pipeline_executor_size=2
brpc_num_threads=2
sys_log_level=WARNING
''')
        for i in (1, 2, 3):
            item, volume = service(f'fe{i}', fe_image, '768m', [f'127.0.0.1:{19300+i}:9030'])
            item['networks'] = {'topology': {'ipv4_address': f'172.30.47.{10+i}'}}
            item['volumes'] += [volume+':/opt/apache-doris/fe/doris-meta', str(ROOT/'fe.conf')+':/opt/apache-doris/fe/conf/fe.conf:ro']
            suffix = '' if i == 1 else ' --helper 172.30.47.11:9010'
            item['entrypoint'] = ['bash','-c','mkdir -p /opt/apache-doris/fe/doris-meta && exec /opt/apache-doris/fe/bin/start_fe.sh --console'+suffix]
            item['ulimits'] = {'nofile': {'soft':65535,'hard':65535}}
            item, volume = service(f'be{i}', be_image, '1792m')
            item['networks'] = {'topology': {'ipv4_address': f'172.30.47.{20+i}'}}
            item['volumes'] += [volume+':/opt/apache-doris/be/storage', str(ROOT/'be.conf')+':/opt/apache-doris/be/conf/be.conf:ro']
            item['entrypoint'] = ['bash','/opt/apache-doris/be/bin/start_be.sh','--console']
            item['environment'] = {'SKIP_CHECK_ULIMIT':'true'}
            item['ulimits'] = {'nofile': {'soft':65535,'hard':65535}}
        save('compose.json', spec)
        # Bootstrap the first FE before switching to its private credentials.
        compose('up','-d','fe1')
        wait(lambda: execute('fe1',['mysql','-h127.0.0.1','-P9030','-uroot','-Nse','SELECT 1'],check=False).stdout.strip() == '1',180)
        execute('fe1',['mysql','-h127.0.0.1','-P9030','-uroot'],f"SET PASSWORD FOR 'root' = PASSWORD('{password}');\n")
        for i in (2,3):
            sql('fe1',f'ALTER SYSTEM ADD FOLLOWER "172.30.47.{10+i}:9010"')
            compose('up','-d',f'fe{i}')
        for i in (1,2,3):
            sql('fe1',f'ALTER SYSTEM ADD BACKEND "172.30.47.{20+i}:9050"')
            compose('up','-d',f'be{i}')
        wait(lambda: len([r for r in rows('fe1','SHOW FRONTENDS') if r.get('Alive') == 'true']) == 3,180)
        wait(lambda: len([r for r in rows('fe1','SHOW BACKENDS') if r.get('Alive') == 'true']) == 3,180)
        sql('fe1','CREATE DATABASE topology')
        # Heartbeats alone do not prove a BE can execute metadata queries.
        sql('fe1',"SELECT TABLE_TYPE,COALESCE(ENGINE,'') FROM information_schema.tables WHERE table_schema='topology'")
        state.update(old='fe1', source=mysql_source(19301,password,'doris'), old_source=mysql_source(19301,password,'doris'))
    else:
        raise RuntimeError('unsupported isolated topology')
    state['database'] = 'app' if kind == 'postgres' else 'topology'
    state['engine_url'] = 'http://127.0.0.1:13328'
    state['control_path'] = str(Path(__file__).resolve())
    save('state.json',state)
    print(json.dumps({'stage':'ready','kind':kind,'services':len(services)}),flush=True)


def rows(node, query):
    result = execute(node,['mysql','--defaults-extra-file=/run/topology/client.cnf','-B'],query+';\n')
    lines = result.stdout.strip().splitlines()
    if not lines:
        return []
    header = lines[0].split('\t')
    return [dict(zip(header,line.split('\t'))) for line in lines[1:]]


def control(action, fixture):
    if not re.fullmatch(r'topology_[0-9]+', fixture):
        raise RuntimeError('invalid scoped fixture')
    state = json.loads((ROOT/'state.json').read_text())
    kind, old, new = state['kind'], state['old'], state['new']
    if action == 'sync':
        if kind == 'mysql':
            wait(lambda: sql(new,f'SELECT COUNT(*) FROM topology.{fixture}').stdout.strip() == '2')
        elif kind == 'postgres':
            wait(lambda: sql(new,f'SELECT COUNT(*) FROM app.{fixture}',pg=True).stdout.strip() == '2')
        elif kind == 'mongodb':
            for node in ('mongo2','mongo3'):
                wait(lambda node=node: 'TOPOLOGY_COUNT=2' in mongo(node,f"db.getMongo().setReadPref('secondary');print('TOPOLOGY_COUNT='+db.getSiblingDB('topology').getCollection('{fixture}').countDocuments({{}}));").stdout)
        elif kind == 'doris':
            def replicated():
                tablets=rows(old,f'SHOW TABLETS FROM topology.{fixture}')
                return len(tablets) >= 3 and all(r.get('State') == 'NORMAL' for r in tablets)
            wait(replicated)
        print(json.dumps({'replication_synced':True}),flush=True)
        return
    if action == 'failover':
        compose('kill','-s','SIGKILL',old)
        if kind == 'mysql':
            sql(new,'STOP REPLICA; RESET REPLICA ALL; SET GLOBAL super_read_only=OFF; SET GLOBAL read_only=OFF;')
            if sql(new,'SELECT @@read_only').stdout.strip() != '0':
                raise RuntimeError('MySQL promotion did not become writable')
        elif kind == 'postgres':
            sql(new,'SELECT pg_promote(true,60)',pg=True)
            if sql(new,'SELECT pg_is_in_recovery()',pg=True).stdout.strip() != 'f':
                raise RuntimeError('PostgreSQL promotion did not finish')
        elif kind == 'mongodb':
            def elected():
                for node in ('mongo2','mongo3'):
                    if 'TOPOLOGY_PRIMARY=true' in mongo(node,"print('TOPOLOGY_PRIMARY='+db.hello().isWritablePrimary);",check=False).stdout:
                        state['new'] = node
                        return True
                return False
            wait(elected)
        elif kind == 'doris':
            def elected():
                for node in ('fe2','fe3'):
                    for row in rows(node,'SHOW FRONTENDS'):
                        if row.get('IsMaster') == 'true' and row.get('Alive') == 'true' and row.get('Host') != '172.30.47.11':
                            state['new'] = 'fe'+str(int(row['Host'].split('.')[-1])-10)
                            return True
                return False
            wait(elected,120)
            state['after'] = mysql_source(19300+int(state['new'][-1]),state['password'],'doris')
        if json.loads(command(['docker','inspect',container(old)]).stdout)[0]['State']['Running']:
            raise RuntimeError('old primary is not fenced')
        save('state.json',state)
        print(json.dumps({'old':old,'new':state['new'],'old_fenced':True,'source':state['after']}),flush=True)
        return
    if action == 'backend_outage' and kind == 'doris':
        compose('kill','-s','SIGKILL','be1')
        wait(lambda: any(r.get('Host') == '172.30.47.21' and r.get('Alive') == 'false' for r in rows(new,'SHOW BACKENDS')))
        print(json.dumps({'backend_fenced':True}),flush=True)
        return
    if action == 'restore':
        if kind == 'mysql':
            # Rejoin the stopped former primary only as a read-only replica.
            config=json.loads((ROOT/'compose.json').read_text())
            config['services'][old]['command'] += ['--super-read-only=ON']
            save('compose.json',config)
            compose('up','-d',old)
            wait(lambda: sql(old,'SELECT 1',check=False).stdout.strip() == '1')
            p=state['password']
            sql(old,f"CHANGE REPLICATION SOURCE TO SOURCE_HOST='{new}',SOURCE_USER='repl',SOURCE_PASSWORD='{p}',SOURCE_AUTO_POSITION=1,GET_SOURCE_PUBLIC_KEY=1;START REPLICA;")
            wait(lambda: sql(old,f'SELECT COUNT(*) FROM topology.{fixture}').stdout.strip() == '3')
            if sql(old,'SELECT @@super_read_only').stdout.strip() != '1':
                raise RuntimeError('former MySQL primary is not fenced read-only')
        elif kind == 'postgres':
            # The old node stays stopped; replace only its disposable, labeled volume.
            name=container(old)
            item=json.loads(command(['docker','inspect',name]).stdout)[0]
            volume=next(m['Name'] for m in item['Mounts'] if m.get('Type') == 'volume')
            info=json.loads(command(['docker','volume','inspect',volume]).stdout)[0]
            if info.get('Labels',{}).get('com.docker.compose.project') != PROJECT:
                raise RuntimeError('refusing a volume outside the isolated project')
            compose('rm','-f',old)
            command(['docker','volume','rm',volume])
            private('pg-rejoin.sh', (ROOT/'pg-standby.sh').read_text().replace('-h pg1','-h pg2'))
            config=json.loads((ROOT/'compose.json').read_text())
            config['services'][old]['entrypoint']=['sh','/run/topology/pg-rejoin.sh']
            config['services'][old]['volumes'].append(str(ROOT/'pg-rejoin.sh')+':/run/topology/pg-rejoin.sh:ro')
            save('compose.json',config)
            compose('up','-d',old)
            wait(lambda: sql(old,'SELECT pg_is_in_recovery()',pg=True,check=False).stdout.strip() == 't')
            wait(lambda: sql(old,f'SELECT COUNT(*) FROM app.{fixture}',pg=True).stdout.strip() == '3')
        elif kind == 'mongodb':
            compose('start',old)
            wait(lambda: 'TOPOLOGY_SECONDARY=true' in mongo(old,"print('TOPOLOGY_SECONDARY='+db.hello().secondary);",check=False).stdout)
            wait(lambda: 'TOPOLOGY_COUNT=3' in mongo(old,f"db.getMongo().setReadPref('secondary');print('TOPOLOGY_COUNT='+db.getSiblingDB('topology').getCollection('{fixture}').countDocuments({{}}));").stdout)
        elif kind == 'doris':
            compose('start',old,'be1')
            wait(lambda: len([r for r in rows(new,'SHOW FRONTENDS') if r.get('Alive') == 'true']) == 3,120)
            wait(lambda: len([r for r in rows(new,'SHOW BACKENDS') if r.get('Alive') == 'true']) == 3,120)
        print(json.dumps({'former_primary_rejoined':True}),flush=True)
        return
    raise RuntimeError('unsupported control action')


def cleanup():
    if (ROOT/'compose.json').exists():
        config=json.loads((ROOT/'compose.json').read_text())
        if config.get('name') != PROJECT:
            raise RuntimeError('invalid isolated project identity')
        compose('down','--volumes','--remove-orphans',timeout=180)
    if command(['docker','ps','-aq','--filter',f'label=com.docker.compose.project={PROJECT}']).stdout.strip():
        raise RuntimeError('isolated containers remain')
    print(json.dumps({'stage':'clean','isolated_containers':0}),flush=True)


def run(args):
    required=[Path(args.engine),Path(args.tests)]
    if not all(p.is_file() for p in required):
        raise RuntimeError('compiled engine and workflow test binary required')
    source_root=Path(args.credentials)
    sys.path.insert(0,str(source_root))
    from prepare import prepare
    metadata=prepare(source_root)['YEARNING_NATIVE_MYSQL_DSN']
    for kind in args.kinds.split(','):
        process=None
        try:
            setup(kind)
            env=dict(os.environ)
            env['YEARNING_TOPOLOGY_TARGET']=str(ROOT/'state.json')
            env['YEARNING_OSC_TEST_DSN']=metadata
            for key in ('ENGINE_AUTH_TOKEN','ENGINE_OSC_DSN','ENGINE_OSC_KEY'):
                env.pop(key,None)
            output=(ROOT/f'{kind}-engine.log').open('w')
            process=subprocess.Popen([str(required[0]),'-addr','127.0.0.1:13328'],env=env,stdout=output,stderr=subprocess.STDOUT)
            import urllib.request
            wait(lambda: urllib.request.urlopen('http://127.0.0.1:13328/healthz',timeout=2).status == 200,20)
            log=ROOT/f'{kind}-test.log'
            with log.open('w') as stream:
                result=subprocess.run([str(required[1]),'-test.run=^TestExecutionTopologyLive$','-test.v','-test.timeout=8m'],env=env,stdout=stream,stderr=subprocess.STDOUT)
            text=log.read_text()
            print(json.dumps({'stage':'test','kind':kind,'exit':result.returncode}),flush=True)
            # Only selected application diagnostics; never print the protected target JSON.
            for line in text.splitlines():
                if any(s in line for s in ('--- PASS','--- FAIL','topology_live_test.go:')):
                    print(line.replace(json.loads((ROOT/'state.json').read_text())['password'],'<redacted>'),flush=True)
            if result.returncode:
                raise RuntimeError('real topology test failed: '+kind)
        finally:
            if process:
                process.terminate()
                try:process.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    process.kill();process.wait()
                output.close()
            cleanup()


if __name__ == '__main__':
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action',choices=['run','control','cleanup'])
    parser.add_argument('operation',nargs='?')
    parser.add_argument('fixture',nargs='?')
    parser.add_argument('--kinds',default='mysql,postgres,mongodb,doris')
    parser.add_argument('--engine')
    parser.add_argument('--tests')
    parser.add_argument('--credentials',default='/home/ubuntu/yearning-source-validation-20261204')
    args=parser.parse_args()
    if args.action == 'control':control(args.operation,args.fixture)
    elif args.action == 'cleanup':cleanup()
    else:run(args)
