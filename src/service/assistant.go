package service

import (
	"context"
	"time"

	"Yearning-go/src/handler/assistant"
	"github.com/cookieY/yee/logger"
)

func assistantRetention(parent context.Context) {
	run := func() {
		ctx, cancel := context.WithTimeout(parent, time.Minute)
		defer cancel()
		if assistant.CleanupExpired(ctx) != nil {
			logger.DefaultLogger.Warn("助手历史保留期清理未完成，将在下次重试")
		}
	}
	run()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-parent.Done():
			return
		case <-ticker.C:
		}
		run()
	}
}
