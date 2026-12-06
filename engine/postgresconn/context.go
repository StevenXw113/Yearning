package postgresconn

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"engine/api"
	"fmt"
	"time"
)

// ValidateContext also runs on the execution connection. A successful preview
// never authorizes a different role, cluster, product, or resource configuration.
func ValidateContext(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, cfg api.PostgresRules) error {
	if !api.PostgresRuleBlocks(cfg, "PostgresAuditEvidence") {
		return nil
	}
	var cap api.PostgresCapability
	if err := api.DecodePostgresPolicy(cfg.PostgresCapabilityJSON, &cap); err != nil {
		return err
	}
	expires, err := time.Parse(time.RFC3339, cap.ValidUntil)
	if err != nil || !expires.After(time.Now()) || !cap.Cancellation || !cap.TempLimit || !cap.Monitoring {
		return fmt.Errorf("PostgresAuditEvidence：实例能力验收缺失或过期")
	}
	var version int
	var product, system, role string
	var privileged bool
	var temp, work, parallel int
	err = q.QueryRowContext(ctx, `SELECT current_setting('server_version_num')::int,version(),(pg_catalog.pg_control_system()).system_identifier::text,current_user,r.rolsuper OR r.rolbypassrls,(SELECT setting::int FROM pg_catalog.pg_settings WHERE name='temp_file_limit'),pg_catalog.pg_size_bytes(current_setting('work_mem'))/1024,current_setting('max_parallel_workers_per_gather')::int FROM pg_catalog.pg_roles r WHERE rolname=current_user`).Scan(&version, &product, &system, &role, &privileged, &temp, &work, &parallel)
	if err != nil {
		return fmt.Errorf("PostgresAuditEvidence：无法核实执行会话能力")
	}
	var settings []byte
	if err = q.QueryRowContext(ctx, `SELECT jsonb_object_agg(name,setting) FROM pg_catalog.pg_settings WHERE name IN ('work_mem','hash_mem_multiplier','temp_file_limit','max_parallel_workers_per_gather','statement_timeout','lock_timeout','idle_in_transaction_session_timeout','search_path','TimeZone','standard_conforming_strings')`).Scan(&settings); err != nil {
		return fmt.Errorf("PostgresAuditEvidence：无法核实执行会话参数")
	}
	h := sha256.Sum256(settings)
	if privileged || version != cap.Version || product != cap.Product || system != cap.SystemID || role != cap.Role || hex.EncodeToString(h[:]) != cap.SettingsHash || temp < 0 || temp > positive(cfg.PostgresMaxTempFileKB, 65536) || work > positive(cfg.PostgresMaxWorkMemKB, 4096) || parallel > cfg.PostgresMaxParallelWorkers {
		return fmt.Errorf("PostgresAuditEvidence：执行会话与已验收的角色、实例或资源参数不一致")
	}
	return nil
}
