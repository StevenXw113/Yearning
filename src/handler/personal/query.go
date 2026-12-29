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

package personal

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/metrics"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/pusher"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"context"
	"engine/rediscommand"
	"errors"
	"fmt"
	"github.com/cookieY/yee"
	"github.com/golang-jwt/jwt/v5"
	"github.com/vmihailenco/msgpack/v5"
	"golang.org/x/net/websocket"
	"gorm.io/gorm"
	"log/slog"
	"net/http"
	"net/url"
	"time"
)

type queryResults struct {
	ScanPage  bool     `msgpack:"scan_page"`
	Cursor    string   `msgpack:"cursor"`
	HasMore   bool     `msgpack:"has_more"`
	Truncated bool     `msgpack:"truncated"`
	Export    bool     `msgpack:"export"`
	Error     string   `msgpack:"error"`
	Results   []*Query `msgpack:"results"`
	QueryTime int      `msgpack:"query_time"`
	Status    bool     `msgpack:"status"`
	HeartBeat string   `msgpack:"heartbeat"`
	IsOnly    bool     `msgpack:"is_only"`
	// Audit 查询侧规则命中的提示：不影响结果，前端以提示形式展示。
	// 命中拦截级规则时走 Error，这里只承载 warn / observe。
	Audit string `msgpack:"audit"`
}

type queryArgs struct {
	SourceId string `json:"source_id"`
}

func boolToUint(flag bool) uint {
	if flag {
		return 1
	}
	return 0
}

// The test audit path also inserts its first record in the caller's transaction.
func insertQueryOrder(tx *gorm.DB, order *model.CoreQueryOrder) error {
	result := tx.Create(order)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 || order.ID == 0 {
		return errors.New("query order was not created")
	}
	order.WorkId = factory.OrderNo(order.ID, 0)
	result = tx.Model(order).Update("work_id", order.WorkId)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("query order number was not saved")
	}
	return nil
}

func createQueryOrder(db *gorm.DB, order *model.CoreQueryOrder) error {
	return db.Transaction(func(tx *gorm.DB) error { return insertQueryOrder(tx, order) })
}

func ReferQueryOrder(c yee.Context, user *factory.Token) (err error) {
	var t model.CoreQueryOrder
	d := new(common.QueryOrder)
	if err = c.Bind(d); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	other := model.GloOther.Load()
	var principal model.CoreDataSource
	if d.SourceId != "" || other.Query {
		if d.SourceId == "" || !queryMetadataPermitted(c, d.SourceId) || model.DB().Where("source_id = ?", d.SourceId).First(&principal).Error != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("无权查询该数据源"))
		}
		if model.TestChangeExempt(&principal) {
			return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage("测试数据源无需申请，请直接查询"))
		}
	}
	// Test sources never require a session. Only administrators can start a non-test session.
	if !permission.IsSuperUser(user.Username) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("仅系统管理员可申请非测试查询"))
	}
	if !other.Export {
		d.Export = 0
	}
	db := model.DB().WithContext(c.Request().Context())
	failed := func() error {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_QUERY_ORDER_SAVE)))
	}
	if !other.Query {
		o := model.CoreQueryOrder{
			Username:     user.Username,
			Date:         time.Now().Format("2006-01-02 15:04"),
			Export:       boolToUint(other.Export),
			Status:       2,
			RealName:     user.RealName,
			Text:         i18n.DefaultLang.Load(i18n.INFO_QUERY_AUDIT_DISABLED),
			Assigned:     user.Username,
			ApprovalTime: time.Now().Format("2006-01-02 15:04"),
		}
		if err := createQueryOrder(db, &o); err != nil {
			return failed()
		}
		return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_QUERY_AUDIT_DISABLED)))
	}

	// 仅对待审核申请去重，已批准的查询权限不阻止再次申请。
	if err := db.Model(model.CoreQueryOrder{}).Where("username =? and status =?", user.Username, 1).First(&t).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		// 空负责人会导致工单无法在审批列表中显示。
		assigned := principal.Principal
		if assigned == user.Username || !permission.IsSuperUser(assigned) {
			names, err := permission.NewPermissionService(model.DB()).Candidates(permission.SystemAdmin)
			assigned = ""
			for _, name := range names {
				if name != user.Username {
					assigned = name
					break
				}
			}
			if err != nil || assigned == "" {
				return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("没有可独立审批的有效系统管理员，请联系管理员"))
			}
		}
		o := model.CoreQueryOrder{
			Username: user.Username,
			Date:     time.Now().Format("2006-01-02 15:04"),
			Text:     d.Text,
			Export:   d.Export,
			Status:   1,
			SourceId: d.SourceId,
			Assigned: assigned,
			RealName: user.RealName,
		}
		if err := createQueryOrder(db, &o); err != nil {
			return failed()
		}
		pusher.NewMessagePusher(o.WorkId).Query().QueryBuild(pusher.SummitStatus).Push()
		return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_CREATE)))
	} else if err != nil {
		return failed()
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_DUP)))
}

func FetchQueryDatabaseInfo(c yee.Context) (err error) {
	var u model.CoreDataSource

	resultSource := model.DB().Where("source_id =?", c.QueryParam("source_id")).First(&u)
	if resultSource.Error != nil || !queryMetadataPermitted(c, u.SourceId) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(querySourceDeniedMessage(u.DBType)))
	}

	list, err := dbengine.For(u.DBType).QueryTreeDatabases(c.Request().Context(), &u)
	if err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(list))
}

// FetchRedisKeyDetail 查询页右键「查看数据」用：返回该键的类型与应执行的那条只读命令。
// 与 WS 执行同一套查询工单鉴权——这里能拿到命令建议，但真正执行仍要过 WS 的只读白名单。
func FetchRedisKeyDetail(c yee.Context) (err error) {
	user := new(factory.Token).JwtParse(c).Username
	sourceId := c.QueryParam("source_id")
	key := c.QueryParam("key")
	if sourceId == "" || key == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
	var u model.CoreDataSource
	if model.DB().Where("source_id =?", sourceId).First(&u).Error != nil || u.SourceId == "" || !dbengine.For(u.DBType).Policy().KeyDetail {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
	if _, ok := permitSourceQueryOrder(user, &u); !ok {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("无权访问该 Redis 数据源"))
	}
	db, dbErr := rediscommand.ParseDB(c.QueryParam("schema"))
	if dbErr != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(dbErr))
	}
	detail, derr := RedisKeyDetail(&u, db, key)
	if derr != nil {
		c.Logger().Error(derr.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(derr))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(detail))
}

func FetchQueryTableInfo(c yee.Context) (err error) {

	t := c.QueryParam("schema")
	// todo source改方法 不然中文无法识别
	source := c.QueryParam("source_id")
	unescape, _ := url.QueryUnescape(source)

	var u model.CoreDataSource

	resultSource := model.DB().Where("source_id =?", unescape).First(&u)
	if resultSource.Error != nil || !queryMetadataPermitted(c, u.SourceId) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(querySourceDeniedMessage(u.DBType)))
	}

	list, err := dbengine.For(u.DBType).QueryTreeCollections(c.Request().Context(), &u, t)
	if err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{"table": list}))

}

func SocketQueryResults(c yee.Context) (err error) {
	args := new(queryArgs)
	if err = c.Bind(args); err != nil {
		return
	}
	websocket.Handler(func(ws *websocket.Conn) {
		defer ws.Close()
		token, err := factory.WsRequestToken(ws.Request())
		if err != nil || token == nil || !token.Valid {
			return
		}
		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			return
		}
		user, ok := claims["name"].(string)
		if !ok || user == "" {
			return
		}
		ctx, cancel := context.WithCancel(ws.Request().Context())
		defer cancel()
		ws.MaxPayloadBytes = 1 << 20
		messages := make(chan []byte, 1)
		go func() {
			defer cancel()
			defer ws.Close()
			defer close(messages)
			for {
				var payload []byte
				if err := websocket.Message.Receive(ws, &payload); err != nil {
					return
				}
				select {
				case messages <- payload:
				case <-ctx.Done():
					return
				default:
					return // One pending message bounds slow/overproducing clients.
				}
			}
		}()
		send := func(rep queryResults) bool {
			_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			return websocket.Message.Send(ws, factory.ToMsg(rep)) == nil
		}
		for {
			var b []byte
			select {
			case <-ctx.Done():
				return
			case payload, open := <-messages:
				if !open {
					return
				}
				b = payload
			}
			if string(b) == "ping" {
				if !send(queryResults{HeartBeat: common.Pong, IsOnly: model.GloOther.Load().Query}) {
					return
				}
				continue
			}
			// 长连接可能跨过令牌有效期，每条查询都重新验证签名和有效期。
			currentToken, err := factory.WsRequestToken(ws.Request())
			if err != nil || currentToken == nil || !currentToken.Valid {
				return
			}
			currentClaims, ok := currentToken.Claims.(jwt.MapClaims)
			if !ok {
				return
			}
			currentUser, ok := currentClaims["name"].(string)
			if !ok || currentUser != user {
				return
			}
			msg := new(QueryDeal)
			if err := msgpack.Unmarshal(b, &msg.Ref); err != nil {
				return
			}
			var source model.CoreDataSource
			if err := model.DB().Where("source_id =?", args.SourceId).First(&source).Error; err != nil {
				if !send(queryResults{Error: "数据源不存在或已删除"}) {
					return
				}
				continue
			}
			d, ok := permitSourceQueryOrder(user, &source)
			if !ok {
				if !send(queryResults{Status: true}) {
					return
				}
				continue
			}
			clock := time.Now()
			result, runErr := readThroughEngine(ctx, &source, user, msg.Ref.Schema, msg.Ref.Sql)
			cost := int(time.Since(clock).Milliseconds())
			audit := ""
			if result != nil {
				audit = result.Audit
			}
			if runErr != nil {
				if auditErr := saveQueryRecord(d, msg.Ref.Sql, source.Source, msg.Ref.Schema, cost, runErr.Error()); auditErr != nil {
					runErr = fmt.Errorf("%v；%w", runErr, auditErr)
				}
				recordQueryExecution(source.DBType, clock, runErr)
				if !send(queryResults{Error: runErr.Error(), Audit: audit}) {
					return
				}
				continue
			}
			if err := saveQueryRecord(d, msg.Ref.Sql, source.Source, msg.Ref.Schema, cost, audit); err != nil {
				if !send(queryResults{Error: err.Error()}) {
					return
				}
				continue
			}
			recordQueryExecution(source.DBType, clock, nil)
			if !send(queryResults{Export: d.Export == 1, Results: result.Results, QueryTime: cost, Audit: audit, ScanPage: result.ScanPage, Cursor: result.Cursor, HasMore: result.HasMore, Truncated: result.Truncated}) {
				return
			}
		}
	}).ServeHTTP(c.Response(), c.Request())
	return nil
}

func UndoQueryOrder(c yee.Context) (err error) {
	user := new(factory.Token).JwtParse(c)
	model.DB().Model(model.CoreQueryOrder{}).Where("username =?", user.Username).Updates(map[string]interface{}{"status": 3})
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_END)))
}

// permitQueryOrder 取当前用户已通过的查询申请（status=2）。
// 申请超期时顺手置为已结束并返回 false；SQL 与 MongoDB 两条查询路径共用。
func permitQueryOrder(user string) (model.CoreQueryOrder, bool) {
	var d model.CoreQueryOrder
	if user == "" {
		return d, false
	}
	if err := model.DB().Where("username =? AND status =?", user, 2).Last(&d).Error; err != nil {
		return d, false
	}
	if factory.TimeDifference(d.ApprovalTime) {
		model.DB().Model(model.CoreQueryOrder{}).Where("work_id = ? AND username = ? AND status = ?", d.WorkId, user, 2).Updates(&model.CoreQueryOrder{Status: 3})
		return d, false
	}
	return d, true
}

func querySourceDeniedMessage(kind int) string {
	switch kind {
	case model.DBTypeRedis:
		return "无权访问该 Redis 数据源"
	case model.DBTypePostgreSQL:
		return "无权访问该 PostgreSQL 数据源"
	default:
		return "无权访问该数据源"
	}
}

func queryMetadataPermitted(c yee.Context, sourceID string) bool {
	user := new(factory.Token).JwtParse(c).Username
	return user != "" && sourceID != "" && permission.NewPermissionService(model.DB()).Equal(&permission.Control{
		User: user, Kind: vars.QUERY, SourceId: sourceID,
	})
}

// Every command on an open websocket must still belong to its current approval
// and source grant; approvals can change while a connection stays open.
func permitSourceQueryOrder(user string, source *model.CoreDataSource) (model.CoreQueryOrder, bool) {
	if source == nil || !permission.NewPermissionService(model.DB()).Equal(&permission.Control{User: user, Kind: vars.QUERY, SourceId: source.SourceId}) {
		return model.CoreQueryOrder{}, false
	}
	if model.TestChangeExempt(source) {
		// A completed audit envelope is not an approved query session. It cannot
		// authorize another source or replace the user's active production order.
		return model.CoreQueryOrder{Status: 3, Username: user, AuditSourcePK: source.ID, SourceId: source.SourceId, Export: boolToUint(model.GloOther.Load().Export && permission.NewPermissionService(model.DB()).HasRole(user, permission.SystemAdmin)), Text: "测试数据源直接查询"}, true
	}
	d, ok := permitQueryOrder(user)
	if d.Export == 1 && (!model.GloOther.Load().Export || !permission.IsSuperUser(user)) {
		d.Export = 0
	}
	if !ok || model.GloOther.Load().Query && d.SourceId != source.SourceId {
		return model.CoreQueryOrder{}, false
	}
	// An auto-approved session can switch sources. Audit the actual source per query.
	d.AuditSourcePK = source.ID
	return d, true
}

// saveQueryRecord 落一条查询审计记录。同步写：异步时进程异常退出会丢掉这条日志，
// 而查询日志本身就是审计依据，单行插入的开销可以忽略。
// audit 是查询侧规则审核的命中说明。
func saveQueryRecord(d model.CoreQueryOrder, sql, source, schema string, cost int, audit string) error {
	record := &model.CoreQueryRecord{
		AuditSourcePK: d.AuditSourcePK,
		SQL:           sql,
		ExTime:        cost,
		Time:          time.Now().Format("2006-01-02 15:04"),
		Source:        source,
		Schema:        schema,
		Audit:         audit,
	}
	var err error
	if d.Status == 3 && d.WorkId == "" && d.Username != "" && d.SourceId != "" {
		// Keep ownership and query history together without generating a review task.
		err = model.DB().Transaction(func(tx *gorm.DB) error {
			d.Date = record.Time
			if err := insertQueryOrder(tx, &d); err != nil {
				return err
			}
			record.WorkId = d.WorkId
			return tx.Create(record).Error
		})
	} else {
		record.WorkId = d.WorkId
		err = model.DB().Create(record).Error
	}
	if err != nil {
		metrics.QueryAuditFailuresTotal.Inc()
		slog.Error("query audit persistence failed", "event", "query_audit_persist_failed", "work_id", d.WorkId)
		return errors.New("查询审计保存失败，结果未返回，请联系管理员")
	}
	return nil
}
