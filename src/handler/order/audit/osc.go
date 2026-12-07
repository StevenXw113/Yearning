package audit

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/dbengine"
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
// gh-ost 一次只迁移一张表，其他 DDL 应选择原生执行。
var alterStmt = regexp.MustCompile("(?is)^alter\\s+table\\s+(?:`([\\w$]+)`|([\\w$]+))\\s+(.+)$")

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
	name := strings.TrimSpace(model.C.General.GhOstPath)
	if name == "" {
		name = "gh-ost"
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// ValidateDDLMethod 同时用于提交和派发，执行方式不随表行数自动切换。
func ValidateDDLMethod(order *model.CoreSqlOrder, source *model.CoreDataSource) error {
	switch order.DDLMethod {
	case "", model.DDLMethodNative:
		return nil
	case model.DDLMethodGhost:
		if _, _, _, reason, ok := oscPlan(order, source); !ok {
			return fmt.Errorf("gh-ost 无法执行：%s", reason)
		}
		return nil
	default:
		return errors.New("不支持的 DDL 执行方式")
	}
}

// oscPlan 校验显式选择的 gh-ost 工单，不满足条件时直接拒绝。
func oscPlan(order *model.CoreSqlOrder, source *model.CoreDataSource) (path, table, alter, reason string, ok bool) {
	if source == nil || !dbengine.For(source.DBType).Policy().OnlineSchemaChange {
		return "", "", "", "该数据源不支持 gh-ost", false
	}
	if order.Type != vars.DDL {
		return "", "", "", "非 DDL 工单", false
	}
	statement := strings.TrimSpace(order.SQL)
	statement = strings.TrimSpace(strings.TrimSuffix(statement, ";"))
	m := alterStmt.FindStringSubmatch(statement)
	if m == nil {
		return "", "", "", "SQL 不是单条 ALTER TABLE 语句", false
	}
	path = resolveGhOst()
	if path == "" {
		return "", "", "", "未找到 gh-ost 可执行文件，请配置 [General].GhOstPath", false
	}
	table, alter = m[1]+m[2], strings.TrimSpace(m[3])
	// 只移除语句末尾的一个分号，内部或重复分号仍拒绝。
	if alter == "" || strings.Contains(alter, ";") {
		return "", "", "", "SQL 不是单条 ALTER TABLE 语句", false
	}
	if !safeOSCAlter(alter) {
		return "", "", "", "OSC 仅支持不含字面量和表达式的列及索引定义", false
	}
	return path, table, alter, "", true
}

// checkAlter 用审核引擎对 ALTER 做静态审核。
// gh-ost 不经过引擎 Exec，仍须通过公共审核接口检查。
func checkAlter(order *model.CoreSqlOrder, source *model.CoreDataSource, rule *engine.AuditRole) (ok bool, reason string) {
	wireSource, err := calls.DataSourceToAPI(source)
	if err != nil {
		return false, err.Error()
	}
	client, err := calls.Client()
	if err != nil {
		return false, fmt.Sprintf("引擎不可用: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rep, err := client.Check(ctx, &api.CheckRequest{
		Sql:     order.SQL,
		Schema:  order.DataBase,
		Source:  wireSource,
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

// RunOSC 异步执行明确选择的 gh-ost 工单。handled=true 表示后台负责收尾；
// 启动前失败返回 false,error，由调用方收尾，禁止改用原生执行。
func RunOSC(order *model.CoreSqlOrder, source *model.CoreDataSource, password, actor string, rule *engine.AuditRole) (handled bool, err error) {
	path, table, alter, reason, ok := oscPlan(order, source)
	if !ok {
		return false, fmt.Errorf("gh-ost 无法执行：%s", reason)
	}
	if ok, reason := checkAlter(order, source, rule); !ok {
		return false, fmt.Errorf("gh-ost 审核未通过：%s", reason)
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
				_ = oscUpdate(o.WorkId, "gh-ost 执行失败，请人工核对执行状态")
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
		case "--skip-port-validation", "--skip-foreign-key-checks", "--skip-metadata-lock-check", "--exact-rowcount", "--concurrent-rowcount", "--panic-on-warnings":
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
