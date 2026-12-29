package common

import (
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"slices"
	"sort"
	"strings"

	"gorm.io/gorm"
)

// IsOrderRelated 判断用户是否与工单相关：提交人、当前审批人之一，或审批链上的历史审批人之一。
// 工单不存在时返回 false，避免通过响应差异枚举工单号；系统管理员与任何工单都相关。
func IsOrderRelated(workId, user string) bool {
	var o model.CoreSqlOrder
	if err := model.DB().Model(model.CoreSqlOrder{}).
		Select("username,assigned,relevant").
		Where("work_id =?", workId).First(&o).Error; err != nil {
		return false
	}
	// 系统管理员拥有所有权限，可操作任意工单
	if o.Username == user {
		return true
	}
	p := permission.NewPermissionService(model.DB())
	if p.HasRole(user, permission.SystemAdmin) {
		return true
	}
	if !p.HasRole(user, permission.Approver) {
		return false
	}
	for _, auditor := range strings.Split(o.Assigned, ",") {
		if strings.TrimSpace(auditor) == user {
			return true
		}
	}
	var relevant []string
	if o.Relevant != nil {
		_ = o.Relevant.UnmarshalToJSON(&relevant)
	}
	for _, r := range relevant {
		if r == user {
			return true
		}
	}
	return false
}

// CanViewOrder grants reviewers read access without adding execution rights.
func CanViewOrder(workId, user string) bool {
	return IsOrderRelated(workId, user)
}

// HasSourcePermission 判断用户对数据源是否具备指定类型（vars.DDL/DML/QUERY）的权限
func HasSourcePermission(user, sourceId string, kind int) bool {
	return permission.NewPermissionService(model.DB()).Equal(&permission.Control{User: user, Kind: kind, SourceId: sourceId})
}

// HasAnySourcePermission 判断用户对数据源是否具备任意一种权限，用于查看库表结构等低敏操作
func HasAnySourcePermission(user, sourceId string) bool {
	for _, kind := range []int{vars.DDL, vars.DML, vars.QUERY} {
		if HasSourcePermission(user, sourceId, kind) {
			return true
		}
	}
	return false
}

// GroupedOrderPage 按「项目(批次)」分页的工单列表，供我的工单 / 工单审核 / 记录三处列表共用：
// 普通工单一单一组，项目级工单整批一组；同一批次的子工单必然落在同一页，
// 否则前端按 batch_id 聚合时会在两页里各显示一组项目。
// 本页各批次的全部子工单会一并查出（因此返回行数可能多于每页条数），前端聚合即得完整项目。
// 筛选条件只决定「哪些项目进本页」，项目内的子工单一律给全。
// 分组键是提交时写入的物化列 group_key（普通工单=工单号、批次工单=批次号，
// 历史行由 UpdateData 启动迁移回填），建有索引；别退回 IF(batch_id=”,id,batch_id)
// 表达式分组——表达式无法走索引，工单量上来后每条列表请求都是全表扫+临时表。
func GroupedOrderPage(p *PageList[[]model.CoreSqlOrder], fields string, scopes ...func(*gorm.DB) *gorm.DB) {
	if p.Expr.RiskLevel > 0 {
		scopes = append(scopes, func(db *gorm.DB) *gorm.DB { return db.Where("risk_level = ?", p.Expr.RiskLevel) })
	}
	if p.Expr.ChangeEngine != "" {
		scopes = append(scopes, func(db *gorm.DB) *gorm.DB { return db.Where("change_engine = ?", p.Expr.ChangeEngine) })
	}
	pageSize := p.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	offset := (p.Current - 1) * pageSize
	if offset < 0 {
		offset = 0
	}
	_ = model.DB().Model(model.CoreSqlOrder{}).
		Select("COUNT(DISTINCT group_key)").Scopes(scopes...).Row().Scan(&p.Page)

	// 别名排序：待审批的项目排前面，与列表默认排序保持一致
	var groups []struct {
		Mid     int64
		Bid     string // MIN(batch_id)：同组 batch_id 相同，用聚合以兼容 ONLY_FULL_GROUP_BY
		Pending int
	}
	model.DB().Model(model.CoreSqlOrder{}).
		Select("MIN(id) AS mid, MIN(batch_id) AS bid, MAX(`status` = 2) AS pending").
		Scopes(scopes...).Group("group_key").Order("pending DESC, mid DESC").
		Offset(offset).Limit(pageSize).Scan(&groups)

	p.Data = nil
	if len(groups) == 0 {
		return
	}
	mids := make([]int64, 0, len(groups))
	bids := make([]string, 0, len(groups))
	for _, g := range groups {
		mids = append(mids, g.Mid)
		if g.Bid != "" {
			bids = append(bids, g.Bid)
		}
	}
	q := model.DB().Model(model.CoreSqlOrder{}).Select(fields).Where("id IN ?", mids)
	if len(bids) > 0 {
		q = q.Or("batch_id IN ?", bids)
	}
	// 列表固定排序：待审批优先，再按提交时间倒序
	q.Order("(status = 2) DESC, date DESC").Find(&p.Data)
	p.Data = groupBatchRows(p.Data)
}

// groupBatchRows 把同一批次(batch_id)的子工单收拢到该批次首次出现的位置，并按 id 升序排列
// （创建顺序即「项目号-1、-2、-3…」）。列表的排序是「待审优先 + 时间」，会把同一项目的子工单
// 打散（-2 排到 -1 前面），而项目级工单在界面上是一个整体，必须严格按序号排列。
// 普通工单保持原有顺序与位置。
func groupBatchRows(rows []model.CoreSqlOrder) []model.CoreSqlOrder {
	grouped := map[string][]model.CoreSqlOrder{}
	for _, r := range rows {
		if r.BatchId != "" {
			grouped[r.BatchId] = append(grouped[r.BatchId], r)
		}
	}
	seen := map[string]bool{}
	out := make([]model.CoreSqlOrder, 0, len(rows))
	for _, r := range rows {
		if r.BatchId == "" {
			out = append(out, r)
			continue
		}
		if seen[r.BatchId] {
			continue
		}
		seen[r.BatchId] = true
		g := grouped[r.BatchId]
		sort.Slice(g, func(i, j int) bool { return g[i].ID < g[j].ID })
		out = append(out, g...)
	}
	return out
}

// MarkExecutionControls is a list hint, not authorization. The action handler
// rechecks the actual source and current role before touching the queue.
func MarkExecutionControls(rows []model.CoreSqlOrder, user string, roles []string) {
	admin := slices.Contains(roles, permission.SystemAdmin)
	developer := slices.Contains(roles, permission.Developer)
	for i := range rows {
		row := &rows[i]
		row.CanManageExecution = admin || (developer && row.TestExempt && row.Username == user)
	}
}
