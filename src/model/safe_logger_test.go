package model

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	gormlogger "gorm.io/gorm/logger"
)

func TestSafeGormLoggerNeverFormatsSQLOrErrors(t *testing.T) {
	var output bytes.Buffer
	l := safeGormLogger{log: slog.New(slog.NewJSONHandler(&output, nil)), level: gormlogger.Info}
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		l.Info(ctx, "password=SECRET", "TOKEN")
		l.Warn(ctx, "authorization=TOKEN")
		l.Error(ctx, "mysql://user:SECRET@localhost/db")
		for _, err := range []error{nil, errors.New("SELECT email FROM private; password=SECRET")} {
			l.Trace(ctx, time.Now().Add(-time.Second), func() (string, int64) {
				t.Fatal("SQL formatter must never be called")
				return "SELECT 'SECRET'", 1
			}, err)
		}
	}
	got := output.String()
	for _, secret := range []string{"SECRET", "TOKEN", "SELECT", "mysql://", "authorization"} {
		if strings.Contains(got, secret) {
			t.Errorf("sensitive payload leaked: %s", secret)
		}
	}
	for _, event := range []string{"database_operation_failed", "database_operation_slow", "duration_ms"} {
		if !strings.Contains(got, event) {
			t.Errorf("missing safe diagnostic %q", event)
		}
	}
}

func TestSafeGormLoggerConcurrentAndLogMode(t *testing.T) {
	var output bytes.Buffer
	l := safeGormLogger{log: slog.New(slog.NewJSONHandler(&output, nil)), level: gormlogger.Warn}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Go(func() {
			l.LogMode(gormlogger.Info).Trace(context.Background(), time.Now(), func() (string, int64) {
				t.Error("unexpected SQL formatting")
				return "private", 0
			}, errors.New("password=SECRET"))
		})
	}
	wg.Wait()
	if strings.Count(output.String(), "database_operation_failed") != 32 {
		t.Fatal("concurrent diagnostic lost")
	}
	before := output.Len()
	l.LogMode(gormlogger.Silent).Trace(context.Background(), time.Now(), nil, errors.New("SECRET"))
	if output.Len() != before {
		t.Fatal("silent mode emitted a log")
	}
}
