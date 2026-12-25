// Copyright 2019 HenryYee.
//
// Licensed under the AGPL, Version 3.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    https://www.gnu.org/licenses/agpl-3.0.en.html
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// See the License for the specific language governing permissions and
// limitations under the License.

package fetch

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/handler/common"
	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/customrule"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"context"

	"engine/api"
	"engine/dba"
	"errors"
	"fmt"
	"github.com/cookieY/yee"
	"golang.org/x/net/websocket"
	"gorm.io/gorm"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"
)

func FetchIDC(c yee.Context) (err error) {
	return c.JSON(http.StatusOK, common.SuccessPayload(model.GloOther.Load().IDC))

}

func FetchIsQueryAudit(c yee.Context) (err error) {
	required := model.GloOther.Load().Query
	direct := false
	if sourceID := c.QueryParam("source_id"); sourceID != "" {
		user := new(factory.Token).JwtParse(c).Username
		var source model.CoreDataSource
		if !common.HasSourcePermission(user, sourceID, 2) || model.DB().Select("environment_tag,is_production").Where("source_id = ?", sourceID).First(&source).Error != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("无权查询该数据源"))
		}
		direct = model.TestChangeExempt(&source)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{
		"status":      required,
		"test_exempt": direct,
		"export":      model.GloOther.Load().Export && permission.IsSuperUser(new(factory.Token).JwtParse(c).Username),
	}))
}

func FetchQueryStatus(c yee.Context) (err error) {
	var check model.CoreQueryOrder
	t := new(factory.Token).JwtParse(c)
	model.DB().Model(model.CoreQueryOrder{}).Where("username =? AND status = 2", t.Username).Last(&check)
	if check.Status == 2 {
		isExpire := factory.TimeDifference(check.ApprovalTime)
		if isExpire {
			model.DB().Model(model.CoreQueryOrder{}).Where("work_id =?", check.WorkId).Updates(&model.CoreQueryOrder{Status: 3})
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(isExpire))
	}

	return c.JSON(http.StatusOK, common.SuccessPayload(true))
}

func FetchSource(c yee.Context) (err error) {
	u := new(_FetchBind)
	if err := c.Bind(u); err != nil {
		fmt.Println(err)
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	if reflect.DeepEqual(u, _FetchBind{}) {
		return
	}

	var source []model.CoreDataSource

	user := new(factory.Token).JwtParse(c).Username

	rights := permission.NewPermissionService(model.DB()).CreatePermissionList(user)
	profile := func(access string) *gorm.DB {
		if access == "" {
			return model.DB().Where("(db_type <> ? OR is_query = 1)", model.DBTypeHBase)
		}
		roles := []string{access}
		if access == "ddl" {
			roles = append(roles, "admin")
		}
		return model.DB().Where("is_query IN ?", []int{0, 2}).Where("(db_type <> ? OR (is_query = 0 AND JSON_UNQUOTE(JSON_EXTRACT(connection, '$.hbase.access')) IN ?))", model.DBTypeHBase, roles)
	}
	switch u.Tp {
	case "change":
		// OR the two authorized sets in SQL: a dual-granted source appears once.
		dml := profile("dml").Where("source_id IN ? AND db_type IN ?", rights.DMLSource, dbengine.DMLTypes())
		ddl := profile("ddl").Where("source_id IN ? AND db_type IN ?", rights.DDLSource, dbengine.DDLTypes())
		var choices []struct {
			Source         string `json:"source"`
			IDC            string `json:"idc"`
			SourceId       string `json:"source_id"`
			DBType         int    `json:"db_type"`
			Access         string `json:"access,omitempty"`
			EnvironmentTag string `json:"-"`
			IsProduction   bool   `json:"-"`
			TestExempt     bool   `gorm:"-" json:"test_exempt"`
			BatchAllowed   bool   `gorm:"-" json:"batch_allowed"`
		}
		// Return only selection metadata, never the underlying connection JSON.
		if err := model.DB().Model(&model.CoreDataSource{}).Select(`source,id_c,source_id,db_type,environment_tag,is_production,
            CASE WHEN db_type = ? THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.hbase.access')) ELSE '' END AS access`, model.DBTypeHBase).
			Where(dml).Or(ddl).Order("source, source_id").Find(&choices).Error; err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		for i := range choices {
			source := &model.CoreDataSource{EnvironmentTag: choices[i].EnvironmentTag, IsProduction: choices[i].IsProduction}
			choices[i].TestExempt = model.TestChangeExempt(source)
			choices[i].BatchAllowed = !model.IsTestEnvironment(source)
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(choices))
	case "count":
		var ddl, dml, query int64
		if err := profile("").Model(model.CoreDataSource{}).Where("source_id IN (?)", rights.QuerySource).Count(&query).Error; err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		if err := profile("dml").Model(model.CoreDataSource{}).Where("source_id IN (?) AND db_type IN (?)", rights.DMLSource, dbengine.DMLTypes()).Count(&dml).Error; err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		if err := profile("ddl").Model(model.CoreDataSource{}).
			Where("source_id IN (?) AND db_type IN (?)", rights.DDLSource, dbengine.DDLTypes()).Count(&ddl).Error; err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{"ddl": ddl, "dml": dml, "query": query}))
	case "dml":
		profile("dml").Select("source,id_c,source_id,db_type").Where("source_id IN (?) AND db_type IN (?)", rights.DMLSource, dbengine.DMLTypes()).Find(&source)
	case "ddl":
		profile("ddl").Select("source,id_c,source_id,db_type").
			Where("source_id IN (?) AND db_type IN (?)", rights.DDLSource, dbengine.DDLTypes()).
			Find(&source)
	case "query", "query_apply", "query_access":
		var ord model.CoreQueryOrder
		if model.GloOther.Load().Query && u.Tp != "query_apply" {
			err := model.DB().Where("username = ? AND status = 2", user).Last(&ord).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
			}
			if err != nil || factory.TimeDifference(ord.ApprovalTime) {
				ord.SourceId = ""
			}
		}
		if err := profile("").Select("source,id_c,source_id,db_type,environment_tag,is_production").Where("source_id IN ?", rights.QuerySource).Find(&source).Error; err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		type queryChoice struct {
			Source     string `json:"source"`
			IDC        string `json:"idc"`
			SourceId   string `json:"source_id"`
			DBType     int    `json:"db_type"`
			TestExempt bool   `json:"test_exempt"`
		}
		choices := make([]queryChoice, 0, len(source))
		for i := range source {
			s := &source[i]
			direct := model.TestChangeExempt(s)
			if u.Tp == "query_apply" && direct {
				continue
			}
			if u.Tp == "query_access" && model.GloOther.Load().Query && !direct && ord.SourceId != s.SourceId {
				continue
			}
			if direct || ord.SourceId == "" || ord.SourceId == s.SourceId {
				choices = append(choices, queryChoice{s.Source, s.IDC, s.SourceId, s.DBType, direct})
			}
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(choices))
	case "all", "idc":
		q := model.DB().Select("source,id_c,source_id,db_type")
		if !permission.IsSuperUser(user) {
			ids := append(rights.QuerySource, rights.DMLSource...)
			q = q.Where("source_id IN ?", ids)
		}
		if u.Tp == "idc" {
			q = q.Where("id_c=?", u.IDC)
		}
		if err := q.Find(&source).Error; err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(source))
}

type StepInfo struct {
	flow.Tpl
	model.CoreWorkflowDetail
}

func FetchAuditSteps(c yee.Context) (err error) {
	u := c.QueryParam("source_id")
	workId := c.QueryParam("work_id")
	if workId != "" && !checkOrderPerm(c, workId) {
		return denyOrder(c)
	}
	var order model.CoreSqlOrder
	var s []model.CoreWorkflowDetail
	var steps []StepInfo
	if workId == "" {
		user := new(factory.Token).JwtParse(c).Username
		if !common.HasSourcePermission(user, u, vars.DML) {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("无权查看该变更流程"))
		}
		var src model.CoreDataSource
		if err := model.DB().Select("environment_tag,is_production").Where("source_id = ?", u).First(&src).Error; err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		if model.TestChangeExempt(&src) {
			return c.JSON(http.StatusOK, common.SuccessPayload([]StepInfo{}))
		}
	} else {
		model.DB().Where("work_id = ?", workId).Order("id").Find(&s)
		if err := model.DB().Select("status,test_exempt,source_id,production_approver,assigned,queue_actor").Where("work_id = ?", workId).First(&order).Error; err != nil {
			return denyOrder(c)
		}
		u = order.SourceId
	}
	if !order.TestExempt && (order.Status == 2 || order.Status == 3 || order.Status == 5 || workId == "") {
		unescape, _ := url.QueryUnescape(u)
		whoIsAuditor, err := flow.OrderRelation(unescape)
		if err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}

		for _, v := range whoIsAuditor {
			steps = append(steps, StepInfo{Tpl: v})
		}
		// Execution is a display node, not an extra approval in the stored template.
		if len(steps) == 2 && steps[0].Production {
			steps[1].Type = 0
			execution := StepInfo{Tpl: flow.Tpl{Desc: "系统管理员执行", Type: 1, Auditor: []string{}}}
			execution.Action = "待审批通过"
			if order.ProductionApprover != "" {
				execution.Action = "等待系统管理员选择立即执行或定时执行"
				execution.Auditor = strings.Split(order.Assigned, ",")
				if order.QueueActor != "" {
					execution.Auditor = []string{order.QueueActor}
				}
			}
			steps = append(steps, execution)
		}
		// 流程模板可能在工单创建后被改短，明细条数可能多于模板步数，直接索引会越界
		for i, v := range s {
			if i < len(steps) {
				steps[i].CoreWorkflowDetail = v
			} else {
				steps = append(steps, StepInfo{Tpl: flow.Tpl{Desc: v.Action, Auditor: []string{v.Username}}, CoreWorkflowDetail: v})
			}
		}

	} else {
		for _, i := range s {
			steps = append(steps, StepInfo{Tpl: flow.Tpl{Desc: i.Action, Auditor: []string{i.Username}}, CoreWorkflowDetail: i})
		}
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(steps))

}

func FetchHighLight(c yee.Context) (err error) {
	sourceId := c.QueryParam("source_id")
	if !checkSourcePerm(c, sourceId) {
		return deny(c, sourceId)
	}
	var s model.CoreDataSource
	model.DB().Where("source_id =?", sourceId).First(&s)
	return c.JSON(http.StatusOK, common.SuccessPayload(common.Highlight(&s, c.QueryParam("is_field"), c.QueryParam("schema"))))
}

func FetchBase(c yee.Context) (err error) {

	u := new(_FetchBind)
	if err := c.Bind(u); err != nil {
		return err
	}
	if reflect.DeepEqual(u, _FetchBind{}) {
		return
	}
	unescape, _ := url.QueryUnescape(u.SourceId)
	var s model.CoreDataSource
	// Source maintenance needs the database names for the exclusion list, not query or submission access.
	if err := model.DB().Where("source_id = ?", unescape).First(&s).Error; err != nil ||
		!checkSourcePerm(c, unescape) && !permission.NewPermissionService(model.DB()).HasRole(new(factory.Token).JwtParse(c).Username, permission.SystemAdmin) {
		return deny(c, unescape)
	}

	// 「库」列表统一走 dbengine：五种引擎按各自方言实现，
	// 系统库始终剔除，用户配置的排除库列表按 u.Hide 过滤。
	names, e := dbengine.For(s.DBType).ListDatabases(context.Background(), &s, u.Hide)
	if e != nil {
		c.Logger().Error(e.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(e))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(names))
}

func FetchTable(c yee.Context) (err error) {
	u := new(_FetchBind)
	if err = c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	unescape, _ := url.QueryUnescape(u.SourceId)
	if !checkSourcePerm(c, unescape) {
		return deny(c, unescape)
	}
	var s model.CoreDataSource
	model.DB().Where("source_id =?", unescape).First(&s)

	// 「表/集合/键」列表统一走 dbengine：五种引擎按各自方言实现。
	names, e := dbengine.For(s.DBType).ListCollections(context.Background(), &s, u.DataBase)
	if e != nil {
		c.Logger().Error(e.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(e))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(names))
}

func FetchTableInfo(c yee.Context) (err error) {
	u := new(_FetchBind)
	if err = c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}

	if !checkSourcePerm(c, u.SourceId) {
		return deny(c, u.SourceId)
	}
	if u.DataBase != "" && u.Table != "" {
		// 不能吞掉错误：返回空 rows/idx 时前端只会显示「成功但没有数据」，
		// 分不清是没权限、连不上还是集合本身没有文档
		if err := u.FetchTableFieldsOrIndexes(); err != nil {
			c.Logger().Critical(err.Error())
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{"rows": u.Rows, "idx": u.Idx}))
	}
	return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(errors.New(i18n.DefaultLang.Load(i18n.INFO_LIBRARY_NAME_TABLE_NAME))))
}

func FetchSQLTest(c yee.Context) (err error) {
	u := new(common.SQLTest)
	if err = c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	user := new(factory.Token).JwtParse(c).Username
	var s model.CoreDataSource
	var stored model.CoreSqlOrder
	recheck := u.WorkId != "" && !u.AutoDetect
	if recheck {
		if !common.CanViewOrder(u.WorkId, user) || model.DB().Where("work_id = ?", u.WorkId).Take(&stored).Error != nil || stored.SourceId != u.SourceId {
			return deny(c, u.SourceId)
		}
		// Reviewers may only recheck the saved version, never caller-provided content.
		u.SQL, u.Database, u.Kind = stored.SQL, stored.DataBase, stored.Type
	} else if !common.HasAnySourcePermission(user, u.SourceId) {
		return deny(c, u.SourceId)
	}
	if err := model.DB().Where("source_id =?", u.SourceId).First(&s).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(errors.New("无法读取数据源")))
	}
	if model.ConflictingTestSource(&s) {
		return deny(c, u.SourceId)
	}
	if recheck {
		if model.ProtectedSource(&s) {
			if !audit.CanReviewProduction(&stored, &s, user) {
				return deny(c, u.SourceId)
			}
		} else if !common.HasAnySourcePermission(user, s.SourceId) {
			return deny(c, u.SourceId)
		}
	}
	var change dbengine.Change
	if u.AutoDetect {
		if s.IsQuery == 1 {
			return deny(c, u.SourceId)
		}
		change, err = dbengine.ClassifyChange(&s, u.SQL)
		if errors.Is(err, dba.ErrMixedChange) && !u.NeedsDBAInput && !model.IsTestEnvironment(&s) {
			if !common.HasSourcePermission(user, s.SourceId, 0) || !common.HasSourcePermission(user, s.SourceId, 1) {
				return deny(c, u.SourceId)
			}
			parts, splitErr := dba.SplitMixedSQL(dbengine.For(s.DBType).Kind(), u.SQL)
			if splitErr != nil {
				return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(splitErr))
			}
			type suggestion struct {
				dbengine.Change
				SQL string `json:"sql"`
			}
			split := make([]suggestion, 0, len(parts))
			for _, part := range parts {
				detected, e := dbengine.ClassifyChange(&s, part)
				if e != nil {
					return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(e))
				}
				split = append(split, suggestion{detected, part})
			}
			return c.JSON(http.StatusOK, common.SuccessPayload(map[string]any{"split": split}))
		}
		if err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		if !common.HasSourcePermission(user, s.SourceId, change.Type) {
			return deny(c, u.SourceId)
		}
		if u.NeedsDBAInput {
			if model.TestChangeExempt(&s) {
				return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("测试数据源请填写完整 SQL 后提交并执行"))
			}
			desc, _ := api.EngineByDBType(s.DBType)
			if desc.Language != "sql" {
				return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("仅 SQL 数据源支持示例工单"))
			}
			// A template is classified, not approved for execution. Its revision must pass full review.
			return c.JSON(http.StatusOK, common.SuccessPayload(map[string]any{"change": change, "records": []engine.Record{}}))
		}
	} else if s.DBType == model.DBTypeHBase && s.Connection != nil && s.Connection.HBase != nil {
		access := s.Connection.HBase.Access
		if access == "" || !permission.NewPermissionService(model.DB()).Equal(&permission.Control{User: user, Kind: map[string]int{"ddl": 0, "admin": 0, "dml": 1}[access], SourceId: s.SourceId}) {
			return deny(c, u.SourceId)
		}
	}
	_, rule, err := factory.CheckDataSourceRuleSet(&s)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if rule == nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(errors.New("数据源规则不存在")))
	}
	wireSource, err := calls.DataSourceToAPI(&s)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	client, err := calls.Client()
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rules := engine.AuditRoleToAPI(rule)
	if recheck && stored.TxMode == 1 {
		rules.DmlTransaction = true
	}
	rep, err := client.Check(ctx, &api.CheckRequest{
		Actor:   user,
		Sql:     u.SQL,
		Schema:  u.Database,
		Source:  wireSource,
		Lang:    model.C.General.Lang,
		RuleSet: rules,
		// 申请页检测：显式声明按变更命令审核，Mongo 数据源填 find 会报「不是变更命令」
		Mode: engine.CheckModeWrite,
	})
	if rep == nil || err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(calls.CombineReplyErr(rep, err)))
	}
	if u.AutoDetect && rep.Ok && (len(rep.Records) == 0 || rep.Error != "") {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("变更审核未返回有效结果"))
	}
	// 自定义审核规则（用户配置的正则）：与引擎结果合并，error 级直接拦截
	var custom []model.CoreCustomRule
	if err := model.DB().WithContext(ctx).Where("enabled = 1").Order("id").Find(&custom).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	records := rep.Records
	hits := customrule.Review(u.SQL, custom, &s)
	if len(hits) > 0 {
		rep.Records = append(rep.Records, hits...)
		for _, h := range hits {
			if h.Level <= 1 {
				rep.Ok = false
				if rep.Error == "" {
					rep.Error = h.Error
				}
			}
		}
	}
	if !rep.Ok {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(calls.CombineReplyErr(rep, err)))
	}
	rs := make([]engine.Record, 0, len(rep.Records))
	for _, r := range rep.Records {
		if r == nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("变更审核记录不完整"))
		}
		rs = append(rs, engine.RecordFromAPI(r))
	}
	if u.AutoDetect {
		preview := model.CoreSqlOrder{ChangeSummary: change.ChangeSummary, SQL: u.SQL}
		if err := dbengine.AssessChange(&preview, &s, rules, custom, records, hits); err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		if preview.TestExempt && preview.RequiresDBAApproval {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(dbengine.ErrTestApprovalOnly))
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(map[string]any{"change": struct {
			dbengine.Change
			model.ChangeReview
		}{change, preview.ChangeReview}, "records": rs}))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(rs))
}

func FetchOrderDetailList(c yee.Context) (err error) {
	expr := new(PageSizeRef)
	if err := c.Bind(expr); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if !checkOrderPerm(c, expr.WorkId) {
		return denyOrder(c)
	}
	var record []model.CoreSqlRecord
	var count int64
	start, end := factory.Paging(expr.Page, expr.PageSize)
	model.DB().Model(&model.CoreSqlRecord{}).Where("work_id =?", expr.WorkId).Count(&count).Offset(start).Limit(end).Find(&record)
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{"record": record, "count": count}))
}

func FetchOrderDetailRollSQL(c yee.Context) (err error) {
	workId := c.QueryParam("work_id")
	if !checkOrderPerm(c, workId) {
		return denyOrder(c)
	}
	var roll []model.CoreRollback
	var count int64
	// 回滚语句有先后依赖（binlog 方案按事件逆序生成），必须按生成顺序返回与执行
	model.DB().Select("`sql`, `recovery_plan`").Model(model.CoreRollback{}).Where("work_id =?", workId).Count(&count).Order("id asc").Find(&roll)
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{"sql": roll, "count": count}))
}

func FetchMergeDDL(c yee.Context) error {
	req := new(referOrder)
	if err := c.Bind(req); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if req.SQLs != "" {
		client, err := calls.Client()
		if err != nil {
			return c.JSON(http.StatusOK, common.ERR_SOAR_ALTER_MERGE())
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rep, err := client.MergeAlterTables(ctx, &api.MergeAlterTablesRequest{Sqls: req.SQLs})
		if rep == nil || !rep.Ok {
			return c.JSON(http.StatusOK, common.ERR_SOAR_ALTER_MERGE())
		}
		return c.JSON(http.StatusOK, common.SuccessPayload(rep.Sql))
	}
	return c.JSON(http.StatusOK, common.ERR_SOAR_ALTER_MERGE())

}

func FetchSQLInfo(c yee.Context) (err error) {
	workId := c.QueryParam("work_id")
	if !checkOrderPerm(c, workId) {
		return denyOrder(c)
	}
	var sql model.CoreSqlOrder
	if err := model.DB().Where("work_id =?", workId).First(&sql).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	user := new(factory.Token).JwtParse(c).Username
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{
		"sqls":              sql.SQL,
		"order":             sql,
		"can_approve_dba":   permission.NewPermissionService(model.DB()).CanApproveDBA(user),
		"can_operate_order": audit.CanOperateOrder(&sql, user),
	}))
}

func FetchStepsProfile(c yee.Context) (err error) {
	workId := c.QueryParam("work_id")
	if !checkOrderPerm(c, workId) {
		return denyOrder(c)
	}
	var s []model.CoreWorkflowDetail
	model.DB().Where("work_id = ?", workId).Find(&s)
	return c.JSON(http.StatusOK, common.SuccessPayload(s))
}

func FetchOrderComment(c yee.Context) (err error) {
	workId := c.QueryParam("work_id")
	if !checkOrderPerm(c, workId) {
		return denyOrder(c)
	}
	websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		var msg string
		for {
			if _, err := factory.WsRequestToken(ws.Request()); err != nil {
				return
			}
			if workId != "" {
				var comment []model.CoreOrderComment
				model.DB().Model(model.CoreOrderComment{}).Where("work_id =?", workId).Find(&comment)
				err := websocket.Message.Send(ws, factory.ToJson(comment))
				if err != nil {
					c.Logger().Error(err)
					break
				}
			}
			if err := websocket.Message.Receive(ws, &msg); err != nil {
				c.Logger().Debugf("receive error: %v", err)
				break
			}
		}

	}).ServeHTTP(c.Response(), c.Request())
	return nil
}

func PostOrderComment(c yee.Context) (err error) {
	u := new(model.CoreOrderComment)
	if err := c.Bind(u); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	if u.WorkId == "" || !checkOrderPerm(c, u.WorkId) {
		return denyOrder(c)
	}
	t := new(factory.Token).JwtParse(c)
	u.Time = time.Now().Format("2006-01-02 15:04")
	u.Username = t.Username
	result := model.DB().Model(model.CoreOrderComment{}).Create(u)
	if result.Error != nil || result.RowsAffected != 1 {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("评论保存失败，请稍后重试"))
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.COMMENT_IS_POST)))
}

func FetchOrderState(c yee.Context) (err error) {
	workId := c.QueryParam("work_id")
	if !checkOrderPerm(c, workId) {
		return denyOrder(c)
	}
	websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		var msg string
		for {
			if _, err := factory.WsRequestToken(ws.Request()); err != nil {
				return
			}
			if workId != "" {
				var order model.CoreSqlOrder
				model.DB().Model(model.CoreSqlOrder{}).Select("status").Where("work_id =?", workId).First(&order)
				err := websocket.Message.Send(ws, factory.ToJson(order.Status))
				if err != nil {
					c.Logger().Error(err)
					break
				}
			}
			if err := websocket.Message.Receive(ws, &msg); err != nil {
				break
			}
		}
	}).ServeHTTP(c.Response(), c.Request())
	return nil
}

func FetchUserInfo(c yee.Context) (err error) {
	t := new(factory.Token).JwtParse(c)
	var userInfo model.CoreMember
	var sources []model.CoreDataSource
	model.DB().Select("department,username,real_name,email,login_name,sso_user_id,last_login_at").Model(model.CoreMember{}).Where("username =?", t.Username).First(&userInfo)
	model.DB().Model(model.CoreDataSource{}).Select("source_id,source").Where("source_id IN ?", permission.NewPermissionService(model.DB()).CreatePermissionList(t.Username).QuerySource).Find(&sources)
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{"user": userInfo, "source": sources}))
}
