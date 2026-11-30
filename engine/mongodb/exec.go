package mongodb

import (
	"context"
	"fmt"
	"math"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	driver "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MaxSnapshot 单次变更允许抓取的前镜像文档上限。
// 超过就拒绝执行——说明这是一次大范围批量变更，应拆分或走人工通道；
// 否则回滚数据会撑爆元数据库，回滚本身也失去意义。
const MaxSnapshot = 1000

// MaxSnapshotBytes bounds the aggregate BSON bytes retained for one command.
const MaxSnapshotBytes = 16 << 20

// ExecutionState describes execution, independently of whether rollback is available.
type ExecutionState string

const (
	StateNotExecuted ExecutionState = "not_executed"
	StateSucceeded   ExecutionState = "succeeded"
	StatePartial     ExecutionState = "partial"
	StateUncertain   ExecutionState = "uncertain"
)

// Outcome must be inspected even when Execute returns an error.
type Outcome struct {
	State         ExecutionState
	AffectedKnown bool     // Affected is a server-reported count; write concern may still be uncertain.
	Affected      int64    // 影响行数
	Rollback      []string // 候选补偿命令（JSON）；无事务或并发隔离保证
	Warning       string   // 无法自动回滚时的说明
}

// preState 执行前需要留存的现场
type preState struct {
	coll    string
	docs    []bson.M // update / delete 命中的文档（前镜像）
	indexes []bson.D // dropIndexes 前的索引定义
}

// Execute 执行一条变更命令，并在改之前抓取前镜像用于回滚。
// Snapshots and writes are separate operations, without transaction/concurrency guarantees.
func Execute(ctx context.Context, client *driver.Client, db string, cmd bson.D, maxAffectRows int) (Outcome, error) {
	out := Outcome{State: StateNotExecuted, AffectedKnown: true}
	name := CommandName(cmd)
	kind := Classify(cmd)
	if err := checkExecution(cmd); err != nil {
		return out, err
	}
	if name == "insert" {
		if err := checkInsertBudget(cmd, maxAffectRows); err != nil {
			return out, err
		}
	}

	pre, err := capture(ctx, client, db, cmd, kind, maxAffectRows)
	if err != nil {
		return out, err
	}

	// Raw preserves the server response even when the driver returns a write error.
	reply, runErr := client.Database(db).RunCommand(ctx, cmd).Raw()
	var raw bson.M
	if len(reply) > 0 {
		if err := bson.Unmarshal(reply, &raw); err != nil {
			out.State, out.AffectedKnown = StateUncertain, false
			out.Warning = "无法解析写入结果；未生成回滚，请人工核对"
			return out, fmt.Errorf("decode MongoDB write result: %w", err)
		}
	}
	out.Affected, out.AffectedKnown = affectedCount(name, raw)
	out.State = StateSucceeded
	if writeErrors, exists := raw["writeErrors"]; exists {
		if items, ok := toArray(writeErrors); !ok || len(items) > 0 {
			out.State = StatePartial
			if runErr == nil {
				runErr = fmt.Errorf("MongoDB writeErrors: %v", writeErrors)
			}
		}
	}
	if concern, exists := raw["writeConcernError"]; exists && concern != nil {
		out.State = StateUncertain
		if runErr == nil {
			runErr = fmt.Errorf("MongoDB writeConcernError: %v", concern)
		}
	}
	if runErr != nil {
		if out.State == StateSucceeded {
			out.State = StateUncertain
		}
		out.Warning = "写入失败或结果不确定；保留服务端已报告的影响数，未生成回滚，请人工核对"
		return out, fmt.Errorf("execute MongoDB %s: %w", name, runErr)
	}

	if kind == KindDML {
		expected := int64(len(pre.docs))
		if name == "insert" {
			value, _ := executionField(cmd, "documents")
			docs, _ := toArray(value)
			expected = int64(len(docs))
		}
		if upserted, exists := raw["upserted"]; exists {
			if items, ok := toArray(upserted); !ok || len(items) > 0 {
				out.State = StateUncertain
				out.Warning = "响应包含未预期的 upsert，未生成回滚，请人工核对"
				return out, fmt.Errorf("MongoDB %s returned unexpected upserted IDs", name)
			}
		}
		if !out.AffectedKnown || (out.Affected != expected && (name == "insert" || out.Affected != 0)) {
			out.State = StateUncertain
			out.Warning = "写入影响数与完整快照不一致，未生成回滚，请人工核对"
			return out, fmt.Errorf("MongoDB %s outcome incomplete: affected=%d known=%t captured/expected=%d", name, out.Affected, out.AffectedKnown, expected)
		}
		if name == "update" {
			modified, valid := toInt64(raw["nModified"])
			if !valid || modified < 0 || modified > out.Affected {
				out.State = StateUncertain
				out.Warning = "Missing or invalid nModified; no recovery candidate, manual verification required"
				return out, fmt.Errorf("MongoDB update returned missing or invalid nModified")
			}
			if modified == 0 {
				return out, nil
			}
			if modified < out.Affected {
				out.Warning = "Only some matched documents changed; no recovery candidate can identify them reliably"
				return out, nil
			}
		}
		if out.Affected == 0 {
			return out, nil
		}
	}

	switch name {
	case "update":
		out.Rollback = restoreUpdates(pre.coll, pre.docs, false)
	case "delete":
		out.Rollback = deleteRollback(pre.coll, pre.docs)
	case "insert":
		out.Rollback = insertRollback(pre.coll, cmd)
	case "createindexes", "dropindexes":
		// An index name/count does not prove this write created or removed that
		// exact definition. DDL recovery requires independent inspection.
		out.Warning = "Index DDL has no recovery candidate; manually verify existing indexes and review any recovery"
	default:
		out.Warning = "该命令（" + name + "）无法自动回滚，请自行确认"
	}
	if kind != KindQuery && len(out.Rollback) == 0 && out.Warning == "" {
		out.Warning = "本次变更没有可用的前镜像，无法自动回滚"
	}
	return out, nil
}

func executionField(doc bson.D, key string) (interface{}, bool) {
	for _, e := range doc {
		if e.Key == key {
			return e.Value, true
		}
	}
	return nil, false
}

// Reject forms whose selection or acknowledgement cannot be reproduced safely.
func checkExecution(cmd bson.D) error {
	if _, err := Validate(cmd); err != nil {
		return err
	}
	if err := checkBSONKeys(cmd); err != nil {
		return err
	}
	for _, key := range []string{"lsid", "txnNumber", "autocommit", "startTransaction"} {
		if _, ok := executionField(cmd, key); ok {
			return fmt.Errorf("执行不支持 %s", key)
		}
	}
	if value, exists := executionField(cmd, "writeConcern"); exists {
		wc, ok := toDoc(value)
		if !ok {
			return fmt.Errorf("writeConcern 必须为文档")
		}
		if w, exists := executionField(wc, "w"); exists {
			if tag, ok := w.(string); ok {
				if tag == "" {
					return fmt.Errorf("writeConcern.w 不能为空")
				}
			} else if n, ok := toInt64(w); !ok || n < 1 {
				return fmt.Errorf("执行需要 acknowledged writeConcern (w >= 1)")
			}
		}
	}
	switch CommandName(cmd) {
	case "findandmodify":
		return fmt.Errorf("暂不支持 findAndModify 的安全快照，请使用 update/delete")
	case "update", "delete":
		filter, _, err := writeSelection(cmd)
		if err != nil {
			return err
		}
		return checkStableSelection(filter, false)
	}
	return nil
}

// The snapshot and write evaluate the filter separately. Reject known random or
// operation-time inputs; literal expression values are not evaluated as code.
func checkStableSelection(value interface{}, expression bool) error {
	if doc, ok := toDoc(value); ok {
		for _, e := range doc {
			switch e.Key {
			case "$where", "$sampleRate", "$rand":
				return fmt.Errorf("snapshot cannot safely reevaluate filter operator %s", e.Key)
			case "$literal", "$const":
				if expression {
					continue
				}
			}
			if err := checkStableSelection(e.Value, expression || e.Key == "$expr"); err != nil {
				return err
			}
		}
	} else if array, ok := toArray(value); ok {
		for _, item := range array {
			if err := checkStableSelection(item, expression); err != nil {
				return err
			}
		}
	} else if text, ok := value.(string); ok && expression {
		for _, variable := range []string{"$$NOW", "$$CLUSTER_TIME"} {
			if text == variable || strings.HasPrefix(text, variable+".") {
				return fmt.Errorf("snapshot cannot safely reevaluate filter variable %s", variable)
			}
		}
	}
	return nil
}

func checkBSONKeys(value interface{}) error {
	if doc, ok := toDoc(value); ok {
		seen := make(map[string]bool, len(doc))
		for _, e := range doc {
			if seen[e.Key] {
				return fmt.Errorf("重复 BSON 字段 %s", e.Key)
			}
			seen[e.Key] = true
			if err := checkBSONKeys(e.Value); err != nil {
				return err
			}
		}
	} else if array, ok := toArray(value); ok {
		for _, item := range array {
			if err := checkBSONKeys(item); err != nil {
				return err
			}
		}
	}
	return nil
}

// Only a single clause is supported: earlier clauses can change later selections.
func writeSelection(cmd bson.D) (bson.D, bool, error) {
	for _, key := range []string{"let", "collation", "sort"} {
		if _, ok := executionField(cmd, key); ok {
			return nil, false, fmt.Errorf("安全快照不支持 %s", key)
		}
	}
	field := "updates"
	if CommandName(cmd) == "delete" {
		field = "deletes"
	}
	value, _ := executionField(cmd, field)
	clauses, ok := toArray(value)
	if !ok || len(clauses) != 1 {
		return nil, false, fmt.Errorf("安全快照只支持单个 %s 子句，请拆分提交", field)
	}
	clause, ok := toDoc(clauses[0])
	if !ok {
		return nil, false, fmt.Errorf("%s 子句必须为文档", field)
	}
	value, _ = executionField(clause, "q")
	filter, ok := toDoc(value)
	if !ok || len(filter) == 0 {
		return nil, false, fmt.Errorf("必须带非空 filter")
	}
	for _, key := range []string{"collation", "sort", "hint"} {
		if _, ok := executionField(clause, key); ok {
			return nil, false, fmt.Errorf("安全快照不支持 %s", key)
		}
	}
	if field == "deletes" {
		value, _ := executionField(clause, "limit")
		limit, ok := toInt64(value)
		if !ok || (limit != 0 && limit != 1) {
			return nil, false, fmt.Errorf("delete limit 仅支持 0 或 1")
		}
		return filter, limit == 1, nil
	}
	if value, exists := executionField(clause, "upsert"); exists {
		upsert, ok := value.(bool)
		if !ok || upsert {
			return nil, false, fmt.Errorf("安全快照不支持 upsert")
		}
	}
	multi := false
	if value, exists := executionField(clause, "multi"); exists {
		var ok bool
		multi, ok = value.(bool)
		if !ok {
			return nil, false, fmt.Errorf("update multi 必须为布尔值")
		}
	}
	return filter, !multi, nil
}

func checkInsertBudget(cmd bson.D, maxAffectRows int) error {
	value, _ := executionField(cmd, "documents")
	docs, ok := toArray(value)
	if !ok || len(docs) == 0 {
		return fmt.Errorf("insert documents 必须为非空数组")
	}
	if len(docs) > MaxSnapshot {
		return fmt.Errorf("insert 文档超过快照上限 %d", MaxSnapshot)
	}
	if maxAffectRows > 0 && len(docs) > maxAffectRows {
		return fmt.Errorf("insert %d 条文档，超过规则集上限 %d", len(docs), maxAffectRows)
	}
	size := 0
	for _, item := range docs {
		doc, ok := toDoc(item)
		if !ok {
			return fmt.Errorf("insert documents 必须全部为文档")
		}
		raw, err := bson.Marshal(doc)
		if err != nil {
			return fmt.Errorf("encode insert document: %w", err)
		}
		size += len(raw)
		if size > MaxSnapshotBytes {
			return fmt.Errorf("insert 文档超过快照字节上限 %d", MaxSnapshotBytes)
		}
	}
	return nil
}

// capture 抓取执行前现场：改数据前取命中文档，删索引前记录索引定义
func capture(ctx context.Context, client *driver.Client, db string, cmd bson.D, kind, maxAffectRows int) (preState, error) {
	pre := preState{coll: CommandCollection(cmd)}
	if kind != KindDML && CommandName(cmd) != "dropindexes" {
		return pre, nil
	}
	coll := client.Database(db).Collection(pre.coll)

	switch CommandName(cmd) {
	case "update", "delete":
		filter, single, err := writeSelection(cmd)
		if err != nil {
			return pre, err
		}
		limit := MaxSnapshot
		if maxAffectRows > 0 && maxAffectRows < limit {
			limit = maxAffectRows
		}
		if single && limit > 1 {
			limit = 1
		}
		// Read one extra candidate so limit:1/multi:false never guess a target.
		cur, err := coll.Find(ctx, filter, options.Find().SetLimit(int64(limit+1)))
		if err != nil {
			return pre, err
		}
		defer cur.Close(ctx)
		seen := map[string]struct{}{}
		count, size := 0, 0
		for cur.Next(ctx) {
			// Account for every returned document before considering its ID.
			count++
			size += len(cur.Current)
			if size > MaxSnapshotBytes {
				return pre, fmt.Errorf("snapshot exceeds byte limit %d", MaxSnapshotBytes)
			}
			if count > limit {
				return pre, fmt.Errorf("snapshot exceeds document limit %d", limit)
			}
			id, err := cur.Current.LookupErr("_id")
			if err != nil {
				return pre, fmt.Errorf("snapshot document missing _id: %w", err)
			}
			// Raw BSON includes the type and preserves order inside embedded IDs.
			key := string([]byte{byte(id.Type)}) + string(id.Value)
			if _, ok := seen[key]; ok {
				return pre, fmt.Errorf("snapshot contains duplicate _id; cannot uniquely identify recovery targets")
			}
			seen[key] = struct{}{}
			var doc bson.D
			if err := cur.Decode(&doc); err != nil {
				return pre, err
			}
			d := make(bson.M, len(doc))
			for _, e := range doc {
				d[e.Key] = e.Value
			}
			pre.docs = append(pre.docs, d)
		}
		if err := cur.Err(); err != nil {
			return pre, err
		}
	case "dropindexes":
		// 删掉的索引定义要留下来，否则回滚时无法重建
		cur, err := coll.Indexes().List(ctx)
		if err != nil {
			return pre, err
		}
		defer cur.Close(ctx)
		size := 0
		for cur.Next(ctx) {
			var idx bson.D
			if err := cur.Decode(&idx); err != nil {
				if err := cur.Err(); err != nil {
					return pre, err
				}
				return pre, err
			}
			if v, ok := executionField(idx, "name"); ok && v == "_id_" {
				continue // _id 索引删不掉，也不该出现在重建语句里
			}
			size += len(cur.Current)
			if len(pre.indexes) >= MaxSnapshot || size > MaxSnapshotBytes {
				return pre, fmt.Errorf("索引快照超过文档/字节上限")
			}
			pre.indexes = append(pre.indexes, idx)
		}
		if err := cur.Err(); err != nil {
			return pre, err
		}
	}
	return pre, nil
}

// updateRollback keeps the rollback serializer shape stable for callers.
// Execute uses restoreUpdates with upsert=false so missing targets stay missing.
func updateRollback(coll string, before []bson.M) []string {
	return restoreUpdates(coll, before, true)
}

func restoreUpdates(coll string, before []bson.M, upsert bool) []string {
	if len(before) == 0 {
		return nil
	}
	commands := make([]string, 0, len(before))
	for _, d := range before {
		// MongoDB preserves _id on replacement; keep it only in the selector so
		// recovery candidates also pass the immutable-ID audit rule.
		replacement := make(bson.D, 0, len(d))
		for _, field := range toDocValue(d) {
			if field.Key != "_id" {
				replacement = append(replacement, field)
			}
		}
		update := bson.D{
			{Key: "q", Value: bson.D{{Key: "_id", Value: d["_id"]}}},
			{Key: "u", Value: replacement},
			{Key: "upsert", Value: upsert},
		}
		commands = append(commands, mustJSON(bson.D{
			{Key: "update", Value: coll}, {Key: "updates", Value: bson.A{update}},
		}))
	}
	return commands
}

// deleteRollback 把删掉的文档原样插回去
func deleteRollback(coll string, before []bson.M) []string {
	if len(before) == 0 {
		return nil
	}
	docs := make(bson.A, 0, len(before))
	for _, d := range before {
		docs = append(docs, toDocValue(d))
	}
	return []string{mustJSON(bson.D{{Key: "insert", Value: coll}, {Key: "documents", Value: docs}})}
}

// insertRollback 按 _id 删掉本次插入的文档。
// _id 只能从提交的命令里取：insert 命令的响应只回 {"n":1}，
// 那个带 insertedIds 的形态是驱动 InsertOne 的封装，runCommand 拿不到。
// 文档不带 _id 时由服务端生成，此时无从回滚（调用方会给出 Warning）。
func insertRollback(coll string, cmd bson.D) []string {
	ids := documentIDs(cmd)
	if len(ids) == 0 {
		return nil
	}
	return []string{mustJSON(bson.D{
		{Key: "delete", Value: coll},
		{Key: "deletes", Value: bson.A{bson.D{
			{Key: "q", Value: bson.D{{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}}}},
			{Key: "limit", Value: 0},
		}}},
	})}
}

// documentIDs 取 insert 命令里各文档的 _id
func documentIDs(cmd bson.D) []interface{} {
	v, ok := executionField(cmd, "documents")
	if !ok {
		return nil
	}
	arr, ok := toArray(v)
	if !ok {
		return nil
	}
	var ids []interface{}
	for _, item := range arr {
		d, ok := toDoc(item)
		if !ok {
			return nil
		}
		found := false
		for _, e := range d {
			// BSON field names are case sensitive; _ID does not identify a document.
			if e.Key == "_id" {
				ids = append(ids, e.Value)
				found = true
				break
			}
		}
		if !found {
			return nil
		} // A rollback must cover the complete acknowledged insert.
	}
	return ids
}

// indexNames 取 createIndexes 里声明的索引名
func indexNames(cmd bson.D) []string {
	v, ok := executionField(cmd, "indexes")
	if !ok {
		return nil
	}
	arr, ok := toArray(v)
	if !ok {
		return nil
	}
	var names []string
	for _, item := range arr {
		idx, ok := toDoc(item)
		if !ok {
			continue
		}
		if n, ok := executionField(idx, "name"); ok {
			if s, ok := n.(string); ok {
				names = append(names, s)
			}
		}
	}
	return names
}

// affected 从命令响应里取影响行数。
// 不同命令/版本的 n 形态不一：数字（{n:3}）或文档（{n:{inserted:2}}），两种都认。
func affected(name string, raw bson.M) int64 {
	n, _ := affectedCount(name, raw)
	return n
}

// affectedCount distinguishes a reported zero from a missing count.
func affectedCount(name string, raw bson.M) (int64, bool) {
	if value, ok := raw["n"]; ok {
		if n, ok := toInt64(value); ok {
			if n < 0 {
				return 0, false
			}
			return n, true
		}
		if doc, ok := toDoc(value); ok && len(doc) > 0 {
			var total int64
			for _, e := range doc {
				n, valid := toInt64(e.Value)
				if !valid || n < 0 || total > (1<<63-1)-n {
					return 0, false
				}
				total += n
			}
			return total, true
		}
	}
	if name == "findandmodify" {
		if value, ok := raw["value"]; ok {
			if value == nil {
				return 0, true
			}
			return 1, true
		}
	}
	return 0, false
}

func toInt64(v interface{}) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || x < -math.Exp2(63) || x >= math.Exp2(63) || math.Trunc(x) != x {
			return 0, false
		}
		return int64(x), true
	}
	return 0, false
}

// toDocValue 把前端/驱动给出的 map 表示转成 bson.D（写回时保持可读的顺序）
func toDocValue(v interface{}) bson.D {
	if d, ok := toDoc(v); ok {
		return d
	}
	return bson.D{}
}

// mustJSON 使用 canonical Extended JSON 存储回滚语句，保留 BSON 类型。
func mustJSON(v interface{}) string {
	b, err := bson.MarshalExtJSON(v, true, false)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
