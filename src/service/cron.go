package service

import (
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"context"
	"fmt"
	"github.com/cookieY/yee/logger"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"time"
)

// Each job gets its own non-overlap guard. Stop waits for callbacks already running.
func runCron(ctx context.Context) {
	c := cron.New(cron.WithChain(cron.SkipIfStillRunning(cron.DefaultLogger)))
	for _, job := range []struct {
		spec string
		run  func(context.Context)
	}{
		{"* * * * *", cronTabDelayOrder}, {"* * * * *", cronTabSelfHeal}, {"* * * * *", cronTabMaskQuery},
		{"15 2 * * *", cronTabTotalTickets}, {"30 3 * * *", func(ctx context.Context) { runArchiveOnce(ctx) }},
	} {
		if _, err := c.AddFunc(job.spec, func() {
			if ctx.Err() == nil {
				job.run(ctx)
			}
		}); err != nil {
			panic(err)
		}
	}
	c.Start()
	<-ctx.Done()
	<-c.Stop().Done()
}

// Enqueue only; the durable queue owns all actual dispatch and concurrency limits.
func cronTabDelayOrder(ctx context.Context) {
	var orders []model.CoreSqlOrder
	now := time.Now().Format("2006-01-02 15:04")
	// delay 为 'YYYY-MM-DD HH:MM' 到点即执行；delay='manual' 是人工执行、
	// 'handled' 是人工处理模式（DBA 自行处理），都必须排除
	model.DB().WithContext(ctx).Model(model.CoreSqlOrder{}).
		Where("queue_state = '' AND `status` =? AND needs_dba_input = false AND `delay` != '' AND `delay` != 'none' AND `delay` != 'manual' AND `delay` != 'handled' AND `delay` <= ?", model.OrderStatusWaiting, now).
		Order("delay, id").Limit(128).Find(&orders)
	for _, o := range orders {
		if ctx.Err() != nil {
			return
		}
		if err := audit.QueueOrder(&o, "DelayScheduler", 0, "", model.OrderStatusWaiting); err != nil {
			slog.Error("scheduled_order_enqueue_failed", "order_id", o.WorkId)
		}
	}
}

// cronTabSelfHeal 仅由主实例处理超时的执行中工单，gh-ost 由远端日志对账。
// 标为失败不代表未写入，重试前仍须检查执行证据。
func cronTabSelfHeal(ctx context.Context) {
	hours := model.C.General.SelfHealHours
	if hours <= 0 {
		return
	}
	cutoff := time.Now().Add(-time.Duration(hours) * time.Hour).Format("2006-01-02 15:04")
	var orders []model.CoreSqlOrder
	// 只取所需列:整行会拖出 SQL/OSCInfo 等 longtext 大列
	model.DB().WithContext(ctx).Model(model.CoreSqlOrder{}).Select("work_id", "status", "execute_time").
		Where("`status` =? AND ddl_method != ? AND `execute_time` != '' AND `execute_time` <= ?", model.OrderStatusExecuting, model.DDLMethodGhost, cutoff).
		Find(&orders)
	for _, o := range orders {
		if ctx.Err() != nil {
			return
		}
		if audit.IsOSCRunning(o.WorkId) {
			continue // 长时 OSC 在本进程正常执行中，豁免
		}
		changed := false
		err := model.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			res := tx.Model(&model.CoreSqlOrder{}).Where("work_id =? AND `status` =?", o.WorkId, model.OrderStatusExecuting).Update("status", model.OrderStatusFailed)
			if res.Error != nil || res.RowsAffected != 1 {
				return res.Error
			}
			changed = true
			return tx.Create(&model.CoreWorkflowDetail{WorkId: o.WorkId, Username: "SelfHealScheduler", Time: time.Now().Format("2006-01-02 15:04"), Action: fmt.Sprintf(i18n.DefaultLang.Load(i18n.ORDER_SELF_HEAL_MESSAGE), hours)}).Error
		})
		if err != nil {
			slog.Error("self_heal_failed", "order_id", o.WorkId)
			continue
		}
		if !changed {
			continue
		}
		logger.DefaultLogger.Errorf("工单 %s 执行超过 %d 小时仍为「执行中」，已自愈置为失败（进程可能崩溃过）", o.WorkId, hours)
	}
}

func cronTabMaskQuery(ctx context.Context) {
	var queryOrder []model.CoreQueryOrder
	model.DB().WithContext(ctx).Model(model.CoreQueryOrder{}).Where("`status` =?", 2).Find(&queryOrder)
	for _, i := range queryOrder {
		if ctx.Err() != nil {
			return
		}
		if factory.TimeDifference(i.ApprovalTime) {
			model.DB().WithContext(ctx).Model(model.CoreQueryOrder{}).Where("work_id =?", i.WorkId).Updates(&model.CoreQueryOrder{Status: 3})
		}
	}
}

func cronTabTotalTickets(ctx context.Context) {
	if err := saveYesterdayTickets(model.DB().WithContext(ctx), time.Now()); err != nil {
		slog.Error("daily_ticket_summary_failed", "error", err)
	}
}

func saveYesterdayTickets(db *gorm.DB, now time.Time) error {
	// Order timestamps are local, minute-precision strings. Calendar days can be 23 or 25 hours.
	start, end := now.AddDate(0, 0, -1).Format(time.DateOnly), now.Format(time.DateOnly)
	day := model.CoreTotalTickets{Date: start}
	return db.Transaction(func(tx *gorm.DB) error {
		const window = "date >= ? AND date < ?"
		if err := tx.Model(&model.CoreSqlOrder{}).Where(window, start, end).Count(&day.TotalOrder).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.CoreQueryOrder{}).Where(window, start, end).Count(&day.TotalQuery).Error; err != nil {
			return err
		}
		// The primary runs a single non-overlapping job. Reuse the newest point on retries.
		var existing model.CoreTotalTickets
		found := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("date = ?", day.Date).Order("id DESC").Limit(1).Find(&existing)
		if found.Error != nil {
			return found.Error
		}
		if found.RowsAffected == 0 {
			return tx.Create(&day).Error
		}
		return tx.Model(&existing).Select("total_order", "total_query").Updates(day).Error
	})
}

func reconcileOSC(parent context.Context) {
	for {
		ctx, cancel := context.WithTimeout(parent, 45*time.Second)
		if err := audit.ReconcileOSC(ctx); err != nil {
			slog.Error("osc_reconcile_failed")
		}
		cancel()
		select {
		case <-parent.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}
