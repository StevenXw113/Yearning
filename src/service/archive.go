package service

import (
	"fmt"
	"strings"
	"time"

	"Yearning-go/src/model"

	"context"
	"github.com/cookieY/yee/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 历史数据归档（设计评审批次 4）：orders/records/rollbacks/comments/
// workflow_details/query_records 无限增长会让列表与统计渐慢。
// 策略：每日 cron 把「终态且创建早于 ArchiveDays 天」的工单连同全部明细、
// 以及早于 ArchiveDays 天的查询审计日志，迁移到同构 *_archive 表。
//
// 安全设计：
//   - 终态白名单 0 驳回 / 1 完成 / 4 失败 / 6 撤销——2 审核 / 3 执行 / 5 等待
//     绝不触碰（gh-ost 后台收尾也在 3）；
//   - 工单归档逐单独立事务（五表同进同出），中途崩溃不留撕裂；
//   - INSERT IGNORE INTO archive (列名) SELECT 列名：work_id 已归档过就跳过插入、
//     只删原表——重跑收敛（幂等），不会因历史残留死循环失败；
//     DELETE 删除的行必然已在归档表（本轮插入或此前已归档）；
//   - 每轮上限 archiveBatchLimit 单：首轮开启归档不会一口气搬几十万行锁库，
//     没搬完次日继续；
//   - date/time 为固定格式字符串（"2006-01-02 15:04"），字典序即时间序，
//     字符串比较可靠（datetime 迁移牵动全链路，单独评估）。

// archiveBatchLimit 每轮归档的工单数上限 / 查询日志每批行数。
const archiveBatchLimit = 200

// archiveQueryBatch 查询日志归档的每批行数（大 DELETE/INSERT 分段执行防长事务）。
const archiveQueryBatch = 5000

// archiveOrderTables 工单归档涉及的全部表对（原表 → 归档表）。
var archiveOrderTables = []struct {
	from, to string
	row      any
}{
	{"core_sql_orders", "core_sql_orders_archive", &model.CoreSqlOrder{}},
	{"core_sql_records", "core_sql_records_archive", &model.CoreSqlRecord{}},
	{"core_rollbacks", "core_rollbacks_archive", &model.CoreRollback{}},
	{"core_order_comments", "core_order_comments_archive", &model.CoreOrderComment{}},
	{"core_workflow_details", "core_workflow_details_archive", &model.CoreWorkflowDetail{}},
}

// RunArchiveOnce 执行一轮归档，返回归档的工单数与查询日志行数。导出供测试。
func RunArchiveOnce() (orders int, queryRecords int64) {
	return runArchiveOnce(context.Background())
}
func runArchiveOnce(ctx context.Context) (orders int, queryRecords int64) {
	days := model.C.General.ArchiveDays
	if days <= 0 {
		return 0, 0
	}
	cutoff := time.Now().AddDate(0, 0, -days).Format("2006-01-02 15:04")

	orders = archiveOrders(ctx, cutoff)
	queryRecords = archiveQueryRecords(ctx, cutoff)
	if orders > 0 || queryRecords > 0 {
		logger.DefaultLogger.Infof("归档完成：工单 %d 单（含明细），查询日志 %d 行（阈值 %d 天）", orders, queryRecords, days)
	}
	return orders, queryRecords
}

// Selection is only a hint: retry can requeue a failed order before we lock it.
func archivableOrders(db *gorm.DB, cutoff string) *gorm.DB {
	return db.Model(&model.CoreSqlOrder{}).
		Where("`status` IN ? AND `date` <= ?", model.OrderTerminalStatuses, cutoff).
		Where(model.NoActiveBatch).Where("queue_state NOT IN ?", model.OrderProtectedQueueStates)
}

// archiveOrders 归档终态工单及其全部明细，返回本轮归档的单数。
func archiveOrders(ctx context.Context, cutoff string) int {
	var ids []string
	err := archivableOrders(model.DB().WithContext(ctx), cutoff).
		Order("id asc").Limit(archiveBatchLimit).
		Pluck("work_id", &ids).Error
	if err != nil {
		logger.DefaultLogger.Errorf("读取归档候选工单失败: %v", err)
		return 0
	}
	if len(ids) == 0 {
		return 0
	}

	moved := 0
	for _, wid := range ids {
		if ctx.Err() != nil {
			break
		}
		archived, err := archiveOneOrder(ctx, wid, cutoff)
		if err != nil {
			logger.DefaultLogger.Errorf("归档工单 %s 失败（跳过，下轮重试）: %v", wid, err)
			continue
		}
		if archived {
			moved++
		}
	}
	return moved
}

// archiveColumnList uses model column names, so new and upgraded tables can have
// different physical column order without changing the copied values.
func archiveColumnList(db *gorm.DB, row any) (string, error) {
	statement := &gorm.Statement{DB: db}
	if err := statement.Parse(row); err != nil {
		return "", err
	}
	columns := make([]string, len(statement.Schema.DBNames))
	for i, name := range statement.Schema.DBNames {
		columns[i] = statement.Quote(name)
	}
	return strings.Join(columns, ","), nil
}

// archiveOneOrder 单工单归档：五表 insert-ignore-select + delete 同一事务。
// 任一步失败整体回滚——要么全在原表、要么全部收进归档表。
func archiveOneOrder(ctx context.Context, workId, cutoff string) (bool, error) {
	var archived bool
	err := model.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current model.CoreSqlOrder
		lock := archivableOrders(tx, cutoff).Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").Where("work_id = ?", workId).Limit(1).Find(&current)
		if lock.Error != nil || lock.RowsAffected == 0 {
			return lock.Error
		}
		for _, t := range archiveOrderTables {
			columns, err := archiveColumnList(tx, t.row)
			if err != nil {
				return fmt.Errorf("归档 %s 列清单: %w", t.from, err)
			}
			// IGNORE：该 work_id 曾归档过（人工恢复等边缘场景）时跳过插入、
			// 只删原表，保证重跑收敛
			if err := tx.Exec("INSERT IGNORE INTO `"+t.to+"` ("+columns+") SELECT "+columns+" FROM `"+t.from+"` WHERE work_id = ?", workId).Error; err != nil {
				return fmt.Errorf("迁移 %s: %w", t.from, err)
			}
			if err := tx.Exec("DELETE FROM `"+t.from+"` WHERE work_id = ?", workId).Error; err != nil {
				return fmt.Errorf("删除 %s: %w", t.from, err)
			}
		}
		archived = true
		return nil
	})
	return archived && err == nil, err
}

// archiveQueryRecords 归档过期查询审计日志（与工单无关的独立日志表）。
// 锁定同一批 ID，在事务内复制、删除；旧版本留下的重复记录也会清理。
func archiveQueryRecords(ctx context.Context, cutoff string) int64 {
	columns, err := archiveColumnList(model.DB().WithContext(ctx), &model.CoreQueryRecord{})
	if err != nil {
		logger.DefaultLogger.Errorf("归档查询日志列清单失败: %v", err)
		return 0
	}
	var total int64
	for i := 0; i < 1000 && ctx.Err() == nil; i++ { // 硬上限防意外死循环（1000 批 = 500 万行/天，足够）
		var moved int64
		err := model.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var ids []uint
			if err := tx.Model(&model.CoreQueryRecord{}).Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("`time` <= ?", cutoff).Order("id").Limit(archiveQueryBatch).Pluck("id", &ids).Error; err != nil {
				return err
			}
			if len(ids) == 0 {
				return nil
			}
			if err := tx.Exec("INSERT IGNORE INTO `core_query_records_archive` ("+columns+") SELECT "+columns+" FROM `core_query_records` WHERE id IN ?", ids).Error; err != nil {
				return err
			}
			del := tx.Where("id IN ?", ids).Delete(&model.CoreQueryRecord{})
			moved = del.RowsAffected
			return del.Error
		})
		if err != nil {
			logger.DefaultLogger.Errorf("归档查询日志失败（第 %d 批后停止）: %v", i, err)
			break
		}
		total += moved
		if moved == 0 {
			break
		}
	}
	return total
}
