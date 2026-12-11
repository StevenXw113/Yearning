package sourceconn

import (
	"context"
	"errors"
	"log/slog"
	"time"

	gormlogger "gorm.io/gorm/logger"
)

// SQL and driver errors can contain credentials and user data, including literal
// values in raw SQL. Keep diagnostics without ever evaluating GORM's SQL formatter.
type safeGormLogger struct {
	log   *slog.Logger
	level gormlogger.LogLevel
}

func newSafeGormLogger() gormlogger.Interface {
	return safeGormLogger{log: slog.Default(), level: gormlogger.Warn}
}

func (l safeGormLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	l.level = level
	return l
}

func (l safeGormLogger) Info(ctx context.Context, _ string, _ ...interface{}) {
	if l.level >= gormlogger.Info {
		l.log.InfoContext(ctx, "database_event")
	}
}

func (l safeGormLogger) Warn(ctx context.Context, _ string, _ ...interface{}) {
	if l.level >= gormlogger.Warn {
		l.log.WarnContext(ctx, "database_warning")
	}
}

func (l safeGormLogger) Error(ctx context.Context, _ string, _ ...interface{}) {
	if l.level >= gormlogger.Error {
		l.log.ErrorContext(ctx, "database_error")
	}
}

func (l safeGormLogger) Trace(ctx context.Context, begin time.Time, _ func() (string, int64), err error) {
	elapsed := time.Since(begin)
	switch {
	case l.level <= gormlogger.Silent:
		return
	case err != nil && !errors.Is(err, gormlogger.ErrRecordNotFound) && l.level >= gormlogger.Error:
		l.log.ErrorContext(ctx, "database_operation_failed", "duration_ms", elapsed.Milliseconds())
	case elapsed > 200*time.Millisecond && l.level >= gormlogger.Warn:
		l.log.WarnContext(ctx, "database_operation_slow", "duration_ms", elapsed.Milliseconds())
	case l.level >= gormlogger.Info:
		l.log.InfoContext(ctx, "database_operation_completed", "duration_ms", elapsed.Milliseconds())
	}
}
