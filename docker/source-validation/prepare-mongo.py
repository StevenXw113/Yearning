"""Prepare optional MongoDB credentials without rotating retained passwords."""
import json
from pathlib import Path
import secrets

from prepare import write_private


def prepare(root):
    private = root / 'private'
    private.mkdir(mode=0o700, parents=True, exist_ok=True)
    private.chmod(0o700)
    path = private / 'mongo-credentials.json'
    if path.exists():
        config = json.loads(path.read_text())
    else:
        config = {'username': 'yearning_test', 'database': 'yearning_dev',
                  'password': secrets.token_hex(32), 'root_password': secrets.token_hex(32)}
        write_private(path, json.dumps(config, indent=2) + '\n')
    write_private(private / 'mongo-root', config['root_password'] + '\n', mode=0o644)
    write_private(private / 'mongo-app', config['password'] + '\n', mode=0o644)
    # Bind-mounted files are readable inside the container; their host parent remains 0700.
    database, username = json.dumps(config['database']), json.dumps(config['username'])
    write_private(private / 'mongo-init.js', f'''
const target = db.getSiblingDB({database});
const password = require('fs').readFileSync('/run/secrets/mongo-app', 'utf8').trim();
target.createUser({{user: {username}, pwd: password, roles: [
  {{role: 'readWrite', db: {database}}}, {{role: 'dbAdmin', db: {database}}}
]}});
target.connection_checks.updateOne({{_id: 'remote-development'}},
  {{$setOnInsert: {{purpose: 'Yearning remote MongoDB connection check'}}}}, {{upsert: true}});
''', mode=0o644)
    write_private(private / 'mongo-health.js', f'''
const target = db.getSiblingDB({database});
const password = require('fs').readFileSync('/run/secrets/mongo-app', 'utf8').trim();
if (!target.auth({{user: {username}, pwd: password}})) quit(1);
if (target.runCommand({{ping: 1}}).ok !== 1) quit(1);
if (!target.connection_checks.findOne({{_id: 'remote-development'}})) quit(1);
''', mode=0o644)


if __name__ == '__main__':
    prepare(Path(__file__).resolve().parent)
    print('MongoDB private configuration prepared; credentials were not printed.')
