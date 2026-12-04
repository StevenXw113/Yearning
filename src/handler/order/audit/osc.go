package audit

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/metrics"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"engine/api"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gorm.io/gorm"
)

// oscRunning 记录正在执行的 gh-ost 进程（key=work_id），供「中止」使用
var oscRunning sync.Map

// Concurrent migrations must not reuse gh-ost's default replication client ID.
var oscReplicaIDs sync.Map

// alterStmt 匹配单条 ALTER TABLE 语句，捕获表名与变更表达式。
// gh-ost 只支持 ALTER，且一次只迁移一张表，因此非单条 ALTER 的 DDL 一律交回引擎。
var alterStmt = regexp.MustCompile("(?is)^\\s*alter\\s+table\\s+`?([\\w$]+)`?\\s+(.+?)\\s*;?\\s*$")

// KillOSC 停止 gh-ost：Unix 发 SIGTERM，Windows 终止进程；结果必须人工核对。
// 返回是否确实存在运行中的 OSC。
func KillOSC(workId string) bool {
	v, ok := oscRunning.Load(workId)
	if !ok {
		return false
	}
	cmd, ok := v.(*exec.Cmd)
	if !ok || cmd.Process == nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return cmd.Process.Kill() == nil
	}
	return cmd.Process.Signal(syscall.SIGTERM) == nil
}

// IsOSCRunning 判断工单的 gh-ost 是否仍在本进程执行（单实例互斥保证本进程
// 即唯一主实例）。执行中超时自愈依赖它豁免长时 OSC——gh-ost 跑几小时是常态。
func IsOSCRunning(workId string) bool {
	_, ok := oscRunning.Load(workId)
	return ok
}

// resolveGhOst 返回 gh-ost 可执行文件路径：优先取配置，其次从 PATH 查找，都没有则返回空
func resolveGhOst() string {
	if p := strings.TrimSpace(model.C.General.GhOstPath); p != "" {
		return p
	}
	if p, err := exec.LookPath("gh-ost"); err == nil {
		return p
	}
	return ""
}

// oscPlan 判断该工单是否满足走 OSC 的条件：
// DDL + 单条 ALTER TABLE + 表行数估算达到阈值 + gh-ost 可用。
// reason 为不满足时的原因，用于日志——静默回退到引擎会让运维以为 OSC 生效了。
func oscPlan(order *model.CoreSqlOrder, source *model.CoreDataSource) (path, table, alter, reason string, ok bool) {
	if order.Type != vars.DDL {
		return "", "", "", "非 DDL 工单", false
	}
	if model.C.General.OscMinRows <= 0 {
		return "", "", "", "OSC 未启用(OscMinRows<=0)", false
	}
	m := alterStmt.FindStringSubmatch(order.SQL)
	if m == nil {
		return "", "", "", "SQL 不是单条 ALTER TABLE 语句", false
	}
	path = resolveGhOst()
	if path == "" {
		return "", "", "", "未找到 gh-ost 可执行文件，请配置 [General].GhOstPath", false
	}
	table, alter = m[1], strings.TrimSpace(m[2])
	// 多条语句会被上面的正则在同一条里吞掉，含分号即判为非单条，交回引擎
	if alter == "" || strings.Contains(alter, ";") {
		return "", "", "", "SQL 不是单条 ALTER TABLE 语句", false
	}
	if !safeOSCAlter(alter) {
		return "", "", "", "OSC 仅支持不含字面量和表达式的列及索引定义", false
	}
	if !tableReachesThreshold(order.DataBase, table, source) {
		return "", "", "", fmt.Sprintf("表 %s.%s 行数估算未达到阈值 %d", order.DataBase, table, model.C.General.OscMinRows), false
	}
	return path, table, alter, "", true
}

// tableReachesThreshold 用 information_schema 的行数估算（非精确 count，避免全表扫描）
// 判断表是否达到 OSC 阈值
func tableReachesThreshold(database, table string, source *model.CoreDataSource) bool {
	db, err := source.ConnectDB(database)
	if err != nil {
		return false
	}
	defer func() {
		_ = model.Close(db)
	}()
	var est int64
	if err := db.Raw("select coalesce(table_rows,0) as est from information_schema.tables where table_schema =? and table_name =?", database, table).Scan(&est).Error; err != nil {
		return false
	}
	return est >= model.C.General.OscMinRows
}

// checkAlter 用审核引擎对 ALTER 做静态审核。
// gh-ost 绕开了引擎的执行路径，规则校验不能一并绕过：存在错误级(critical/error)问题时返回 false，
// 交回引擎执行链路，由引擎按既有逻辑拒绝。
func checkAlter(order *model.CoreSqlOrder, source *model.CoreDataSource, password string, rule *engine.AuditRole) (ok bool, reason string) {
	client, err := calls.Client()
	if err != nil {
		return false, fmt.Sprintf("引擎不可用: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rep, err := client.Check(ctx, &api.CheckRequest{
		Sql:    order.SQL,
		Schema: order.DataBase,
		Source: &api.DataSource{
			Ip:       source.IP,
			Port:     int32(source.Port),
			Username: source.Username,
			Password: password,
			Ca:       source.CAFile,
			Cert:     source.Cert,
			Key:      source.KeyFile,
			Kind:     calls.DataSourceKind(source.DBType),
			AuthDb:   source.AuthDatabase,
		},
		Lang:    model.C.General.Lang,
		RuleSet: engine.AuditRoleToAPI(rule),
		Mode:    engine.CheckModeWrite,
	})
	if err != nil || rep == nil || !rep.Ok {
		return false, fmt.Sprintf("引擎审核失败: %v", calls.CombineReplyErr(rep, err))
	}
	return checkAlterRecords(order, rep.Records)
}

func checkAlterRecords(order *model.CoreSqlOrder, records []*api.Record) (bool, string) {
	for _, r := range records {
		if r == nil {
			continue
		}
		// 注意：0 表示审核通过（见 engine/internal/server/check.go），仅 1=error 为阻断级，
		// 2=warning / 3=observe 不拦（proto 里 "critical=0 error=1" 的注释与实际实现不符）
		if r.Level == 1 {
			if r.RequiresDBAApproval && order != nil && order.RequiresDBAApproval && dbaApprovalSatisfied(order) {
				continue
			}
			return false, fmt.Sprintf("引擎审核存在阻断级问题: %s", r.Error)
		}
	}
	return true, ""
}

// RunOSC 让 gh-ost 接管大表 ALTER 的在线变更，执行进度实时写入 core_sql_orders.osc_info，
// 工单详情页的「OSC」面板通过 WebSocket 读取该字段展示。
// gh-ost 是小时级任务，这里在后台 goroutine 里执行并负责收尾（结果经 FinalizeExecution
// 落工单状态），HTTP 调用方立即返回，不再同步等完整个迁移：
//   - handled=true 且 err=nil：OSC 已在后台启动，调用方不得再动工单状态；
//   - handled=true 且 err!=nil：接管后同步失败（目前仅 checkAlter 后启动前的错误路径），按普通失败收尾；
//   - handled=false：不满足接管条件，交回引擎执行链路。
//
// 派发前持久化 unknown 保护记录；进程崩溃或结果不明时禁止重放，等待人工核对。
func RunOSC(order *model.CoreSqlOrder, source *model.CoreDataSource, password, actor string, rule *engine.AuditRole) (handled bool, err error) {
	path, table, alter, _, ok := oscPlan(order, source)
	if !ok {
		if order.Type == vars.DDL {
			slog.Info("osc_delegated_to_engine", "order_id", order.WorkId, "reason", "preconditions")
		}
		return false, nil
	}
	if ok, _ := checkAlter(order, source, password, rule); !ok {
		slog.Info("osc_delegated_to_engine", "order_id", order.WorkId, "reason", "audit_rejected")
		return false, nil
	}

	// goroutine 生命周期长于本次请求，按值拷贝工单与数据源，避免引用请求作用域内被复用的对象
	o, src := *order, *source
	go func() {
		start := time.Now()
		var execErr error
		defer func() {
			if recover() != nil {
				execErr = errors.New("OSC 执行异常，请人工核对执行状态")
			}
			result := "success"
			if execErr != nil {
				result = "failed"
			}
			metrics.OrdersTotal.With("ddl", result).Inc()
			metrics.OrderExecDuration.Observe(time.Since(start))
			slog.Info("osc_execution_completed", "order_id", o.WorkId, "source_id", src.SourceId, "result", result, "duration_ms", time.Since(start).Milliseconds())
			FinalizeExecution(o.WorkId, execErr)
		}()
		slog.Info("osc_execution_started", "order_id", o.WorkId, "source_id", src.SourceId)
		execErr = runOSCGhost(&o, &src, password, actor, path, table, alter)
	}()
	return true, nil
}

// runOSCGhost keeps credentials private until the child exits and persists only numeric progress.
func runOSCGhost(order *model.CoreSqlOrder, source *model.CoreDataSource, password, actor, path, table, alter string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	configPath, cleanup, err := createGhostConfig(source.Username, password)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := writeGhostTLS(filepath.Dir(configPath), source); err != nil {
		return err
	}
	argv, err := ghostArguments(order, source, configPath, table, alter, model.C.General.GhOstArgs)
	if err != nil {
		return err
	}
	replicaID, releaseReplicaID, err := reserveOSCReplicaID()
	if err != nil {
		return err
	}
	defer releaseReplicaID()
	argv = append(argv, "--replica-server-id="+strconv.FormatUint(uint64(replicaID), 10))
	cmd := exec.CommandContext(ctx, path, argv...)
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()
	cmd.Stdout, cmd.Stderr = pw, pw
	marker, err := prepareExecution(workOrderDB(), order, 0, nil)
	if err != nil {
		return errors.New("OSC 执行保护校验失败，禁止重复执行，请核对工单记录")
	}
	if err := oscUpdate(order.WorkId, "OSC(gh-ost) 已启动"); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.New("OSC 进程启动失败")
	}
	oscRunning.Store(order.WorkId, cmd)
	defer oscRunning.Delete(order.WorkId)
	// Cancellation must also run when a persistence callback panics.
	defer cancel()
	waitErr := make(chan error, 1)
	go func() {
		waitErr <- cmd.Wait()
		_ = pw.Close()
	}()
	waited := false
	defer func() {
		cancel()
		_ = pr.Close()
		if !waited {
			<-waitErr
		}
	}()

	lastFlush := time.Time{}
	var progressErr error
	scanner := bufio.NewScanner(pr)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if progress := safeOSCProgress(scanner.Text()); progress != "" && time.Since(lastFlush) >= time.Second {
			lastFlush = time.Now()
			if progressErr = oscUpdate(order.WorkId, progress); progressErr != nil {
				cancel()
				_ = pr.Close()
				break
			}
		}
	}
	if scanner.Err() != nil {
		cancel()
		_ = pr.Close()
	}
	werr := <-waitErr
	waited = true
	if progressErr != nil {
		return progressErr
	}
	if werr != nil || scanner.Err() != nil {
		_ = oscUpdate(order.WorkId, "OSC 执行失败，请人工核对执行状态")
		return errors.New("OSC 执行失败，请人工核对执行状态，禁止自动重试")
	}
	if err := workOrderDB().Transaction(func(tx *gorm.DB) error {
		completed := *marker
		completed.State, completed.ExecutionState, completed.AttemptState = "已执行", "succeeded", "succeeded"
		result := tx.Model(marker).Select("state", "execution_state", "attempt_state").Updates(&completed)
		if result.Error != nil || result.RowsAffected != 1 {
			return errors.New("record persistence failed")
		}
		result = tx.Create(&model.CoreWorkflowDetail{
			WorkId: order.WorkId, Username: actor, Time: time.Now().Format("2006-01-02 15:04"), Action: i18n.DefaultLang.Load(i18n.ORDER_EXECUTE_STATE),
		})
		if result.Error != nil || result.RowsAffected != 1 {
			return errors.New("workflow persistence failed")
		}
		return nil
	}); err != nil {
		return oscPersistenceFailure(order.WorkId, "result")
	}
	return oscUpdate(order.WorkId, "OSC 执行完成")
}

func ghostArguments(order *model.CoreSqlOrder, source *model.CoreDataSource, configPath, table, alter, extra string) ([]string, error) {
	if !safeOSCAlter(alter) {
		return nil, errors.New("OSC 仅支持不含字面量和表达式的列及索引定义")
	}
	argv := []string{
		"--host", source.IP,
		"--port", strconv.Itoa(source.Port),
		"--conf", configPath,
		"--serve-socket-file", filepath.Join(filepath.Dir(configPath), "control.sock"),
		"--database", order.DataBase,
		"--table", table,
		"--alter", alter,
		"--allow-on-master", // 数据源通常直连主库，需显式允许
		"--assume-rbr",      // 假定 binlog_format=ROW（非 ROW 时 gh-ost 无法迁移）
		"--execute",
	}
	if source.CAFile != "" || source.Cert != "" || source.KeyFile != "" {
		argv = append(argv, "--ssl")
		for _, entry := range [][2]string{{"--ssl-ca", "ca.pem"}, {"--ssl-cert", "cert.pem"}, {"--ssl-key", "key.pem"}} {
			if entry[0] == "--ssl-ca" && source.CAFile == "" || entry[0] != "--ssl-ca" && source.Cert == "" {
				continue
			}
			argv = append(argv, entry[0], filepath.Join(filepath.Dir(configPath), entry[1]))
		}
	}
	parts := strings.Fields(extra)
	for i := 0; i < len(parts); i++ {
		option, value, hasValue := strings.Cut(parts[i], "=")
		switch option {
		case "--skip-foreign-key-checks", "--skip-metadata-lock-check", "--exact-rowcount", "--concurrent-rowcount", "--panic-on-warnings":
			if hasValue && value != "true" && value != "false" {
				return nil, errors.New("OSC 附加参数无效")
			}
			argv = append(argv, parts[i])
		case "--chunk-size", "--dml-batch-size", "--max-lag-millis", "--default-retries", "--cut-over-lock-timeout-seconds", "--max-load", "--critical-load":
			if !hasValue {
				i++
				if i >= len(parts) {
					return nil, errors.New("OSC 附加参数缺少值")
				}
				value = parts[i]
			}
			if option == "--max-load" || option == "--critical-load" {
				if !ghostLoadPattern.MatchString(value) {
					return nil, errors.New("OSC 负载参数无效")
				}
			} else if n, err := strconv.ParseUint(value, 10, 32); err != nil || n == 0 {
				return nil, errors.New("OSC 数值参数无效")
			}
			argv = append(argv, option+"="+value)
		default:
			return nil, errors.New("OSC 附加参数不在安全白名单中")
		}
	}
	return argv, nil
}

// oscUpdate 更新工单的 OSC 面板内容（工单详情的 osc 面板通过 WS 轮询该字段）
func oscUpdate(workId, text string) error {
	result := workOrderDB().Model(&model.CoreSqlOrder{}).Where("work_id =?", workId).Update("osc_info", text)
	if result.Error != nil {
		return oscPersistenceFailure(workId, "progress")
	}
	if result.RowsAffected == 0 {
		var count int64
		if result := workOrderDB().Model(&model.CoreSqlOrder{}).Where("work_id =?", workId).Count(&count); result.Error != nil || count != 1 {
			return oscPersistenceFailure(workId, "progress")
		}
	}
	return nil
}

func oscPersistenceFailure(workID, stage string) error {
	metrics.AuditPersistenceFailuresTotal.Inc()
	slog.Error("osc_persistence_failed", "order_id", workID, "stage", stage)
	return errors.New("OSC 审计信息落库失败，请人工核对执行状态，禁止自动重试")
}

var ghostLoadPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*=[0-9]+(?:,[A-Za-z_][A-Za-z_0-9]*=[0-9]+)*$`)
var ghostProgressPattern = regexp.MustCompile(`^Copy: ([0-9]+)/([0-9]+) ([0-9]+(?:\.[0-9]+)?)%; Applied: ([0-9]+); Backlog: ([0-9]+)/([0-9]+);`)

func safeOSCProgress(line string) string {
	parts := ghostProgressPattern.FindStringSubmatch(line)
	if len(parts) == 0 {
		return ""
	}
	values := make([]uint64, 0, 5)
	for _, index := range []int{1, 2, 4, 5, 6} {
		value, err := strconv.ParseUint(parts[index], 10, 64)
		if err != nil {
			return ""
		}
		values = append(values, value)
	}
	percent, err := strconv.ParseFloat(parts[3], 64)
	if err != nil || percent > 100 || values[0] > values[1] || values[3] > values[4] {
		return ""
	}
	return fmt.Sprintf("Copy: %d/%d %.1f%%; Applied: %d; Backlog: %d/%d", values[0], values[1], percent, values[2], values[3], values[4])
}

func createGhostConfig(username, password string) (string, func(), error) {
	for _, value := range []string{username, password} {
		if strings.ContainsAny(value, "\r\n\x00") || strings.Contains(value, "${") {
			return "", nil, errors.New("OSC 凭据包含配置文件不支持的字符")
		}
	}
	dir, err := privateOSCDir()
	if err != nil {
		return "", nil, errors.New("OSC 私有凭据目录创建失败")
	}
	cleanup := func() {
		if err := os.RemoveAll(dir); err != nil {
			slog.Error("osc_credentials_cleanup_failed")
		}
	}
	path := filepath.Join(dir, "client.ini")
	// gh-ost v1.1.11 uses go-ini: triple quotes preserve punctuation and whitespace.
	data := "[client]\nuser = \"\"\"" + username + "\"\"\"\npassword = \"\"\"" + password + "\"\"\"\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		cleanup()
		return "", nil, errors.New("OSC 私有凭据写入失败")
	}
	return path, cleanup, nil
}

func writeGhostTLS(dir string, source *model.CoreDataSource) error {
	if (source.Cert == "") != (source.KeyFile == "") {
		return errors.New("OSC TLS 客户端证书配置不完整")
	}
	if source.CAFile != "" && !x509.NewCertPool().AppendCertsFromPEM([]byte(source.CAFile)) {
		return errors.New("OSC TLS CA 无效")
	}
	if source.Cert != "" {
		if _, err := tls.X509KeyPair([]byte(source.Cert), []byte(source.KeyFile)); err != nil {
			return errors.New("OSC TLS 客户端证书无效")
		}
	}
	for _, entry := range [][2]string{{"ca.pem", source.CAFile}, {"cert.pem", source.Cert}, {"key.pem", source.KeyFile}} {
		if entry[1] != "" {
			if err := os.WriteFile(filepath.Join(dir, entry[0]), []byte(entry[1]), 0600); err != nil {
				return errors.New("OSC TLS 私有文件写入失败")
			}
		}
	}
	return nil
}

func reserveOSCReplicaID() (uint32, func(), error) {
	for i := 0; i < 16; i++ {
		var raw [4]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return 0, nil, errors.New("OSC 复制标识生成失败")
		}
		id := binary.BigEndian.Uint32(raw[:])
		if id == 0 {
			continue
		}
		if _, loaded := oscReplicaIDs.LoadOrStore(id, true); !loaded {
			return id, func() { oscReplicaIDs.Delete(id) }, nil
		}
	}
	return 0, nil, errors.New("OSC 复制标识分配失败")
}
