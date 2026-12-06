#!/bin/sh
set -eu
mkdir -p "$PGDATA"
chown postgres:postgres "$PGDATA"
chmod 700 "$PGDATA"
if [ ! -s "$PGDATA/PG_VERSION" ]; then
  export PGPASSWORD="$(cat /run/secrets/replication)"
  gosu postgres pg_basebackup -h primary -U yearning_repl -D "$PGDATA" -X stream -R
  unset PGPASSWORD
  printf 'primary:5432:*:yearning_repl:%s\n' "$(cat /run/secrets/replication)" > /var/lib/postgresql/.pgpass
  chown postgres:postgres /var/lib/postgresql/.pgpass
  chmod 600 /var/lib/postgresql/.pgpass
fi
exec gosu postgres postgres -D "$PGDATA" -c shared_buffers=64MB -c max_connections=40 -c hot_standby=on -c max_standby_streaming_delay=5s -c log_min_error_statement=panic
