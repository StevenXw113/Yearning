package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"engine/internal/postgrescheck"
	"engine/internal/sqltext"
	"engine/queryguard"
	"time"
)

func postgresEvidence(ctx context.Context, tx *sql.Tx, t []sqltext.Token, schema string, write bool) (*postgrescheck.Instance, []postgrescheck.Relation, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT jsonb_build_object(
 'version',current_setting('server_version_num')::integer,'product',version(),'role',current_user,
 'system_id',(pg_catalog.pg_control_system()).system_identifier::text,
 'recovery',pg_catalog.pg_is_in_recovery(),'read_only',current_setting('transaction_read_only')='on',
 'superuser',r.rolsuper,'bypass_rls',r.rolbypassrls,
 'work_mem_kb',pg_catalog.pg_size_bytes(current_setting('work_mem'))/1024,
 'temp_file_kb',(SELECT setting::bigint FROM pg_catalog.pg_settings WHERE name='temp_file_limit'),'parallel',current_setting('max_parallel_workers_per_gather')::integer,
 'hash_multiplier',current_setting('hash_mem_multiplier')::numeric,
 'monitoring',pg_catalog.pg_has_role(current_user,'pg_read_all_stats','USAGE'),
 'active',(SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE state='active' AND pid<>pg_backend_pid()),
 'oldest_transaction_ms',(SELECT coalesce(max(extract(epoch FROM (clock_timestamp()-xact_start))*1000),0) FROM pg_catalog.pg_stat_activity WHERE pid<>pg_backend_pid() AND backend_type='client backend'),
 'oldest_snapshot_ms',(SELECT coalesce(max(extract(epoch FROM (clock_timestamp()-xact_start))*1000),0) FROM pg_catalog.pg_stat_activity WHERE backend_xmin IS NOT NULL AND pid<>pg_backend_pid() AND backend_type='client backend'),
 'blocked',(SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE cardinality(pg_catalog.pg_blocking_pids(pid))>0),
 'replication_lag_bytes',CASE WHEN pg_catalog.pg_is_in_recovery() THEN pg_catalog.pg_wal_lsn_diff(pg_catalog.pg_last_wal_receive_lsn(),pg_catalog.pg_last_wal_replay_lsn()) ELSE (SELECT max(pg_catalog.pg_wal_lsn_diff(pg_catalog.pg_current_wal_lsn(),replay_lsn)) FROM pg_catalog.pg_stat_replication) END,
 'archive_failures',(SELECT CASE WHEN last_failed_time>coalesce(last_archived_time,'epoch') THEN failed_count ELSE 0 END FROM pg_catalog.pg_stat_archiver))
 FROM pg_catalog.pg_roles r WHERE rolname=current_user`).Scan(&raw)
	if err != nil {
		return nil, nil, err
	}
	inst := &postgrescheck.Instance{ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if err := json.Unmarshal(raw, inst); err != nil {
		return nil, nil, err
	}
	var settings []byte
	if err := tx.QueryRowContext(ctx, `SELECT jsonb_object_agg(name,setting) FROM pg_catalog.pg_settings WHERE name IN ('work_mem','hash_mem_multiplier','temp_file_limit','max_parallel_workers_per_gather','statement_timeout','lock_timeout','idle_in_transaction_session_timeout','search_path','TimeZone','standard_conforming_strings')`).Scan(&settings); err != nil {
		return nil, nil, err
	}
	sum := sha256.Sum256(settings)
	inst.SettingsHash = hex.EncodeToString(sum[:])
	refs, err := queryguard.PostgresRelationNames(t, schema, write)
	if err != nil {
		return inst, nil, err
	}
	rels := make([]postgrescheck.Relation, 0, len(refs))
	for _, ref := range refs {
		if ref.Declaration {
			var allowed bool
			if err := tx.QueryRowContext(ctx, "SELECT pg_catalog.has_schema_privilege($1,'CREATE')", ref.Schema).Scan(&allowed); err != nil {
				return inst, rels, err
			}
			rels = append(rels, postgrescheck.Relation{Schema: ref.Schema, Name: ref.Name, Declaration: true, SchemaWritable: allowed})
			continue
		}
		var data []byte
		err := tx.QueryRowContext(ctx, `SELECT jsonb_build_object('schema',n.nspname,'name',c.relname,'oid',c.oid::bigint,'kind',c.relkind,
 'bytes',pg_catalog.pg_total_relation_size(c.oid),'estimated_rows',c.reltuples,'readable',pg_catalog.has_table_privilege(c.oid,'SELECT') OR pg_catalog.has_any_column_privilege(c.oid,'SELECT'),
 'writable',pg_catalog.has_table_privilege(c.oid,'INSERT,UPDATE,DELETE,TRUNCATE') OR pg_catalog.pg_has_role(c.relowner,'USAGE'),
 'owner',pg_catalog.pg_has_role(c.relowner,'USAGE'),'rls',c.relrowsecurity,
 'partition',c.relispartition OR c.relkind='p' OR EXISTS(SELECT 1 FROM pg_catalog.pg_inherits inh WHERE inh.inhrelid=c.oid OR inh.inhparent=c.oid),
 'triggers',(SELECT count(*) FROM pg_catalog.pg_trigger tr WHERE tr.tgrelid=c.oid AND NOT tr.tgisinternal),
 'foreign_keys',(SELECT count(*) FROM pg_catalog.pg_constraint co WHERE co.contype='f' AND (co.conrelid=c.oid OR co.confrelid=c.oid)),
 'key_columns',(SELECT coalesce(jsonb_agg(DISTINCT a.attname),'[]') FROM pg_catalog.pg_constraint co JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum=ANY(co.conkey) WHERE co.conrelid=c.oid AND co.contype IN ('p','u','f')),
 'invalid_indexes',(SELECT count(*) FROM pg_catalog.pg_index i WHERE i.indrelid=c.oid AND (NOT i.indisvalid OR NOT i.indisready OR NOT i.indislive)),
 'unvalidated_constraints',(SELECT count(*) FROM pg_catalog.pg_constraint co WHERE co.conrelid=c.oid AND NOT co.convalidated),
 'statistics_age_hours',extract(epoch FROM (clock_timestamp()-greatest(st.last_analyze,st.last_autoanalyze)))/3600,
 'dead_tuples',coalesce(st.n_dead_tup,0),
 'dependencies',(SELECT coalesce(jsonb_agg(jsonb_build_object('oid',co.oid::bigint,'type',co.contype,'validated',co.convalidated,'referenced_oid',co.confrelid::bigint)),'[]') FROM pg_catalog.pg_constraint co WHERE co.conrelid=c.oid OR co.confrelid=c.oid))
 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace LEFT JOIN pg_catalog.pg_stat_all_tables st ON st.relid=c.oid WHERE n.nspname=$1 AND c.relname=$2`, ref.Schema, ref.Name).Scan(&data)
		if err != nil {
			return inst, rels, err
		}
		var rel postgrescheck.Relation
		if err := json.Unmarshal(data, &rel); err != nil {
			return inst, rels, err
		}
		rels = append(rels, rel)
	}
	return inst, rels, nil
}
