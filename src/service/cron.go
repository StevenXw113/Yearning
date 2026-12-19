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

// cronTabSelfHeal 执行中(status=3)工单的僵尸自愈：进程崩溃会留下永远「执行中」
// 的工单（既不能重试也不能标记），超过 SelfHealHours 小时即置为失败并留痕，
// 让 DBA 可见、可用重试/跳过通道接管。
//
// 安全前提：
//   - 单实例互斥（instancelock）保证本进程是唯一主实例——没有它，本 cron 会
//     把其他实例正在执行的工单误杀；
//   - gh-ost 工单由持久任务日志对账，全部排除；本地轮询句柄不能证明远端存活；
//   - 状态迁移带 status=3 守卫：与收尾竞态时（刚好跑完）最多漏一次自愈，不会误改。
//
// SelfHealHours=0 关闭（默认 6 小时）。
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
	var totalOrder int64
	var totalQuery int64
	model.DB().WithContext(ctx).Model(model.CoreSqlOrder{}).Where("DATE(date) = CURDATE() - INTERVAL 1 DAY").Count(&totalOrder)
	model.DB().WithContext(ctx).Model(model.CoreQueryOrder{}).Where("DATE(date) = CURDATE() - INTERVAL 1 DAY").Count(&totalQuery)
	model.DB().WithContext(ctx).Model(model.CoreTotalTickets{}).Create(&model.CoreTotalTickets{TotalOrder: totalOrder, TotalQuery: totalQuery, Date: time.Now().Format("2006-01-02")})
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
